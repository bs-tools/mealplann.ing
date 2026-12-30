package apilimit

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	usersv1 "github.com/bs-tools/mealplann.ing/internal/gen/users/v1"
	"github.com/bs-tools/mealplann.ing/internal/gen/users/v1/usersv1connect"
)

// echoUserService creates tokens whose secret is the name asked for, to
// send back as much as was sent.
type echoUserService struct {
	usersv1connect.UnimplementedUserServiceHandler
}

func (echoUserService) CreateAPIToken(_ context.Context, req *usersv1.CreateAPITokenRequest) (*usersv1.CreateAPITokenResponse, error) {
	return usersv1.CreateAPITokenResponse_builder{Secret: req.GetName()}.Build(), nil
}

// TestCompression checks that responses of at least minCompressBytes are
// compressed for clients that accept it, and smaller ones aren't; that
// compressed requests, as the web app sends, are read; and that the limit
// on a request's size applies once it's decompressed.
func TestCompression(t *testing.T) {
	t.Parallel()
	server := connect.NewServer()
	usersv1connect.RegisterUserServiceHandler(server, echoUserService{})
	h := NewHandler(server)

	for name, tt := range map[string]struct {
		nameBytes      int
		plainRequest   bool
		acceptEncoding string
		wantStatus     int
		wantEncoding   string
	}{
		"large response":              {nameBytes: 10_000, acceptEncoding: "gzip, deflate, br", wantStatus: http.StatusOK, wantEncoding: "gzip"},
		"plain request":               {nameBytes: 10_000, plainRequest: true, acceptEncoding: "gzip", wantStatus: http.StatusOK, wantEncoding: "gzip"},
		"small response":              {nameBytes: 10, acceptEncoding: "gzip", wantStatus: http.StatusOK},
		"client not accepting gzip":   {nameBytes: 10_000, plainRequest: true, acceptEncoding: "identity", wantStatus: http.StatusOK},
		"too large once decompressed": {nameBytes: MaxRequestBytes, acceptEncoding: "identity", wantStatus: http.StatusTooManyRequests},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tokenName := strings.Repeat("a", tt.nameBytes)
			message := `{"name":"` + tokenName + `"}`
			body := bytes.NewBufferString(message)
			if !tt.plainRequest {
				// As the web app compresses them: a megabyte of the same
				// letter is a kilobyte or so compressed.
				body.Reset()
				zw := gzip.NewWriter(body)
				if _, err := io.WriteString(zw, message); err != nil {
					t.Fatal(err)
				}
				if err := zw.Close(); err != nil {
					t.Fatal(err)
				}
			}
			req := httptest.NewRequest(http.MethodPost, usersv1connect.UserServiceCreateAPITokenProcedure, body)
			req.Header.Set("Content-Type", "application/json")
			if !tt.plainRequest {
				req.Header.Set("Content-Encoding", "gzip")
			}
			req.Header.Set("Accept-Encoding", tt.acceptEncoding)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d: %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if got := rec.Header().Get("Content-Encoding"); got != tt.wantEncoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tt.wantEncoding)
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			reader := io.Reader(rec.Body)
			if tt.wantEncoding == "gzip" {
				zr, err := gzip.NewReader(rec.Body)
				if err != nil {
					t.Fatal(err)
				}
				reader = zr
			}
			if got, err := io.ReadAll(reader); err != nil || !strings.Contains(string(got), tokenName) {
				t.Errorf("got a response of %d bytes without the secret, error %v", len(got), err)
			}
		})
	}
}
