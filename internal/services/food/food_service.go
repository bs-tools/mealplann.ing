// Package food implements the FoodService: the households' foods, and the
// reference foods of the Canadian Nutrient File and USDA FoodData Central
// they're created from.
package food

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/bs-tools/mealplann.ing/internal/authn"
	"github.com/bs-tools/mealplann.ing/internal/errreport"
	"github.com/bs-tools/mealplann.ing/internal/foods"
	foodsv1 "github.com/bs-tools/mealplann.ing/internal/gen/foods/v1"
	"github.com/bs-tools/mealplann.ing/internal/gen/foods/v1/foodsv1connect"
	"github.com/bs-tools/mealplann.ing/internal/idempotency"
	"github.com/bs-tools/mealplann.ing/internal/protomask"
	"github.com/bs-tools/mealplann.ing/internal/services/batch"
	"github.com/bs-tools/mealplann.ing/internal/store"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var _ foodsv1connect.FoodServiceHandler = (*Service)(nil)

// Repository stores foods and the reference foods.
type Repository interface {
	CreateFood(ctx context.Context, f *foods.Food) (*foods.Food, error)
	GetFood(ctx context.Context, householdID, id pgtype.UUID) (*foods.Food, error)
	ListFoods(ctx context.Context, householdID pgtype.UUID, query string, needsMeasure bool, limit, offset int32) ([]*foods.Food, error)
	UpdateFood(ctx context.Context, f *foods.Food) (*foods.Food, error)
	ListFoodsByID(ctx context.Context, householdID pgtype.UUID, ids []pgtype.UUID) ([]*foods.Food, error)
	DeleteFood(ctx context.Context, householdID, id pgtype.UUID) error
	GetUsages(ctx context.Context, householdID, id pgtype.UUID) (*foods.Usages, error)
	FindFoodsByName(ctx context.Context, householdID pgtype.UUID, name string, limit int32) ([]foods.NameMatch, error)
	GetReferenceFood(ctx context.Context, source foods.Source, id int32) (*foods.ReferenceFood, error)
	SearchReferenceFoods(ctx context.Context, householdID pgtype.UUID, query string, limit int32) ([]*foods.ReferenceMatch, error)
}

// Service implements the FoodService.
type Service struct {
	log      *slog.Logger
	report   *errreport.Reporter
	foods    Repository
	requests *idempotency.Store
	// restock puts foods kept in stock that the pantry is low on on the
	// open shopping list, or is nil.
	restock func(ctx context.Context, householdID pgtype.UUID, foodIDs []pgtype.UUID) error
}

// SetRestocker makes the service put a food on the open shopping list with
// restock, when it's set to be kept in stock and the pantry has less, see
// shopping.Service.Restock.
func (s *Service) SetRestocker(restock func(ctx context.Context, householdID pgtype.UUID, foodIDs []pgtype.UUID) error) {
	s.restock = restock
}

// NewService returns a FoodService storing foods in the repository, and
// the responses of requests with request IDs in requests.
func NewService(log *slog.Logger, report *errreport.Reporter, foods Repository, requests *idempotency.Store) *Service {
	return &Service{log: log, report: report, foods: foods, requests: requests}
}

const (
	// defaultSearchSize and maxSearchSize are the default and most
	// reference foods SearchFoodData returns. Each comes with its nutrients and
	// portions, which cost agents tokens.
	defaultSearchSize = 10
	maxSearchSize     = 50
	// maxQueryLength is the most characters of a search.
	maxQueryLength = 200
	// defaultPageSize and maxPageSize are the default and most foods
	// ListFoods returns at once.
	defaultPageSize = 25
	maxPageSize     = 200
)

// keepFields are the fields of a food updates don't change.
var keepFields = []protoreflect.Name{"id", "source", "source_id", "fdc_id", "create_time", "update_time"}

func (s *Service) SearchFoodData(ctx context.Context, req *foodsv1.SearchFoodDataRequest) (*foodsv1.SearchFoodDataResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	query := strings.TrimSpace(req.GetQuery())
	switch {
	case query == "":
		return nil, connect.NewError(connect.CodeInvalidArgument, `query is required: give the food to search for, e.g. "lentils raw"`)
	case utf8.RuneCountInString(query) > maxQueryLength:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "query must be at most %d characters", maxQueryLength)
	}
	size, err := pageSize(req.GetPageSize(), defaultSearchSize, maxSearchSize)
	if err != nil {
		return nil, err
	}
	matches, err := s.foods.SearchReferenceFoods(ctx, user.HouseholdID(), query, size)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to search reference foods")
	}
	result := make([]*foodsv1.FoodData, 0, len(matches))
	for _, m := range matches {
		result = append(result, foodDataToProto(m))
	}
	return foodsv1.SearchFoodDataResponse_builder{Foods: result}.Build(), nil
}

func (s *Service) CreateFood(ctx context.Context, req *foodsv1.CreateFoodRequest) (*foodsv1.CreateFoodResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	return idempotency.Do(ctx, s.requests, user.HouseholdID(), "CreateFood", req.GetRequestId(), func() (*foodsv1.CreateFoodResponse, error) {
		return s.createFood(ctx, user.HouseholdID(), req)
	})
}

// createFood creates a food, without a request ID.
func (s *Service) createFood(ctx context.Context, householdID pgtype.UUID, req *foodsv1.CreateFoodRequest) (*foodsv1.CreateFoodResponse, error) {
	in := req.GetFood()
	if in == nil {
		in = &foodsv1.Food{}
	}
	source, sourceID, err := referenceFromProto(req)
	if err != nil {
		return nil, err
	}
	var f *foods.Food
	if source != foods.SourceNone {
		ref, err := s.foods.GetReferenceFood(ctx, source, sourceID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, connect.Errorf(connect.CodeInvalidArgument,
					"there's no %s food %d; find one with SearchFoodData, and pass its source and source_id", sourceNames[source], sourceID)
			}
			return nil, s.toConnectError(ctx, err, "failed to get reference food")
		}
		f, err = foodFromReference(ref, in)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		f, err = foodFromProto(in)
		if err != nil {
			return nil, err
		}
	}
	f.HouseholdID = householdID
	if err := s.checkStockSubstitutes(ctx, f); err != nil {
		return nil, err
	}
	created, err := s.foods.CreateFood(ctx, f)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to create food")
	}
	return foodsv1.CreateFoodResponse_builder{Food: foodToProto(created)}.Build(), nil
}

func (s *Service) CreateFoods(ctx context.Context, req *foodsv1.CreateFoodsRequest) (*foodsv1.CreateFoodsResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	if err := batch.Check(len(req.GetRequests())); err != nil {
		return nil, err
	}
	return idempotency.Do(ctx, s.requests, user.HouseholdID(), "CreateFoods", req.GetRequestId(), func() (*foodsv1.CreateFoodsResponse, error) {
		return s.createFoods(ctx, user.HouseholdID(), req)
	})
}

// createFoods creates foods, ignoring their requests' request IDs.
func (s *Service) createFoods(ctx context.Context, householdID pgtype.UUID, req *foodsv1.CreateFoodsRequest) (*foodsv1.CreateFoodsResponse, error) {
	results := batch.Run(ctx, req.GetRequests(), func(ctx context.Context, req *foodsv1.CreateFoodRequest) (*foodsv1.CreateFoodResponse, error) {
		return s.createFood(ctx, householdID, req)
	})
	out := make([]*foodsv1.CreateFoodResult, 0, len(results))
	for _, r := range results {
		out = append(out, foodsv1.CreateFoodResult_builder{
			Food:         r.Value.GetFood(),
			ErrorCode:    r.ErrorCode,
			ErrorMessage: r.ErrorMessage,
		}.Build())
	}
	return foodsv1.CreateFoodsResponse_builder{Results: out}.Build(), nil
}

func (s *Service) GetFood(ctx context.Context, req *foodsv1.GetFoodRequest) (*foodsv1.GetFoodResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	var id pgtype.UUID
	var err error
	if name := strings.TrimSpace(req.GetName()); name != "" && req.GetId() == "" {
		id, err = s.foodIDByName(ctx, user.HouseholdID(), name)
	} else {
		id, err = parseFoodID(req.GetId())
	}
	if err != nil {
		return nil, err
	}
	f, err := s.foods.GetFood(ctx, user.HouseholdID(), id)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to get food")
	}
	return foodsv1.GetFoodResponse_builder{Food: foodToProto(f)}.Build(), nil
}

// maxSimilarNames is how many similar names a failed lookup by name
// suggests.
const maxSimilarNames = 5

// foodIDByName returns the ID of the household's food with the name,
// ignoring case, or NOT_FOUND naming the foods with similar names.
func (s *Service) foodIDByName(ctx context.Context, householdID pgtype.UUID, name string) (pgtype.UUID, error) {
	if utf8.RuneCountInString(name) > maxNameLength {
		return pgtype.UUID{}, connect.Errorf(connect.CodeInvalidArgument, "name must be at most %d characters", maxNameLength)
	}
	matches, err := s.foods.FindFoodsByName(ctx, householdID, name, maxSimilarNames)
	if err != nil {
		return pgtype.UUID{}, s.toConnectError(ctx, err, "failed to find food")
	}
	if len(matches) > 0 && strings.EqualFold(matches[0].Name, name) {
		return matches[0].ID, nil
	}
	if len(matches) == 0 {
		return pgtype.UUID{}, connect.Errorf(connect.CodeNotFound,
			"no food is named %q, nor anything like it; find foods with ListFoods, or create it from SearchFoodData", name)
	}
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m.Name)
	}
	return pgtype.UUID{}, connect.Errorf(connect.CodeNotFound,
		"no food is named %q; similar names are %s: use one of them, or find foods with ListFoods", name, quoteList(names))
}

func (s *Service) ListFoods(ctx context.Context, req *foodsv1.ListFoodsRequest) (*foodsv1.ListFoodsResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	query := strings.TrimSpace(req.GetQuery())
	if utf8.RuneCountInString(query) > maxQueryLength {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "query must be at most %d characters", maxQueryLength)
	}
	size, err := pageSize(req.GetPageSize(), defaultPageSize, maxPageSize)
	if err != nil {
		return nil, err
	}
	// Page tokens are the number of foods before the page. Households have
	// at most hundreds of foods, so skipping them costs little.
	var offset int64
	if token := req.GetPageToken(); token != "" {
		offset, err = strconv.ParseInt(token, 10, 32)
		if err != nil || offset < 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid page_token; pass the next_page_token of the previous page")
		}
	}
	// One more food than the page tells whether there's another page.
	list, err := s.foods.ListFoods(ctx, user.HouseholdID(), query, req.GetNeedsMeasure(), size+1, int32(offset))
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to list foods")
	}
	var next string
	if len(list) > int(size) {
		list = list[:size]
		next = strconv.FormatInt(offset+int64(size), 10)
	}
	result := make([]*foodsv1.Food, 0, len(list))
	for _, f := range list {
		p := foodToProto(f)
		if req.GetSummary() {
			p = foodsv1.Food_builder{
				Id:                 p.GetId(),
				Name:               p.GetName(),
				GramsPerPiece:      p.GetGramsPerPiece(),
				GramsPerMilliliter: p.GetGramsPerMilliliter(),
				Measure:            p.GetMeasure(),
				PackageGrams:       p.GetPackageGrams(),
				StoreSection:       p.GetStoreSection(),
				PreferredStoreId:   p.GetPreferredStoreId(),
				AlwaysInStock:      p.GetAlwaysInStock(),
			}.Build()
		}
		result = append(result, p)
	}
	return foodsv1.ListFoodsResponse_builder{Foods: result, NextPageToken: next}.Build(), nil
}

func (s *Service) UpdateFood(ctx context.Context, req *foodsv1.UpdateFoodRequest) (*foodsv1.UpdateFoodResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	id, err := parseFoodID(req.GetFood().GetId())
	if err != nil {
		return nil, err
	}
	existing, err := s.foods.GetFood(ctx, user.HouseholdID(), id)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to get food")
	}
	merged := foodToProto(existing)
	in := req.GetFood()
	if err := protomask.Apply(merged, in, req.GetUpdateMask(), keepFields...); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	f, err := foodFromProto(merged)
	if err != nil {
		return nil, err
	}
	f.ID = existing.ID
	f.HouseholdID = existing.HouseholdID
	if !slices.Equal(f.StockSubstituteIDs, existing.StockSubstituteIDs) {
		if err := s.checkStockSubstitutes(ctx, f); err != nil {
			return nil, err
		}
	}
	updated, err := s.foods.UpdateFood(ctx, f)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to update food")
	}
	// A food set to be kept in stock that the pantry is low on goes on the
	// open list now, rather than once some is next taken out. Failing to
	// is reported, but doesn't fail the update, as the next list buys it.
	keepChanged := updated.KeepInStockAmount != existing.KeepInStockAmount || updated.KeepInStockUnit != existing.KeepInStockUnit ||
		!slices.Equal(updated.StockSubstituteIDs, existing.StockSubstituteIDs)
	if s.restock != nil && updated.KeepInStockAmount > 0 && keepChanged {
		if err := s.restock(ctx, updated.HouseholdID, []pgtype.UUID{updated.ID}); err != nil {
			s.report.Report(ctx, "Failed to restock a food kept in stock", err)
		}
	}
	return foodsv1.UpdateFoodResponse_builder{Food: foodToProto(updated)}.Build(), nil
}

func (s *Service) ListFoodUsages(ctx context.Context, req *foodsv1.ListFoodUsagesRequest) (*foodsv1.ListFoodUsagesResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	id, err := parseFoodID(req.GetFoodId())
	if err != nil {
		return nil, err
	}
	usages, err := s.foods.GetUsages(ctx, user.HouseholdID(), id)
	if err != nil {
		return nil, s.toConnectError(ctx, err, "failed to list food usages")
	}
	recipes := make([]*foodsv1.FoodUsageRecipe, 0, len(usages.Recipes))
	for _, r := range usages.Recipes {
		recipes = append(recipes, foodsv1.FoodUsageRecipe_builder{Id: store.UUIDToString(r.ID), Name: r.Name}.Build())
	}
	return foodsv1.ListFoodUsagesResponse_builder{
		Recipes:        recipes,
		PortionCount:   int32(usages.PortionCount),
		StapleCount:    int32(usages.StapleCount),
		PantryLotCount: int32(usages.PantryLotCount),
		PantryGrams:    usages.PantryGrams,
	}.Build(), nil
}

func (s *Service) DeleteFood(ctx context.Context, req *foodsv1.DeleteFoodRequest) (*foodsv1.DeleteFoodResponse, error) {
	user, ok := authn.GetUser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "")
	}
	id, err := parseFoodID(req.GetId())
	if err != nil {
		return nil, err
	}
	if err := s.foods.DeleteFood(ctx, user.HouseholdID(), id); err != nil {
		return nil, s.toConnectError(ctx, err, "failed to delete food")
	}
	return foodsv1.DeleteFoodResponse_builder{}.Build(), nil
}

// pageSize returns the page size requested, or the default for 0.
func pageSize(requested, defaultSize, maxSize int32) (int32, error) {
	switch {
	case requested == 0:
		return defaultSize, nil
	case requested < 0 || requested > maxSize:
		return 0, connect.Errorf(connect.CodeInvalidArgument, "page_size must be from 1 to %d", maxSize)
	}
	return requested, nil
}

func parseFoodID(s string) (pgtype.UUID, error) {
	id, err := store.StringToUUID(s)
	if err != nil {
		return pgtype.UUID{}, connect.Errorf(connect.CodeInvalidArgument, "invalid food ID: %v; find foods with ListFoods", err).WithCause(err)
	}
	return id, nil
}

// toConnectError maps an error of the repository to a Connect error.
func (s *Service) toConnectError(ctx context.Context, err error, msg string) error {
	if connectErr, ok := errors.AsType[*connect.Error](err); ok {
		return connectErr
	}
	if inUse, ok := errors.AsType[*foods.InUseError](err); ok {
		if len(inUse.Recipes) == 0 && inUse.PlanUses > 0 {
			return connect.Errorf(connect.CodeFailedPrecondition,
				"the food is eaten in %d portions or staples of the plan; delete them first (see PlanService), or keep the food", inUse.PlanUses)
		}
		if len(inUse.Recipes) == 0 {
			return connect.NewError(connect.CodeFailedPrecondition, "the food is used by recipes or the plan; remove it from them first")
		}
		if len(inUse.Recipes) == 1 {
			return connect.Errorf(connect.CodeFailedPrecondition,
				"the food is used by the recipe %s; remove it from the recipe first, or keep it", quoteList(inUse.Recipes))
		}
		return connect.Errorf(connect.CodeFailedPrecondition,
			"the food is used by the recipes %s; remove it from them first, or keep it", quoteList(inUse.Recipes))
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, "the food doesn't exist in your household; find foods with ListFoods")
	case errors.Is(err, foods.ErrNameTaken):
		return connect.NewError(connect.CodeAlreadyExists, "the household already has a food with this name; use that food, or choose another name")
	case errors.Is(err, foods.ErrUnknownStore):
		return connect.NewError(connect.CodeInvalidArgument,
			"preferred_store_id isn't one of your household's stores; find them with ListStores, or leave it empty for the main store")
	}
	s.report.Report(ctx, msg, err)
	return connect.NewError(connect.CodeInternal, msg).WithCause(err)
}

// quoteList lists names in quotes, e.g. `"Hummus" and "Dal"`.
func quoteList(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		quoted = append(quoted, strconv.Quote(n))
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " and " + quoted[len(quoted)-1]
}

// checkStockSubstitutes checks that the foods counting toward a food's
// stock level are the household's, in one read.
func (s *Service) checkStockSubstitutes(ctx context.Context, f *foods.Food) error {
	if len(f.StockSubstituteIDs) == 0 {
		return nil
	}
	if slices.Contains(f.StockSubstituteIDs, f.ID) {
		return connect.NewError(connect.CodeInvalidArgument, "stock_substitute_ids can't include the food itself")
	}
	found, err := s.foods.ListFoodsByID(ctx, f.HouseholdID, f.StockSubstituteIDs)
	if err != nil {
		return s.toConnectError(ctx, err, "failed to read stock substitutes")
	}
	if len(found) != len(f.StockSubstituteIDs) {
		return connect.NewError(connect.CodeInvalidArgument,
			"stock_substitute_ids must be IDs of the household's foods: find them with ListFoods")
	}
	return nil
}
