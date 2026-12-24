import { lazy, Suspense } from "react";
import { Route, Routes } from "react-router";

import { SignInPage } from "../session/SignInPage";
import { KeyboardProvider } from "../ui/keyboard";
import { LoadingApplication, RequireNoSession, RequireSession, RequireTemporaryPassword, SessionLoader } from "./guards";

// Whoever is not signed in gets only what signing in needs. src/production.test.ts watches over that.
const SetupPage = lazy(() => import("../setup/SetupPage"));
const ForcedPasswordPage = lazy(() => import("../account/ForcedPasswordPage"));
const Pages = lazy(() => import("./Pages"));

export function App() {
  return (
    <KeyboardProvider>
      <Suspense fallback={<LoadingApplication />}>
        <Routes>
          <Route element={<SessionLoader />}>
            <Route element={<RequireNoSession />}>
              <Route path="/setup" element={<SetupPage />} />
              <Route path="/sign-in" element={<SignInPage />} />
            </Route>
            <Route element={<RequireTemporaryPassword />}>
              <Route path="/change-password" element={<ForcedPasswordPage />} />
            </Route>
            <Route element={<RequireSession />}>
              <Route path="*" element={<Pages />} />
            </Route>
          </Route>
        </Routes>
      </Suspense>
    </KeyboardProvider>
  );
}
