/* Answers of a server for e2e/screens.spec.ts. All of it is invented, and none of it is in the product. */

const id = (n: number) => `00000000-0000-7000-8000-${String(n).padStart(12, "0")}`;

const example = { id: id(1), slug: "example-corp", name: "Example Corp" };
const lab = { id: id(2), slug: "lab", name: "Laboratory for Applied Measurement and Verification" };

const user = {
  id: id(10),
  email: "daniel.okafor@example.com",
  displayName: "Daniel Okafor",
  isOperator: true,
  mustChangePassword: false,
};

export const operator = {
  user,
  activeOrganization: { ...example, role: "admin" },
  organizations: [
    { ...example, role: "admin" },
    { ...lab, role: "viewer" },
  ],
  permissions: [
    "member.read",
    "member.manage",
    "member.add_existing",
    "api_key.read",
    "api_key.manage",
    "audit.read",
    "organization.list",
    "organization.create",
    "action.approve",
    "case.accept_risk",
    "case.attest_closure",
  ],
  csrfToken: "sample",
  expiresAt: "2026-12-24T19:40:00Z",
};

export const viewer = {
  ...operator,
  user: { ...user, displayName: "Priya Nair", email: "priya.nair@example.com", isOperator: false },
  activeOrganization: { ...example, role: "viewer" },
  organizations: [{ ...example, role: "viewer" }],
  permissions: [],
};

export const withoutOrganization = {
  ...operator,
  activeOrganization: undefined,
  organizations: [],
  permissions: ["organization.list", "organization.create"],
};

export const temporary = { ...viewer, user: { ...viewer.user, mustChangePassword: true } };

const names = [
  ["Daniel Okafor", "admin"],
  ["Asha Rao", "analyst"],
  ["Lena Fischer", "approver"],
  ["Priya Nair", "viewer"],
  ["Tomás Herrera", "analyst"],
  ["Mei Lin", "admin"],
  ["Maximiliana Featherstonehaugh-Wolfeschlegelstein", "analyst"],
  ["Ola Nordmann", "viewer"],
  ["Ines Duarte", "viewer"],
] as const;

const email = (name: string) => `${name.toLowerCase().replace(/[^a-z]+/g, ".")}@example.com`;

export const people = names.map(([displayName, role], i) => ({
  userId: id(10 + i),
  email: email(displayName),
  displayName,
  role,
  createdAt: i === 0 ? "2025-11-03T08:12:00Z" : `2026-12-${String(i + 9)}T0${String(i)}:4${String(i)}:00Z`,
  activeApiKeys: i === 1 ? 2 : 0,
  ...(i === 7 && { disabledAt: "2026-12-20T16:05:00Z" }),
}));

const by = (n: number) => ({ userId: id(10 + n), email: people[n]?.email ?? "" });

export const keys = [
  { name: "CI import", role: "analyst", createdBy: by(0), createdAt: "2026-12-19T09:14:00Z", lastUsedAt: "2026-12-24T05:31:00Z" },
  { name: "Nightly report", role: "admin", createdBy: by(1), createdAt: "2026-12-12T14:02:00Z" },
  { name: "Scanner upload", role: "analyst", createdBy: by(1), createdAt: "2025-12-02T10:40:00Z", lastUsedAt: "2026-11-30T22:15:00Z", revokedAt: "2026-12-01T08:00:00Z" },
].map((key, i) => ({ id: id(30 + i), prefix: "qtn_sampleon", ...key }));

const person = (n: number) => ({ type: "user", id: id(10 + n), email: people[n]?.email });
const recorded = [
  { action: "api_key.created", actor: by(0), target: { type: "api_key", id: id(30) }, details: { name: "CI import", prefix: "qtn_sampleon", role: "analyst" } },
  { action: "session.signed_in", actor: by(0), target: person(0), details: {} },
  { action: "session.sign_in_failed", target: person(3), details: { reason: "wrong_password" } },
  { action: "member.role_changed", actor: by(5), target: person(2), details: { from: "analyst", to: "approver" } },
  { action: "session.revoked", actor: by(5), target: person(2), details: { reason: "role_changed" } },
  { action: "member.created", actor: by(0), target: person(6), details: { role: "analyst", account: "existing", confirmed: "yes" } },
  { action: "member.disabled", actor: by(5), target: person(7), details: {} },
  { action: "user.password_changed", actor: by(1), target: person(1), details: {} },
  { action: "user.password_reset", target: person(4), details: {}, clientIp: undefined, requestId: undefined },
  { action: "api_key.revoked", actor: by(1), target: { type: "api_key", id: id(32) }, details: { name: "Scanner upload", prefix: "qtn_sampleon" } },
  { action: "session.signed_out", actor: by(2), target: person(2), details: {} },
  { action: "organization.created", actor: by(0), target: { type: "organization", id: example.id }, details: { name: "Example Corp", slug: "example-corp" } },
  { action: "ledger.key_rotated", actor: by(0), target: { type: "organization", id: example.id }, details: { seq: "2101", from: `ed25519:${"9320c6e3".repeat(8)}`, to: `ed25519:${"5a02af6a".repeat(8)}` } },
  { action: "ledger.checkpoint_issued", target: { type: "organization", id: example.id }, details: { seq: "2102", checkpointId: id(40), apiKeyId: id(30) } },
  { action: "policy.changed", actor: by(5), target: { type: "organization", id: example.id }, details: { seq: "2103", "policy.quorumN": "3 -> 5", "policy.verificationWindowSeconds": "604800 -> 1209600", "policy.fourEyes": "false -> true" } },
];

export const events = Array.from({ length: 40 }, (_, i) => ({
  id: id(100 + i),
  occurredAt: new Date(Date.UTC(2026, 11, 24, 7, 38) - i * 47 * 60_000).toISOString(),
  clientIp: i % 5 === 3 ? "2001:db8:85a3:8d3:1319:8a2e:370:7348" : "192.0.2.24",
  requestId: id(500 + i),
  ...recorded[i % recorded.length],
}));

export const organizations = [example, lab, { id: id(3), slug: "northwind-energy", name: "Northwind Energy" }].map((o, i) => ({
  ...o,
  createdAt: `2026-1${String(i)}-0${String(i + 3)}T08:12:00Z`,
}));

export const ready = { status: "ready", checks: { database: "ok", migrations: "ok", role: "ok" } };
export const notReady = { status: "not_ready", checks: { database: "ok", migrations: "failed", role: "not_checked" } };
export const meta = {
  version: "v0.4.0",
  goVersion: "go1.27.5",
  commit: "f3c1fc4be9c1e1d0a5d5d7b9fbf0b7a1c2d3e4f5",
  commitTime: "2026-12-23T18:20:00Z",
  modified: false,
};
