import type { ReactNode } from "react";
import { Route, Routes } from "react-router";

import { AccountPage } from "../account/AccountPage";
import type { Permission } from "../api/client";
import { ApiKeysPage } from "../api-keys/ApiKeysPage";
import { AuditPage } from "../audit/AuditPage";
import { HomePage } from "../home/HomePage";
import { PeoplePage } from "../members/PeoplePage";
import { OrganizationsPage } from "../organizations/OrganizationsPage";
import { roleLabels } from "../session/roles";
import { usePermission, useSession } from "../session/session";
import { ButtonLink } from "../ui/Button";
import { PageHeader } from "../ui/PageHeader";
import { NoPermission } from "../ui/States";
import { SettingsLayout } from "./SettingsLayout";
import { Shell } from "./Shell";

/** Every page for someone who is signed in. A file of its own in the build, because signing in needs none of it. */
export default function Pages() {
  return (
    <Routes>
      <Route element={<Shell />}>
        <Route path="/" element={<HomePage />} />
        <Route path="/profile" element={<AccountPage />} />
        <Route element={<SettingsLayout />}>
          <Route
            path="/members"
            element={
              <RequirePermission page="People" permission="member.read">
                <PeoplePage />
              </RequirePermission>
            }
          />
          <Route
            path="/api-keys"
            element={
              <RequirePermission page="API keys" permission="api_key.read">
                <ApiKeysPage />
              </RequirePermission>
            }
          />
          <Route
            path="/audit-log"
            element={
              <RequirePermission page="Audit log" permission="audit.read">
                <AuditPage />
              </RequirePermission>
            }
          />
          <Route
            path="/organizations"
            element={
              <RequirePermission page="Organisations" permission="organization.list">
                <OrganizationsPage />
              </RequirePermission>
            }
          />
        </Route>
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  );
}

interface RequirePermissionProps {
  /** The title of the page, which stays when the person may not open it. */
  page: string;
  permission: Permission;
  children: ReactNode;
}

/** Decides only what to show. The server decides what is allowed, whatever the application believes. */
function RequirePermission({ page, permission, children }: RequirePermissionProps) {
  const { activeOrganization } = useSession();
  if (usePermission(permission)) return children;
  // docs/security/permissions.md says who holds what.
  const ofOperators = permission === "organization.list";
  return (
    <>
      <PageHeader title={page} />
      <NoPermission title="You cannot open this page" actions={<ButtonLink to="/">Go to the start page</ButtonLink>}>
        {ofOperators
          ? "It is for operators of this installation, and you are not one."
          : activeOrganization === undefined
            ? "It belongs to an organisation, and none is chosen."
            : `Your role in ${activeOrganization.name} is ${roleLabels[activeOrganization.role]}. The page is for admins. Ask an admin of ${activeOrganization.name} if you need it.`}
      </NoPermission>
    </>
  );
}

function NotFoundPage() {
  return (
    <>
      <PageHeader title="Page not found" description="There is no page at this address." />
      <ButtonLink to="/">Go to the start page</ButtonLink>
    </>
  );
}
