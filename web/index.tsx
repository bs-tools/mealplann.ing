import { TransportProvider } from "@connectrpc/connect-query";
import { createConnectTransport } from "@connectrpc/connect-web";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { compressedFetch } from "helpers/compress";
import { retryTurnedAway } from "helpers/retry";
import React from "react";
import ReactDOM from "react-dom/client";
import { createBrowserRouter } from "react-router";
import { RouterProvider } from "react-router/dom";

import App from "./app";

const rootDiv = document.querySelector("#root");
if (rootDiv === null) {
  throw new Error("Root div not found");
}
const root = ReactDOM.createRoot(rootDiv);

/**
 * Use the origin rather than a relative URL, so that RPCs work from nested
 * client side routes such as /routes/123.
 */
const transport = createConnectTransport({
  baseUrl: globalThis.location.origin,
  // Requests over a kilobyte are compressed, as browsers don't.
  fetch: compressedFetch,
  // Requests Cloud Run turns away while its instance starts are retried.
  interceptors: [retryTurnedAway],
});

/*
 * Data read in the last 30 seconds is used again rather than read again
 * each time a page mounts or the app regains focus: every change the app
 * makes invalidates what it changes, and reads like the recipes and the
 * plan's cost cost the database's network transfer, a limit of its free
 * tier. Changes from the other phone show within 30 seconds.
 */
const queryClient = new QueryClient({
  defaultOptions: { queries: { staleTime: 30_000 } },
});

/*
 * The service worker makes the app installable on a phone's home screen,
 * and open without a connection. Browsers without one work as before.
 */
if ("serviceWorker" in navigator) {
  globalThis.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch((error: unknown) => {
      console.error("Failed to register the service worker:", error);
    });
  });
}

/**
 * A data router, rather than a BrowserRouter, so that pages can block
 * navigation with useBlocker while they have unsaved changes. The app still
 * declares its routes with <Routes> in App, under this catch-all route.
 */
const router = createBrowserRouter([{ element: <App />, path: "*" }]);

root.render(
  <React.StrictMode>
    <TransportProvider transport={transport}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </TransportProvider>
  </React.StrictMode>
);
