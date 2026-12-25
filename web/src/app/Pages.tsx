import type { ReactNode } from "react";
import { Navigate, Route, Routes } from "react-router";

import { AccountPage } from "../account/AccountPage";
import type { Permission } from "../api/client";
import { ApiKeysPage } from "../api-keys/ApiKeysPage";
import { AuditPage } from "../audit/AuditPage";
import { CasePage } from "../cases/CasePage";
import { CasesPage } from "../cases/CasesPage";
import { AddFindingPage } from "../findings/AddFindingPage";
import { ImportPage } from "../findings/ImportPage";
import { DomainPage } from "../domains/DomainPage";
import { DomainsPage } from "../domains/DomainsPage";
import { HomePage } from "../home/HomePage";
import { KeysPage } from "../ledger/KeysPage";
import { LedgerPage } from "../ledger/LedgerPage";
import { PeoplePage } from "../members/PeoplePage";
import { OrganizationsPage } from "../organizations/OrganizationsPage";
import { PacksPage } from "../packs/PacksPage";
import { ChangePolicyPage } from "../policy/ChangePolicyPage";
import { PolicyPage } from "../policy/PolicyPage";
import { roleLabels } from "../session/roles";
import { usePermission, useSession } from "../session/session";
import { ButtonLink } from "../ui/Button";
import { PageHeader } from "../ui/PageHeader";
import { NoPermission } from "../ui/States";
import { VantagesPage } from "../vantages/VantagesPage";
import { EvidenceLayout } from "./EvidenceLayout";
import { SettingsLayout } from "./SettingsLayout";
import { Shell } from "./Shell";

/** Every page for someone who is signed in. A file of its own in the build, because signing in needs none of it. */
export default function Pages() {
  return (
    <Routes>
      <Route element={<Shell />}>
        <Route path="/" element={<StartPage />} />
        <Route
          path="/cases"
          element={
            <RequirePermission page="Cases" permission="case.read">
              <CasesPage />
            </RequirePermission>
          }
        />
        <Route
          path="/cases/new"
          element={
            <RequirePermission page="Add a finding" permission="finding.create">
              <AddFindingPage />
            </RequirePermission>
          }
        />
        <Route
          path="/cases/import"
          element={
            <RequirePermission page="Import findings" permission="finding.create">
              <ImportPage />
            </RequirePermission>
          }
        />
        <Route
          path="/cases/:caseId"
          element={
            <RequirePermission page="Case" permission="case.read">
              <CasePage />
            </RequirePermission>
          }
        />
        <Route
          path="/domains"
          element={
            <RequirePermission page="Domains" permission="domain.read">
              <DomainsPage />
            </RequirePermission>
          }
        />
        <Route
          path="/domains/:domainId"
          element={
            <RequirePermission page="Domain" permission="domain.read">
              <DomainPage />
            </RequirePermission>
          }
        />
        <Route
          path="/vantage-points"
          element={
            <RequirePermission page="Vantage points" permission="vantage.read">
              <VantagesPage />
            </RequirePermission>
          }
        />
        <Route path="/evidence" element={<EvidenceLayout />}>
          <Route index element={<Navigate to="/evidence/ledger" replace />} />
          <Route
            path="ledger"
            element={
              <RequirePermission page="Ledger" permission="ledger.read">
                <LedgerPage />
              </RequirePermission>
            }
          />
          <Route
            path="packs"
            element={
              <RequirePermission page="Evidence packs" permission="pack.export">
                <PacksPage />
              </RequirePermission>
            }
          />
          <Route
            path="keys"
            element={
              <RequirePermission page="Keys and checkpoints" permission="ledger.read">
                <KeysPage />
              </RequirePermission>
            }
          />
          <Route path="*" element={<NotFoundPage />} />
        </Route>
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
            path="/policy"
            element={
              <RequirePermission page="Policy" permission="policy.read">
                <PolicyPage />
              </RequirePermission>
            }
          />
          <Route
            path="/policy/edit"
            element={
              <RequirePermission page="Change the policy" permission="policy.manage">
                <ChangePolicyPage />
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

/** Overview comes with phase 5. Until then the work begins with the cases. */
function StartPage() {
  return usePermission("case.read") ? <Navigate to="/cases" replace /> : <HomePage />;
}

/** Who holds a permission, where it is not only admins. */
const holders: Partial<Record<Permission, string>> = {
  "case.read": "for every member of an organisation",
  "domain.read": "for every member of an organisation",
  "vantage.read": "for every member of an organisation",
  "ledger.read": "for every member of an organisation",
  "policy.read": "for every member of an organisation",
  "finding.create": "for analysts, approvers and admins",
  "pack.export": "for approvers and admins",
};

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
            : `Your role in ${activeOrganization.name} is ${roleLabels[activeOrganization.role]}. The page is ${holders[permission] ?? "for admins"}. Ask an admin of ${activeOrganization.name} if you need it.`}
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
