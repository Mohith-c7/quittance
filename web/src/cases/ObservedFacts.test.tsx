import { readFileSync } from "node:fs";
import { join } from "node:path";
import { render } from "@testing-library/react";
import { expect, test } from "vitest";

import type { Observation, ObservationFacts, OutcomeReason } from "../api/cases";
import { example } from "../test/examples";
import { ObservedFacts } from "./ObservedFacts";

const document = readFileSync(join(import.meta.dirname, "../../../docs/architecture/recipes.md"), "utf8");
const section = document.slice(document.indexOf("## 7. "), document.indexOf("## 8. "));
/** The code of each reason and the sentence that the document has for it. */
const documented = [...section.matchAll(/^\| `([a-z_]+)` \| `[a-z_]+` \| (.+) \|$/gm)].map(([, code = "", words = ""]) => ({ code: code as OutcomeReason, words }));

type Certificate = NonNullable<NonNullable<ObservationFacts["perAddress"]>[number]["certificate"]>;
const base = example<{ run: { results: { observation: Observation }[] } }>("run-certificate-exposed").run.results[0]?.observation as Observation;
const valid = base.facts.perAddress?.[0]?.certificate as Certificate;

function shown(reason: OutcomeReason, extra: { facts?: ObservationFacts; certificate?: Partial<Certificate> } = {}): string {
  const certificate = { ...valid, selfSigned: false, defects: ["name_mismatch" as const], uncertainDefects: ["expired" as const], ...extra.certificate };
  const facts: ObservationFacts = /certificate|watched|validity/.test(reason)
    ? { perAddress: [{ address: "192.0.2.10", outcome: "exposed", reason, certificate }] }
    : { aliases: ["first.example.net", "second.example.net"], ...extra.facts };
  const { container, unmount } = render(<ObservedFacts reason={reason} observation={{ ...base, facts }} check={undefined} />);
  const text = container.textContent;
  unmount();
  return text;
}

const values: Readonly<Record<string, string>> = {
  "{first of aliases}": "first.example.net",
  "{missingName}": "gone.example.net",
  "{missingDomain}": "example.org",
  "{defects, uncertainDefects}": "issued for another name, expired",
};

test("the document has a sentence for every reason about a certificate or an alias", () => {
  expect(documented).toHaveLength(17);
});

test.each(documented)("$code says what docs/architecture/recipes.md says", ({ code, words }) => {
  const [sentence = "", condition, more = ""] = words.split(/ If `(\w+)`: /);
  // The words between the times, which are written as everywhere else.
  const parts = (text: string) => text.replace(/\{[^}]+\}/g, (name) => values[name] ?? name).split(/\{not\w+\}/);
  const expectWords = (text: string, wanted: string) => {
    for (const part of parts(wanted)) expect(text).toContain(part);
  };
  const needsName = sentence.includes("{missingName}");
  const facts: ObservationFacts = {
    ...(needsName && { missingName: "gone.example.net" }),
    ...(sentence.includes("{missingDomain}") && { missingDomain: "example.org" }),
  };
  expectWords(shown(code, { facts }), sentence);
  if (condition === "selfSigned") expectWords(shown(code, { certificate: { selfSigned: true } }), more);
  if (condition === "missingName") expectWords(shown(code, { facts: { missingName: "gone.example.net" } }), more);
});
