import type { RouteObject } from "react-router";

import { App } from "./App";
import { ErrorBoundary } from "./ErrorBoundary";

/**
 * One route for a router that a page can ask not to be left (useBlocker); App decides what each address shows.
 * The boundary is inside, because the router would otherwise show a failure with a page of its own.
 */
export const routes: RouteObject[] = [
  {
    path: "*",
    element: (
      <ErrorBoundary>
        <App />
      </ErrorBoundary>
    ),
  },
];
