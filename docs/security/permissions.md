# Permissions

Generated from `internal/auth/permissions.go` and the route table. Do not edit. To rewrite it, run
`go test ./cmd/quittance -run TestPermissionsDocumentIsCurrent -update`.

- A role applies to one organisation. A person can have different roles in different organisations.
- The operator flag belongs to a person, whatever their role, and concerns the installation. It gives no
  access to the data of an organisation.
- A permission marked "session only" needs a signed-in person. An API key never holds it, whatever its role.
- Until a person has replaced a temporary password they hold no permission.

## Who holds what

| Permission | Allows | admin | approver | analyst | viewer | operator | Session only |
|---|---|---|---|---|---|---|---|
| `member.read` | List the members of the organisation | yes | - | - | - | - | - |
| `member.manage` | Add members with a new account, change their role, disable and enable them | yes | - | - | - | - | yes |
| `member.add_existing` | With `member.manage`: add a person who has an account already | - | - | - | - | yes | yes |
| `api_key.read` | List the API keys of the organisation (never their secrets) | yes | - | - | - | - | - |
| `api_key.manage` | Create and revoke API keys | yes | - | - | - | - | yes |
| `audit.read` | Read the audit log of the organisation | yes | - | - | - | - | - |
| `organization.list` | List all organisations of the installation | - | - | - | - | yes | yes |
| `organization.create` | Create an organisation | - | - | - | - | yes | yes |
| `ledger.read` | Read the ledger, its keys and issued checkpoints | yes | yes | yes | yes | - | - |
| `ledger.issue_checkpoint` | Issue a signed checkpoint of the ledger | yes | yes | yes | yes | - | - |
| `ledger.rotate_key` | Replace the ledger key | yes | - | - | - | - | yes |
| `policy.read` | Read the policy of the organisation | yes | yes | yes | yes | - | - |
| `policy.manage` | Change the policy of the organisation | yes | - | - | - | - | yes |
| `domain.read` | Read domains, their proofs and their host names | yes | yes | yes | yes | - | - |
| `domain.manage` | Add domains, check their proofs now, add and remove host names | yes | yes | yes | - | - | - |
| `domain.remove` | Remove a domain with its host names | yes | - | - | - | - | yes |
| `run.read` | Read runs and the signed observations in them | yes | yes | yes | yes | - | - |
| `case.read` | Read cases with their findings, runs and entries | yes | yes | yes | yes | - | - |
| `case.work` | Start and withdraw work on a case, claim a fix, check a new case again | yes | yes | yes | - | - | - |
| `finding.create` | Add findings by hand and by upload | yes | yes | yes | - | - | - |
| `vantage.read` | See the vantage points of the installation and what they did for the organisation | yes | yes | yes | yes | - | - |
| `vantage.manage` | Create enrolment tokens and revoke vantage points | - | - | - | - | yes | yes |
| `pack.export` | Create, list and download evidence packs | yes | yes | - | - | - | - |
| `action.approve` | Approve a proposed action (phase 6) | yes | yes | - | - | - | yes |
| `case.accept_risk` | Accept the risk of a case (phase 5) | yes | yes | - | - | - | yes |
| `case.attest_closure` | Attest the closure of a case (phase 5) | yes | yes | - | - | - | yes |

## What each route needs

| Route | Access |
|---|---|
| `GET /healthz` | public |
| `GET /readyz` | public |
| `GET /api/v1/meta` | public |
| `POST /api/v1/session` | public |
| `GET /api/v1/session` | signed in (also before a required password change) |
| `DELETE /api/v1/session` | signed in (also before a required password change) |
| `PUT /api/v1/session/organization` | signed in |
| `PUT /api/v1/account/password` | signed in (also before a required password change) |
| `GET /api/v1/api-keys` | `api_key.read` |
| `POST /api/v1/api-keys` | `api_key.manage` |
| `DELETE /api/v1/api-keys/{keyId}` | `api_key.manage` |
| `GET /api/v1/setup/status` | public |
| `POST /api/v1/setup` | public |
| `GET /api/v1/members` | `member.read` |
| `POST /api/v1/members` | `member.manage` |
| `PATCH /api/v1/members/{userId}` | `member.manage` |
| `GET /api/v1/organizations` | `organization.list` |
| `POST /api/v1/organizations` | `organization.create` |
| `GET /api/v1/audit-events` | `audit.read` |
| `GET /api/v1/ledger/entries` | `ledger.read` |
| `GET /api/v1/ledger/entries/{seq}` | `ledger.read` |
| `GET /api/v1/ledger/keys` | `ledger.read` |
| `POST /api/v1/ledger/keys` | `ledger.rotate_key` |
| `POST /api/v1/ledger/checkpoints` | `ledger.issue_checkpoint` |
| `GET /api/v1/ledger/checkpoints/{checkpointId}` | `ledger.read` |
| `GET /api/v1/policy` | `policy.read` |
| `PUT /api/v1/policy` | `policy.manage` |
| `GET /api/v1/domains` | `domain.read` |
| `POST /api/v1/domains` | `domain.manage` |
| `GET /api/v1/domains/{domainId}` | `domain.read` |
| `DELETE /api/v1/domains/{domainId}` | `domain.remove` |
| `POST /api/v1/domains/{domainId}/checks` | `domain.manage` |
| `GET /api/v1/domains/{domainId}/hostnames` | `domain.read` |
| `POST /api/v1/domains/{domainId}/hostnames` | `domain.manage` |
| `DELETE /api/v1/domains/{domainId}/hostnames/{hostnameId}` | `domain.manage` |
| `GET /api/v1/runs/{runId}` | `run.read` |
| `GET /api/v1/observations/{observationId}/envelope` | `run.read` |
| `GET /api/v1/cases` | `case.read` |
| `GET /api/v1/cases/counts` | `case.read` |
| `GET /api/v1/cases/{caseId}` | `case.read` |
| `GET /api/v1/cases/{caseId}/findings` | `case.read` |
| `GET /api/v1/cases/{caseId}/runs` | `case.read` |
| `GET /api/v1/cases/{caseId}/timeline` | `case.read` |
| `POST /api/v1/cases/{caseId}/work` | `case.work` |
| `POST /api/v1/cases/{caseId}/work-withdrawals` | `case.work` |
| `POST /api/v1/cases/{caseId}/fix-claims` | `case.work` |
| `POST /api/v1/cases/{caseId}/reproductions` | `case.work` |
| `POST /api/v1/findings` | `finding.create` |
| `POST /api/v1/findings/preview` | `finding.create` |
| `POST /api/v1/findings/nuclei` | `finding.create` |
| `GET /api/v1/vantages` | `vantage.read` |
| `POST /api/v1/vantage-enrolment-tokens` | `vantage.manage` |
| `DELETE /api/v1/vantages/{vantageId}` | `vantage.manage` |
| `POST /vantage/v1/enrolment-challenges` | public |
| `POST /vantage/v1/enrolments` | public |
| `POST /vantage/v1/leases` | credential of a vantage point |
| `POST /vantage/v1/lease-returns` | credential of a vantage point |
| `POST /vantage/v1/observations` | credential of a vantage point |
| `GET /api/v1/packs` | `pack.export` |
| `POST /api/v1/packs` | `pack.export` |
| `GET /api/v1/packs/{packId}/download` | `pack.export` |
