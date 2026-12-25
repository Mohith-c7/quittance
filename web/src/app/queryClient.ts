import { focusManager, MutationCache, QueryCache, QueryClient } from "@tanstack/react-query";

import { ApiError } from "../api/client";
import { sessionKey } from "../session/session";

/** Refusals that mean that the session is not what the application takes it for. */
const outdatedSession = ["unauthenticated", "csrf_token_invalid", "password_change_required", "forbidden"];

export function createQueryClient(): QueryClient {
  const onError = (error: Error) => {
    // Ask the server instead of concluding anything: the refusal can be late and concern an earlier session.
    if (error instanceof ApiError && outdatedSession.includes(error.code ?? "")) {
      void client.invalidateQueries({ queryKey: sessionKey });
    }
  };
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({
      onError,
      // Most of what a person does becomes an entry, and the footer names the last one.
      onSuccess: () => {
        void client.invalidateQueries({ predicate: ({ queryKey: [, , part, what] }) => part === "ledger" && (what === "head" || what === "list") });
      },
    }),
    defaultOptions: {
      queries: {
        // Show a failure at once; the page offers to try again.
        retry: false,
        // The server may be on this machine or network, so do not wait for an internet connection.
        networkMode: "always",
      },
      // Requests and answers can contain passwords and keys, so they are not kept once they are not shown.
      mutations: { networkMode: "always", gcTime: 0 },
    },
  });
  return client;
}

/**
 * Refreshes data also when the user comes back from another window that was visible all along. Someone may
 * have signed in, or switched the organisation, there: windows share the session.
 */
export function refreshOnFocus(): void {
  focusManager.setEventListener((handleFocus) => {
    const listener = () => {
      handleFocus();
    };
    window.addEventListener("focus", listener);
    document.addEventListener("visibilitychange", listener);
    return () => {
      window.removeEventListener("focus", listener);
      document.removeEventListener("visibilitychange", listener);
    };
  });
}
