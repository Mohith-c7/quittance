import type { AuditAction, AuditEvent } from "../api/client";
import { roleLabels } from "../session/roles";

export const actionLabels: Record<AuditAction, string> = {
  "setup.completed": "Installation set up",
  "setup.refused": "Setup refused",
  "session.signed_in": "Signed in",
  "session.sign_in_failed": "Sign-in failed",
  "session.signed_out": "Signed out",
  "session.revoked": "Sessions ended",
  "session.organization_switched": "Switched to this organisation",
  "user.password_changed": "Password changed",
  "user.password_change_failed": "Password change failed",
  "user.password_reset": "Password reset on the server",
  "member.created": "Person added",
  "member.role_changed": "Role changed",
  "member.disabled": "Person disabled",
  "member.enabled": "Person enabled",
  "api_key.created": "API key created",
  "api_key.revoked": "API key revoked",
  "organization.created": "Organisation created",
  "ledger.key_rotated": "Ledger key replaced",
  "ledger.checkpoint_issued": "Ledger checkpoint issued",
  "policy.changed": "Policy changed",
  "domain.added": "Domain added",
  "domain.removed": "Domain removed",
  "hostname.added": "Host name added",
  "hostname.removed": "Host name removed",
  "vantage.token_created": "Enrolment token created",
  "vantage.enrolled": "Vantage point enrolled",
  "vantage.revoked": "Vantage point revoked",
  "finding.file_uploaded": "Findings imported",
  "pack.created": "Evidence pack created",
  "pack.downloaded": "Evidence pack downloaded",
};

/** The reasons that the server records, in words. Another one is shown as it is recorded. */
const reasons: Readonly<Record<string, string>> = {
  unknown_account: "No account has this email",
  wrong_password: "Wrong password",
  account_disabled: "The account is disabled",
  account_changed: "The account changed at the same moment",
  wrong_token: "Wrong setup token",
  role_changed: "New role",
  member_disabled: "Person disabled",
  password_changed: "Password changed",
  password_reset: "Password reset",
  rate_limited: "Too many attempts",
};

/** Numbers and digests that the server records beside an event. */
const facts: Readonly<Record<string, string>> = {
  accepted: "Lines accepted",
  rejected: "Lines rejected",
  openedCases: "Cases opened",
  newHostnames: "New host names",
  restoredHostnames: "Host names that came back",
};

const accounts: Readonly<Record<string, string>> = { new: "New", existing: "Existed already" };

/** The settings that the server names when the policy changes, in words. */
const settings: Readonly<Record<string, string>> = {
  "policy.quorumM": "Vantage points that must agree",
  "policy.quorumN": "Vantage points in a run",
  "policy.closureK": "Clean runs to close",
  "policy.closureMinIntervalSeconds": "Least time of clean runs, in seconds",
  "policy.verificationWindowSeconds": "Time to verify a fix, in seconds",
  "policy.recheckIntervalSeconds": "Time between re-checks, in seconds",
  "policy.proofValiditySeconds": "Validity of a domain proof, in seconds",
  "policy.fourEyes": "Approval by another person",
  "policy.slaDays.critical": "Days to close, critical",
  "policy.slaDays.high": "Days to close, high",
  "policy.slaDays.medium": "Days to close, medium",
  "policy.slaDays.low": "Days to close, low",
  "quotas.maxHostnames": "Most host names",
  "quotas.maxOpenCases": "Most open cases",
  "quotas.maxPendingRuns": "Most pending runs",
  "quotas.maxRunsPerHour": "Most runs per hour",
  "quotas.minCheckSpacingSeconds": "Least time between checks, in seconds",
};

/**
 * Who caused it. Without a person it was an API key, somebody who was not signed in, or the command that resets a
 * password.
 */
export function causedBy({ actor, action, details: { apiKeyId } }: AuditEvent): string | undefined {
  if (actor !== undefined) return actor.email;
  if (apiKeyId !== undefined) return "An API key";
  return action === "user.password_reset" || action === "session.revoked" ? "Command on the server" : undefined;
}

export function target({ target: concerned, details: { name, hostname, domain } }: AuditEvent): string {
  if (concerned === undefined) return "none";
  if (concerned.type === "user") return concerned.email ?? concerned.id;
  return name ?? hostname ?? domain ?? (concerned.type === "organization" ? "This organisation" : concerned.id);
}

export interface Detail {
  label: string;
  value: string;
  /** A person compares or copies it: a digest or an id, which is shortened, or the beginning of a key. Or it is a point in time. */
  kind?: "digest" | "data" | "time";
}

/** The names of the target of an event, which has a place of its own. */
const names = ["name", "hostname", "domain"];

/** What the server recorded about an event, as labels and values. The name of the target is shown as such. */
export function details({ action, details: recorded }: AuditEvent): Detail[] {
  const { from, to, role, reason, slug, account, confirmed, prefix, seq, checkpointId, apiKeyId, ...rest } = recorded;
  const { fromEntry, toEntry, headEntry, sha256, keyFingerprint, ...others } = rest;
  const ledgerKey = action === "ledger.key_rotated";
  return [
    // What the server stores in clear so that a leaked key can be found. It never has more of the key.
    prefix !== undefined && { label: "Begins with", value: prefix, kind: "data" as const },
    seq !== undefined && { label: "Ledger entry", value: `#${seq}`, kind: "data" as const },
    ...(action === "pack.created" && from !== undefined && to !== undefined
      ? [
          { label: "From", value: from, kind: "time" as const },
          { label: "Until", value: to, kind: "time" as const },
        ]
      : [
          from !== undefined && (ledgerKey ? { label: "Old key", value: from, kind: "digest" as const } : { label: "Old role", value: roleLabel(from) }),
          to !== undefined && (ledgerKey ? { label: "New key", value: to, kind: "digest" as const } : { label: "New role", value: roleLabel(to) }),
        ]),
    fromEntry !== undefined && toEntry !== undefined && { label: "Entries", value: `#${fromEntry} to #${toEntry}`, kind: "data" as const },
    headEntry !== undefined && { label: "Ledger head", value: `#${headEntry}`, kind: "data" as const },
    sha256 !== undefined && { label: "Digest of the file", value: sha256, kind: "digest" as const },
    keyFingerprint !== undefined && { label: "Key", value: keyFingerprint, kind: "digest" as const },
    checkpointId !== undefined && { label: "Checkpoint ID", value: checkpointId, kind: "digest" as const },
    apiKeyId !== undefined && { label: "API key ID", value: apiKeyId, kind: "digest" as const },
    role !== undefined && { label: "Role", value: roleLabel(role) },
    reason !== undefined && { label: "Reason", value: reasons[reason] ?? reason },
    slug !== undefined && { label: "Short name", value: slug },
    account !== undefined && { label: "Account", value: accounts[account] ?? account },
    confirmed !== undefined && {
      label: "Confirmed",
      value: confirmed === "yes" ? "By the operator, although somebody else made the account" : confirmed,
    },
    ...Object.entries(others)
      .filter(([name]) => !names.includes(name))
      .map(([name, value]) => {
        const label = settings[name];
        return label === undefined ? { label: facts[name] ?? name, value } : { label, value: change(value) };
      }),
  ].filter((detail) => detail !== false);
}

/** The details that a row has room for. The panel shows all of them. */
export function summary(event: AuditEvent): string {
  const { from, to, seq, fromEntry, toEntry, accepted, rejected } = event.details;
  if (fromEntry !== undefined && toEntry !== undefined) return `Entries #${fromEntry} to #${toEntry}`;
  if (accepted !== undefined && rejected !== undefined) return `${accepted} accepted, ${rejected} rejected`;
  if (seq !== undefined) return `Entry #${seq}`;
  if (from !== undefined && to !== undefined) return `${roleLabel(from)} to ${roleLabel(to)}`;
  return details(event)
    .filter(({ label }) => !["Begins with", "Confirmed", "Account"].includes(label))
    .map(({ value }) => value)
    .join(", ");
}

/** The server writes "2 -> 3", and "false -> true" for what is on or off. */
const change = (value: string) =>
  value
    .split(" -> ")
    .map((part) => ({ true: "yes", false: "no" })[part] ?? part)
    .join(" to ");

const roleLabel = (role: string) => (roleLabels as Readonly<Record<string, string>>)[role] ?? role;
