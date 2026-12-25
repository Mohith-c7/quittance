import { useQuery } from "@tanstack/react-query";
import { Navigate, Outlet, useLocation } from "react-router";

import { getSetupStatus, type SetupStatus } from "../api/client";
import { CurrentSession, useSessionState } from "../session/session";
import { ErrorState, Loading } from "../ui/States";
import { GuestFrame } from "./GuestLayout";

// These decide only what to show. The server decides what is allowed, whatever the application believes.

export const setupKey = ["setup"];

/** `email` is known if the setup was done here just now. */
export type SetupState = SetupStatus & { email?: string };

interface SignInState {
  /** The page to return to after signing in. */
  from: string;
}

/** Before it is known which page to show. */
export function LoadingApplication() {
  return (
    <GuestFrame brandIsHeading>
      <Loading label="Loading Quittance…" rows={2} />
    </GuestFrame>
  );
}

/** Finds out whether someone is signed in before any page is shown. */
export function SessionLoader() {
  const state = useSessionState();
  if (state.data !== undefined) return <Outlet />;
  if (state.isPending) return <LoadingApplication />;
  return (
    <GuestFrame brandIsHeading>
      <ErrorState
        title="Quittance could not be loaded"
        error={state.error}
        retrying={state.isFetching}
        onRetry={() => void state.refetch()}
      />
    </GuestFrame>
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

/** Whether the installation has been set up. Only asked while nobody is signed in. */
export function useSetupState() {
  const { data } = useSessionState();
  return useQuery({
    queryKey: setupKey,
    queryFn: ({ signal }): Promise<SetupState> => getSetupStatus(signal),
    // Setup happens once, so an installation that has been set up stays so.
    staleTime: (query) => (query.state.data?.setupNeeded === false ? Infinity : 0),
    enabled: data?.status === "signed-out",
  });
}

/** The setup of a new installation, and signing in to one that has been set up. */
export function RequireNoSession() {
  const { data } = useSessionState();
  const location = useLocation();
  const signInState = location.state as SignInState | null;
  const status = useSetupState();
  if (data?.status === "signed-in") return <Navigate to={signInState?.from ?? "/"} replace />;
  if (status.data === undefined) {
    if (status.isPending) return <LoadingApplication />;
    return (
      <GuestFrame brandIsHeading>
        <ErrorState
          title="The state of this installation could not be loaded"
          error={status.error}
          retrying={status.isFetching}
          onRetry={() => void status.refetch()}
        />
      </GuestFrame>
    );
  }
  // The setup page itself says so when it is closed.
  if (status.data.setupNeeded && location.pathname !== "/setup") return <Navigate to="/setup" replace state={signInState} />;
  return <Outlet />;
}
