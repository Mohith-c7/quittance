import type { AuditAction } from "../api/client";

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
  "user.password_reset": "Password reset by the host operator",
  "member.created": "Member added",
  "member.role_changed": "Role changed",
  "member.disabled": "Member disabled",
  "member.enabled": "Member enabled",
  "api_key.created": "API key created",
  "api_key.revoked": "API key revoked",
  "organization.created": "Organisation created",
  "ledger.key_rotated": "Ledger key replaced",
  "ledger.checkpoint_issued": "Ledger checkpoint issued",
  "policy.changed": "Policy changed",
};
