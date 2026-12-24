import type { Chain } from "../src/ui/Chain";
import type { CaseState } from "../src/ui/CaseState";
import type { Witness, WitnessRun } from "../src/ui/WitnessTable";

/*
 * Invented data, for the gallery only. src/production.test.ts looks for the marker in the product.
 */
export const marker = "quittance-gallery-sample";

export const digest = "6f29f7cd0c1b7a4b2f6d1e9a8b3c5d7e9f1a2b3c4d5e6f708192a3b4c5543977";
export const fingerprint = "ed25519:9320c6e3dd9308a25c9c8f7b8e87d4ef92c3b01dd31460d5200e7aa7b602af6a";

export const chains: Record<CaseState, Chain> = {
  new: ["recorded", "recorded", "todo", "todo", "todo", "todo"],
  confirmed: ["recorded", "recorded", "exposed", "todo", "todo", "todo"],
  remediating: ["recorded", "recorded", "exposed", "in_progress", "todo", "todo"],
  verifying: ["recorded", "recorded", "exposed", "recorded", { clean: 2, needed: 3 }, "todo"],
  closed_verified: ["recorded", "recorded", "exposed", "recorded", "recorded", "proven"],
  not_reproduced: ["recorded", "recorded", "todo", "todo", "todo", "todo"],
  unverifiable: ["recorded", "recorded", "todo", "todo", "todo", "todo"],
  closed_attested: ["recorded", "recorded", "todo", "todo", "todo", "recorded"],
  risk_accepted: ["recorded", "recorded", "exposed", "todo", "todo", "todo"],
};

const hour = 3_600_000;
const now = Date.now();
export const ago = (hours: number) => new Date(now - hours * hour).toISOString();
export const ahead = (hours: number) => ago(-hours);

export const runs: WitnessRun[] = [
  { id: "r1", time: ago(150), attempt: "Reproduction", verdict: "inconclusive" },
  { id: "r2", time: ago(149.7), attempt: "Reproduction", verdict: "exposed" },
  { id: "r3", time: ago(145), attempt: "First fix", verdict: "exposed", cleanRuns: "Back to 0" },
  { id: "r4", time: ago(47), attempt: "Second fix, being verified", verdict: "not_exposed", cleanRuns: "1 of 3" },
  { id: "r5", time: ago(23), attempt: "Second fix, being verified", verdict: "not_exposed", cleanRuns: "2 of 3" },
  { id: "r6", time: ago(11), attempt: "Second fix, being verified", verdict: "inconclusive", cleanRuns: "Still 2 of 3" },
  { id: "r7", time: ahead(1.4), attempt: "Second fix, being verified", cleanRuns: "3 of 3 if clean" },
];

const found = { outcome: "exposed", reason: "content_matched" } as const;
const gone = { outcome: "not_exposed", reason: "not_found" } as const;
const denied = { outcome: "not_exposed", reason: "access_denied" } as const;
const unreachable = { outcome: "inconclusive", reason: "host_unreachable" } as const;

export const witnesses: Witness[] = [
  {
    id: "core",
    name: "core",
    operatorClass: "built in",
    results: { r1: found, r2: found, r3: found, r4: gone, r5: gone, r6: { outcome: "inconclusive", reason: "server_error" } },
  },
  {
    id: "vp-frankfurt",
    name: "vp-frankfurt",
    operatorClass: "operator",
    results: { r1: unreachable, r2: found, r3: found, r4: gone, r5: gone, r6: gone },
  },
  {
    id: "vp-mumbai",
    name: "vp-mumbai",
    operatorClass: "operator",
    results: {
      r1: { outcome: "inconclusive", reason: "rate_limited" },
      r2: denied,
      r3: found,
      r4: denied,
      r5: unreachable,
      r6: unreachable,
    },
  },
];
