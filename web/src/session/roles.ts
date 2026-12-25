import type { Role } from "../api/client";

export const roleLabels: Record<Role, string> = {
  admin: "Admin",
  approver: "Approver",
  analyst: "Analyst",
  viewer: "Viewer",
};

// What a role may do now. roles.test.ts compares every sentence with docs/security/permissions.md, so that a phase which
// gives a role more rights changes it.

/** For a person. */
export const roleRights: Record<Role, string> = {
  admin: "The same as an approver. Also manages people, API keys and the policy, removes domains, replaces the ledger key and reads the audit log.",
  approver: "The same as an analyst. Also exports evidence packs.",
  analyst: "The same as a viewer. Also adds and proves domains, adds findings, works on cases and claims fixes.",
  viewer: "Reads cases, domains, vantage points, the ledger and the policy. Downloads checkpoints. Changes nothing.",
};

/** For an API key, which never manages people or keys. */
export const keyRights: Record<Role, string> = {
  admin: "The same as an approver. Also reads the people, the API keys and the audit log.",
  approver: "The same as an analyst. Also exports evidence packs.",
  analyst: "The same as a viewer. Also adds and proves domains, adds findings, works on cases and claims fixes.",
  viewer: "Reads cases, domains, vantage points, the ledger and the policy. Downloads checkpoints. Changes nothing.",
};

/** The roles with what each may do, the least powerful first. */
export const roleOptions = (rights: Readonly<Record<Role, string>>) =>
  (["viewer", "analyst", "approver", "admin"] as const).map((value) => ({
    value,
    label: roleLabels[value],
    description: rights[value],
  }));
