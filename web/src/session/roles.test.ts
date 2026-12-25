import { expect, test } from "vitest";

import type { Permission, Role } from "../api/client";
import { onlyForPeople, permissionsOf } from "../test/permissions";
import { keyRights, roleRights } from "./roles";

/** The words for each permission that a role can give. Those of later phases have none, because no screen or route uses them yet. */
const words: Partial<Record<Permission, string | null>> = {
  "case.read": "cases",
  "run.read": "cases",
  "domain.read": "domains",
  "vantage.read": "vantage points",
  "ledger.read": "the ledger",
  "policy.read": "the policy",
  "ledger.issue_checkpoint": "checkpoints",
  "domain.manage": "adds and proves domains",
  "finding.create": "adds findings",
  "case.work": "works on cases and claims fixes",
  "pack.export": "exports evidence packs",
  "domain.remove": "removes domains",
  "ledger.rotate_key": "replaces the ledger key",
  "policy.manage": "the policy",
  "member.read": "people",
  "member.manage": "people",
  "api_key.read": "API keys",
  "api_key.manage": "API keys",
  "audit.read": "audit log",
  "action.approve": null,
  "case.accept_risk": null,
  "case.attest_closure": null,
};
const upwards: readonly Role[] = ["viewer", "analyst", "approver", "admin"];

test.each([
  ["a person", roleRights, []],
  ["an API key", keyRights, onlyForPeople],
] as const)("the sentences say what a role adds for %s, and nothing else", (_, rights, never) => {
  let below: Permission[] = [];
  for (const [i, role] of upwards.entries()) {
    const held = permissionsOf(role).filter((permission) => !(never as readonly Permission[]).includes(permission));
    // "The same as …" is true only if nothing is missing.
    expect(below.filter((permission) => !held.includes(permission))).toEqual([]);
    const added = held.filter((permission) => !below.includes(permission)).map((permission) => ({ permission, word: words[permission] }));
    expect(added.filter(({ word }) => word === undefined)).toEqual([]);
    const said = added.flatMap(({ word }) => word ?? []);
    const sentence = rights[role];
    expect(said.filter((word) => !sentence.includes(word))).toEqual([]);
    // What is left after its words are taken out names no right of another role.
    const rest = said.reduce((text, word) => text.replaceAll(word, ""), sentence);
    expect(Object.values(words).filter((word) => typeof word === "string" && rest.includes(word))).toEqual([]);
    if (i > 0) expect(sentence).toMatch(new RegExp(`^The same as an? ${upwards[i - 1] ?? ""}\\. Also `));
    below = held;
  }
  expect(rights.viewer).toContain("Changes nothing.");
});
