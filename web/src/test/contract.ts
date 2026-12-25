import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import type { default as Ajv, ValidateFunction } from "@redocly/ajv/dist/2020";

/*
 * Compares invented answers with docs/api/openapi.yaml. The compiler does not see everything: an answer of JSON has no type, and
 * a type says nothing about a missing status, a form of an id or a member too many. So every invented server, the one of the unit
 * tests and the one of the tests in a browser, asks here before it answers. docs/api/contract_test.go and
 * cmd/quittance/contract_test.go hold the examples and the real server to the same document.
 *
 * It compares the status of a success and the form of every body. Of a refusal it knows neither which status and code the
 * operation can give, because the contract names them in sentences, nor the headers, such as Retry-After.
 */

interface Response {
  content?: Record<string, { schema: object }>;
}
interface Operation {
  responses: Record<string, Response | { $ref: string }>;
}
interface Contract {
  paths: Record<string, Record<string, Operation>>;
  components: { responses: Record<string, Response> };
}

// Not by import: Node and Vite disagree on how a module of the old kind is imported.
const require = createRequire(import.meta.url);
const { load } = require("js-yaml") as { load: (text: string) => unknown };
const { default: Ajv2020 } = require("@redocly/ajv/dist/2020") as { default: typeof Ajv };
const contract = load(readFileSync(join(import.meta.dirname, "../../../docs/api/openapi.yaml"), "utf8")) as Contract;

const time = /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/;
const ajv = new Ajv2020({
  strict: false,
  allErrors: true,
  formats: {
    "date-time": (text: string) => time.test(text) && !Number.isNaN(Date.parse(text)),
    uuid: /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/,
    int64: { type: "number", validate: Number.isSafeInteger },
    password: true,
  },
});
ajv.addSchema(contract, "contract");

const paths = Object.keys(contract.paths).map((path) => ({
  path,
  pattern: new RegExp(`^${path.replace(/\{\w+\}/g, "[^/]+")}$`),
  // A path without parameters goes before one that would match it too, such as /cases/counts before /cases/{caseId}.
  parameters: path.split("{").length,
}));
paths.sort((a, b) => a.parameters - b.parameters);

const compiled = new Map<string, ValidateFunction>();
const escaped = (key: string) => encodeURIComponent(key.replaceAll("~", "~0").replaceAll("/", "~1"));

/** What is wrong with an answer. Undefined if its status and its body have the form that the contract describes. */
export function breaksContract(method: string, path: string, status: number, body: unknown): string | undefined {
  const known = paths.find(({ pattern }) => pattern.test(path))?.path;
  const operation = known === undefined ? undefined : contract.paths[known]?.[method.toLowerCase()];
  if (known === undefined || operation === undefined) return `${method} ${path} is no operation of the contract`;
  const name = `${method} ${path} with status ${String(status)}`;
  const key = String(status) in operation.responses ? String(status) : "default";
  // The other answers are refusals. A success that the operation does not have is none of them.
  if (key === "default" && status < 400) return `${name}: the contract has only ${Object.keys(operation.responses).join(", ")}`;
  const response = operation.responses[key];
  if (response === undefined) return `${name}: the contract does not have it`;
  const [pointer, { content }] =
    "$ref" in response
      ? [response.$ref, contract.components.responses[response.$ref.split("/").at(-1) ?? ""] ?? {}]
      : [`#/paths/${escaped(known)}/${method.toLowerCase()}/responses/${key}`, response];
  const type = Object.keys(content ?? {})[0];
  if (type === undefined) return body === undefined ? undefined : `${name}: the contract has no body`;
  const ref = `contract${pointer}/content/${escaped(type)}/schema`;
  let validate = compiled.get(ref);
  if (validate === undefined) {
    validate = ajv.compile({ $ref: ref });
    compiled.set(ref, validate);
  }
  if (validate(body)) {
    const said = key === "default" ? (body as { status: number }).status : status;
    return said === status ? undefined : `${name}: the body says ${String(said)}`;
  }
  return `${name}: ${ajv.errorsText(validate.errors, { dataVar: "body" })}`;
}
