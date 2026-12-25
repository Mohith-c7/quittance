import { readFileSync } from "node:fs";
import { join } from "node:path";

import type { Permission, Role } from "../api/client";

// cmd/quittance writes this document from the permissions of the server, and its tests fail while it is out of date. So an invented
// session has what a real one has.
const document = readFileSync(join(import.meta.dirname, "../../../docs/security/permissions.md"), "utf8");

const holders = ["admin", "approver", "analyst", "viewer", "operator"] as const;
const rows = [...document.matchAll(/^\| `([a-z_.]+)` \| [^|]+ \|((?: (?:yes|-) \|){6})$/gm)].map(([, permission = "", marks = ""]) => ({
  permission: permission as Permission,
  held: marks.split("|").map((mark) => mark.trim() === "yes"),
}));
const sessionOnly = holders.length;
if (rows.length === 0) throw new Error("docs/security/permissions.md has another form than expected");

/** What an API key never holds, whatever its role. */
export const onlyForPeople: readonly Permission[] = rows.filter(({ held }) => held[sessionOnly]).map(({ permission }) => permission);

const heldBy = (holder: (typeof holders)[number]) => rows.filter(({ held }) => held[holders.indexOf(holder)]).map(({ permission }) => permission);

/** What the session of a person has: by their role in the organisation, and by being an operator of the installation. */
export const permissionsOf = (role: Role | undefined, isOperator = false): Permission[] => [
  ...(role === undefined ? [] : heldBy(role)),
  ...(isOperator ? heldBy("operator") : []),
];
