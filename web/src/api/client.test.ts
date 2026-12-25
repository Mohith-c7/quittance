import { beforeEach, expect, test } from "vitest";

import { newTemporaryPassword } from "../members/temporaryPassword";
import { slugFrom } from "../organizations/slug";
import { adminSession, json, member, noContent, orgA, serve, type Routes } from "../test/server";
import {
  changePassword,
  createApiKey,
  createMember,
  createOrganization,
  forgetSession,
  getSession,
  listMembers,
  revokeApiKey,
  signOut,
  switchOrganization,
  updateMember,
} from "./client";

const signal = new AbortController().signal;
const organization = { id: orgA.id, slug: orgA.slug, name: orgA.name, createdAt: "2026-12-01T10:00:00Z" };
const apiKey = {
  id: "e0000000-0000-7000-8000-000000000005",
  name: "k",
  prefix: "qtn_12345678",
  role: "viewer",
  createdBy: { userId: adminSession.user.id, email: "ada@example.com" },
  createdAt: "2026-12-01T10:00:00Z",
};
const memberRoute = `/api/v1/members/${member.userId}`;

const routes: Routes = {
  "GET /api/v1/session": json(adminSession),
  "GET /api/v1/members": json({ items: [member] }),
  "DELETE /api/v1/session": noContent,
  "PUT /api/v1/session/organization": json(adminSession),
  "PUT /api/v1/account/password": json(adminSession),
  "POST /api/v1/members": json(member, 201),
  [`PATCH ${memberRoute}`]: json(member),
  "POST /api/v1/api-keys": json({ apiKey, secret: `qtn_${"s".repeat(43)}` }, 201),
  [`DELETE /api/v1/api-keys/${apiKey.id}`]: noContent,
  "POST /api/v1/organizations": json(organization, 201),
};

const changes: Record<string, () => Promise<unknown>> = {
  signOut,
  switchOrganization: () => switchOrganization(orgA.id),
  changePassword: () => changePassword({ currentPassword: "a", newPassword: "b" }),
  createMember: () => createMember({ email: "a@example.com", role: "viewer" }),
  updateMember: () => updateMember(member.userId, { disabled: true }),
  createApiKey: () => createApiKey({ name: "k", role: "viewer" }),
  revokeApiKey: () => revokeApiKey(apiKey.id),
  createOrganization: () => createOrganization({ name: "Acme", slug: "acme" }),
};

beforeEach(() => {
  forgetSession();
});

test.each(Object.entries(changes))("%s sends the token of the session", async (_, change) => {
  const sent = serve(routes);
  await getSession(signal);
  await change();
  expect(sent).toHaveLength(2);
  expect(sent[1]?.csrf).toBe(adminSession.csrfToken);
});

test("reading sends no token, and a session that has ended leaves none behind", async () => {
  const sent = serve(routes);
  await getSession(signal);
  await listMembers(undefined, signal);
  forgetSession();
  await signOut();
  expect(sent.map(({ csrf }) => csrf)).toEqual([null, null, ""]);
});

test("a temporary password satisfies the server's rule and is never repeated", () => {
  const passwords = Array.from({ length: 200 }, newTemporaryPassword);
  expect(new Set(passwords).size).toBe(200);
  for (const password of passwords) expect(password).toMatch(/^[a-z0-9-]{24}$/);
});

test.each([
  ["Acme GmbH & Co. KG", "acme-gmbh-co-kg"],
  ["  Zürich  ", "zurich"],
  ["--", ""],
  ["日本", ""],
  [`${"a".repeat(62)} b`, "a".repeat(62)],
  ["a".repeat(200), "a".repeat(63)],
])("the short name suggested for %j is one the server accepts, or none", (name, slug) => {
  expect(slugFrom(name)).toBe(slug);
  if (slug !== "") expect(slug).toMatch(/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/);
});
