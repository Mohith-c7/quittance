import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Navigate, Outlet, useLocation } from "react-router";

import { getSetupStatus, type Permission, type SetupStatus } from "../api/client";
import { CurrentSession, usePermission, useSessionState } from "../session/session";
import { PageHeader } from "../ui/PageHeader";
import { ErrorState, Loading } from "../ui/States";

// These decide only what to show. The server decides what is allowed, whatever the application believes.

export const setupKey = ["setup"];

/** `email` is known if the setup was done here just now. */
export type SetupState = SetupStatus & { email?: string };

interface SignInState {
  /** The page to return to after signing in. */
  from: string;
}

function StartPage({ children }: { children: ReactNode }) {
  return (
    <main className="mx-auto max-w-md px-4 py-16">
      <h1 className="mb-4 text-xl font-semibold tracking-tight">Quittance</h1>
      {children}
    </main>
  );
}

/** Finds out whether someone is signed in before any page is shown. */
export function SessionLoader() {
  const state = useSessionState();
  if (state.data !== undefined) return <Outlet />;
  return (
    <StartPage>
      {state.isPending ? (
        <Loading label="Loading Quittance…" rows={2} />
      ) : (
        <ErrorState
          title="Quittance could not be loaded."
          error={state.error}
          retrying={state.isFetching}
          onRetry={() => void state.refetch()}
        />
      )}
    </StartPage>
  );
}

/** Pages for someone who is signed in and has replaced a temporary password. */
export function RequireSession() {
  const { data } = useSessionState();
  const location = useLocation();
  if (data?.status !== "signed-in") {
    // After signing out, the next person begins at the home page.
    const state: SignInState | null =
      data?.reason === "signed-out" ? null : { from: location.pathname + location.search };
    return <Navigate to="/sign-in" replace state={state} />;
  }
  if (data.session.user.mustChangePassword) return <Navigate to="/change-password" replace />;
  return (
    <CurrentSession value={data.session}>
      <Outlet />
    </CurrentSession>
  );
}

/** The page for someone who is signed in with a temporary password. */
export function RequireTemporaryPassword() {
  const { data } = useSessionState();
  if (data?.status !== "signed-in") return <Navigate to="/sign-in" replace />;
  if (!data.session.user.mustChangePassword) return <Navigate to="/" replace />;
  return (
    <CurrentSession value={data.session}>
      <Outlet />
    </CurrentSession>
  );
}

/** The setup of a new installation, or signing in to one that has been set up. */
export function RequireNoSession({ setup }: { setup: boolean }) {
  const { data } = useSessionState();
  const signInState = useLocation().state as SignInState | null;
  const status = useQuery({
    queryKey: setupKey,
    queryFn: ({ signal }): Promise<SetupState> => getSetupStatus(signal),
    // Setup happens once, so an installation that has been set up stays so.
    staleTime: (query) => (query.state.data?.setupNeeded === false ? Infinity : 0),
    enabled: data?.status === "signed-out",
  });
  if (data?.status === "signed-in") {
    return <Navigate to={signInState?.from ?? "/"} replace />;
  }
  if (status.data === undefined) {
    return (
      <StartPage>
        {status.isPending ? (
          <Loading label="Loading Quittance…" rows={2} />
        ) : (
          <ErrorState
            title="The state of this installation could not be loaded."
            error={status.error}
            retrying={status.isFetching}
            onRetry={() => void status.refetch()}
          />
        )}
      </StartPage>
    );
  }
  if (status.data.setupNeeded !== setup) {
    return <Navigate to={setup ? "/sign-in" : "/setup"} replace state={signInState} />;
  }
  return <Outlet />;
}

export function RequirePermission({ permission, children }: { permission: Permission; children: ReactNode }) {
  if (usePermission(permission)) return children;
  return (
    <PageHeader
      title="No access"
      description="Your role in this organisation does not include this page. An admin can change your role."
    />
  );
}
