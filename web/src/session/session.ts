import { queryOptions, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { createContext, useContext } from "react";

import { forgetSession, getSession, type Permission, type Session } from "../api/client";

export type SessionState =
  | { status: "signed-in"; session: Session }
  | { status: "signed-out"; reason: SignedOutReason };

/** Nobody was signed in, the session ended by itself, or the user ended it here. */
type SignedOutReason = "never" | "expired" | "signed-out";

export const sessionKey = ["session"];

export const sessionQuery = (client: QueryClient) =>
  queryOptions({
    queryKey: sessionKey,
    // Asked for again when the user comes back from another window or tab and when the server refuses
    // something, but not by every component that uses it.
    staleTime: Infinity,
    refetchOnWindowFocus: "always",
    queryFn: async ({ signal }): Promise<SessionState> => {
      const session = await getSession(signal);
      if (session !== null) return { status: "signed-in", session };
      signal.throwIfAborted();
      forgetSession();
      const before = client.getQueryData<SessionState>(sessionKey);
      if (before === undefined) return { status: "signed-out", reason: "never" };
      return before.status === "signed-in" ? { status: "signed-out", reason: "expired" } : before;
    },
  });

export function useSessionState() {
  return useQuery(sessionQuery(useQueryClient()));
}

/**
 * The session for everything below a guard that has found one. The guard passes it down, because components
 * that asked the cache themselves could render once more after the session is gone and before they are removed.
 */
export const CurrentSession = createContext<Session | null>(null);

/** The session, for components that are shown only while someone is signed in. */
export function useSession(): Session {
  const session = useContext(CurrentSession);
  if (session === null) throw new Error("used outside of a session");
  return session;
}

export function usePermission(permission: Permission): boolean {
  return useSession().permissions.includes(permission);
}

export async function startSession(client: QueryClient, session: Session): Promise<void> {
  await replace(client, { status: "signed-in", session });
}

/** For a session that the user has ended. */
export async function endSession(client: QueryClient): Promise<void> {
  forgetSession();
  await replace(client, { status: "signed-out", reason: "signed-out" });
}

async function replace(client: QueryClient, state: SessionState): Promise<void> {
  // A refresh that began earlier would otherwise overwrite this with the previous state.
  await client.cancelQueries({ queryKey: sessionKey });
  client.setQueryData<SessionState>(sessionKey, state);
}

/** Query keys of data that belongs to an organisation begin with its id, so that none is shown in another. */
export function useOrganizationKey(...rest: unknown[]): unknown[] {
  return ["data", useSession().activeOrganization?.id, ...rest];
}

/** Deletes everything that was loaded in a session. */
export function removeSessionData(client: QueryClient): void {
  client.removeQueries({ queryKey: ["data"] });
}
