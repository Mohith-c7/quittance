import { Link, Route, Routes } from "react-router";

import { ForcedPasswordPage } from "../account/ForcedPasswordPage";
import { ProfilePage } from "../account/ProfilePage";
import { ApiKeysPage } from "../api-keys/ApiKeysPage";
import { AuditPage } from "../audit/AuditPage";
import { HomePage } from "../home/HomePage";
import { MembersPage } from "../members/MembersPage";
import { OrganizationsPage } from "../organizations/OrganizationsPage";
import { SignInPage } from "../session/SignInPage";
import { SetupPage } from "../setup/SetupPage";
import { PageHeader } from "../ui/PageHeader";
import {
  RequireNoSession,
  RequirePermission,
  RequireSession,
  RequireTemporaryPassword,
  SessionLoader,
} from "./guards";
import { Shell } from "./Shell";

export function App() {
  return (
    <Routes>
      <Route element={<SessionLoader />}>
        <Route element={<RequireNoSession setup />}>
          <Route path="/setup" element={<SetupPage />} />
        </Route>
        <Route element={<RequireNoSession setup={false} />}>
          <Route path="/sign-in" element={<SignInPage />} />
        </Route>
        <Route element={<RequireTemporaryPassword />}>
          <Route path="/change-password" element={<ForcedPasswordPage />} />
        </Route>
        <Route element={<RequireSession />}>
          <Route element={<Shell />}>
            <Route path="/" element={<HomePage />} />
            <Route path="/profile" element={<ProfilePage />} />
            <Route
              path="/members"
              element={
                <RequirePermission permission="member.read">
                  <MembersPage />
                </RequirePermission>
              }
            />
            <Route
              path="/api-keys"
              element={
                <RequirePermission permission="api_key.read">
                  <ApiKeysPage />
                </RequirePermission>
              }
            />
            <Route
              path="/audit-log"
              element={
                <RequirePermission permission="audit.read">
                  <AuditPage />
                </RequirePermission>
              }
            />
            <Route
              path="/organizations"
              element={
                <RequirePermission permission="organization.list">
                  <OrganizationsPage />
                </RequirePermission>
              }
            />
            <Route path="*" element={<NotFoundPage />} />
          </Route>
        </Route>
      </Route>
    </Routes>
  );
}

function NotFoundPage() {
  return (
    <>
      <PageHeader title="Page not found" description="There is no page at this address." />
      <Link to="/" className="focus-ring text-sm font-medium text-accent-700 underline">
        Go to the home page
      </Link>
    </>
  );
}
