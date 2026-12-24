import type { Role } from "../api/client";

export const roleLabels: Record<Role, string> = {
  admin: "Admin",
  approver: "Approver",
  analyst: "Analyst",
  viewer: "Viewer",
};

// What a role may do, as docs/security/permissions.md and the permissions of docs/api/draft-phases-3-4.yaml say. A
// phase that gives a role more rights must change these sentences with it.

/** For a person. */
export const roleRights: Record<Role, string> = {
  admin: "The same as an approver. Also manages people, API keys and the policy, removes domains, and reads the audit log.",
  approver: "The same as an analyst. Also exports evidence packs.",
  analyst: "Proves domains, adds findings, works on cases and claims fixes.",
  viewer: "Reads cases, domains and vantage points. Changes nothing.",
};

/** For an API key, which never manages people or keys. */
export const keyRights: Record<Role, string> = {
  admin: "The same as an approver. Also reads the people, the API keys and the audit log.",
  approver: "The same as an analyst. Also exports evidence packs.",
  analyst: "Adds domains and findings, works on cases and claims fixes.",
  viewer: "Reads cases, domains and vantage points. Changes nothing.",
};

/** The roles with what each may do, the least powerful first. */
export const roleOptions = (rights: Readonly<Record<Role, string>>) =>
  (["viewer", "analyst", "approver", "admin"] as const).map((value) => ({
    value,
    label: roleLabels[value],
    description: rights[value],
  }));
