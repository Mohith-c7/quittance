import type { Role } from "../api/client";

export const roleLabels: Record<Role, string> = {
  admin: "Admin",
  approver: "Approver",
  analyst: "Analyst",
  viewer: "Viewer",
};

// What a role may do in this version, as docs/security/permissions.md says. A phase that gives a role more rights
// must change these sentences with it.

/** For a person. */
export const roleRights: Record<Role, string> = {
  admin: "Manages people and API keys, and reads the audit log.",
  approver: "The same as a viewer in this version.",
  analyst: "The same as a viewer in this version.",
  viewer: "Can sign in, and manages neither people nor keys.",
};

/** For an API key, which never manages people or keys. */
export const keyRights: Record<Role, string> = {
  admin: "Reads the people, the API keys and the audit log. Changes nothing.",
  approver: "The same as a viewer in this version.",
  analyst: "The same as a viewer in this version.",
  viewer: "Reads nothing of the organisation.",
};

/** The roles with what each may do, the least powerful first. */
export const roleOptions = (rights: Readonly<Record<Role, string>>) =>
  (["viewer", "analyst", "approver", "admin"] as const).map((value) => ({
    value,
    label: roleLabels[value],
    description: rights[value],
  }));
