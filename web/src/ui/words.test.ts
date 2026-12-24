import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

import { serverAnswers } from "../domains/words";
import { reasonText } from "./Outcome";

/*
 * Every code of the contract has the words of DESIGN.md, section 5.3. The compiler already refuses a code without words; this
 * compares them with the document and with the contract itself.
 */

const read = (path: string) => readFileSync(path, "utf8").replaceAll("\r\n", "\n");
const contract = read("../docs/api/draft-phases-3-4.yaml");
const design = read("../docs/design/DESIGN.md");
const section = design.slice(design.indexOf("### 5.3 "), design.indexOf("### 5.4 "));

const codes = /\n {4}OutcomeReason:\n[\s\S]*?\n {6}enum:\n((?: {8}- \w+\n)+)/.exec(contract)?.[1]?.match(/\w+/g) ?? [];

/** The words of the tables, by their code. */
const documented = new Map([...section.matchAll(/`(\w+)` \| ([^|`]+?) \|/g)].map(([, code = "", text = ""]) => [code, text]));

/** A proof of a domain has words of its own, which the document tells in a sentence. */
const ofProofs = ["value_published", "value_absent", "authoritative_disagreement"];

test("every reason of the contract has the words of the design", () => {
  expect(codes.length).toBeGreaterThan(35);
  for (const code of codes) {
    if (ofProofs.includes(code)) expect(section, code).toContain(`\`${code}\``);
    else expect(documented.get(code), code).toBe(reasonText(code));
  }
});

test("every answer of a name server has the words of the design", () => {
  for (const [code, text] of Object.entries(serverAnswers)) {
    expect(section.replaceAll(/\s+/g, " "), code).toContain(`"${text}"`);
    expect(section, code).toContain(`\`${code}\``);
  }
});
