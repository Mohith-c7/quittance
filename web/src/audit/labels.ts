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

const accounts: Readonly<Record<string, string>> = { new: "New", existing: "Existed already" };

/** Who caused it. Without a person it was somebody who was not signed in, or the command that resets a password. */
export function causedBy({ actor, action }: AuditEvent): string | undefined {
  if (actor !== undefined) return actor.email;
  return action === "user.password_reset" || action === "session.revoked" ? "Command on the server" : undefined;
}

export function target({ target: concerned, details: { name } }: AuditEvent): string {
  if (concerned === undefined) return "none";
  if (concerned.type === "user") return concerned.email ?? concerned.id;
  return name ?? (concerned.type === "organization" ? "This organisation" : concerned.id);
}

export interface Detail {
  label: string;
  value: string;
}

/**
 * What the server recorded about an event, as labels and values. The name of the target is shown as such. The start
 * of an API key is left out: the interface shows no part of a secret.
 */
export function details({ details: recorded }: AuditEvent): Detail[] {
  const { from, to, role, reason, slug, account, confirmed, ...others } = recorded;
  return [
    from !== undefined && { label: "Old role", value: roleLabel(from) },
    to !== undefined && { label: "New role", value: roleLabel(to) },
    role !== undefined && { label: "Role", value: roleLabel(role) },
    reason !== undefined && { label: "Reason", value: reasons[reason] ?? reason },
    slug !== undefined && { label: "Short name", value: slug },
    account !== undefined && { label: "Account", value: accounts[account] ?? account },
    confirmed !== undefined && {
      label: "Confirmed",
      value: confirmed === "yes" ? "By the operator, although somebody else made the account" : confirmed,
    },
    ...Object.entries(others)
      .filter(([name]) => name !== "name" && name !== "prefix")
      .map(([label, value]) => ({ label, value })),
  ].filter((detail) => detail !== false);
}

/** The details that a row has room for. The panel shows all of them. */
export function summary(event: AuditEvent): string {
  const { from, to } = event.details;
  if (from !== undefined && to !== undefined) return `${roleLabel(from)} to ${roleLabel(to)}`;
  return details(event)
    .filter(({ label }) => label !== "Confirmed" && label !== "Account")
    .map(({ value }) => value)
    .join(", ");
}

const roleLabel = (role: string) => (roleLabels as Readonly<Record<string, string>>)[role] ?? role;
