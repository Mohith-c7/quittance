import type { Policy, PolicyQuotas } from "../api/ledger";
import { formatCount } from "../ui/clock";
import { formatSeconds, quorumProblem } from "./words";

/** What can be changed: the policy on the ledger, and the quotas beside it. */
export interface Settings {
  policy: Policy;
  quotas: PolicyQuotas;
}

const units = { s: 1, m: 60, h: 3600, d: 86_400 };
export type Unit = keyof typeof units;
export const unitNames: Record<Unit, string> = { s: "seconds", m: "minutes", h: "hours", d: "days" };

interface Setting {
  /** The member in the API, so that its messages find the field. */
  name: string;
  label: string;
  hint: string;
  /** The smallest and the largest value that the server accepts. */
  range: readonly [number, number];
  /** For a time: the unit in which it is usually told. */
  unit?: Unit;
  /** What one is called, and what several are. */
  noun?: readonly [string, string];
  get: (settings: Settings) => number;
  put: (settings: Settings, value: number) => Settings;
}

const inPolicy = (name: Exclude<keyof Policy, "slaDays" | "fourEyes">) => ({
  name: `policy.${name}`,
  get: ({ policy }: Settings) => policy[name],
  put: (settings: Settings, value: number): Settings => ({ ...settings, policy: { ...settings.policy, [name]: value } }),
});
const inDays = (name: keyof Policy["slaDays"]) => ({
  name: `policy.slaDays.${name}`,
  hint: "",
  range: [1, 3650] as const,
  noun: ["day", "days"] as const,
  get: ({ policy }: Settings) => policy.slaDays[name],
  put: (settings: Settings, value: number): Settings => ({
    ...settings,
    policy: { ...settings.policy, slaDays: { ...settings.policy.slaDays, [name]: value } },
  }),
});
const inQuotas = (name: keyof PolicyQuotas) => ({
  name: `quotas.${name}`,
  get: ({ quotas }: Settings) => quotas[name],
  put: (settings: Settings, value: number): Settings => ({ ...settings, quotas: { ...settings.quotas, [name]: value } }),
});

const points = ["vantage point", "vantage points"] as const;
const day = units.d;

export const groups: readonly { title: string; about: string; settings: readonly Setting[] }[] = [
  {
    title: "Agreement",
    about: "More than half of the vantage points in a run have to agree, so that two runs can never both be right and say the opposite.",
    settings: [
      { ...inPolicy("quorumM"), label: "Must agree", hint: "It is never lowered, also when fewer vantage points are available.", range: [1, 25], noun: points },
      { ...inPolicy("quorumN"), label: "Take part in a run at most", hint: "With 1, a single vantage point decides alone.", range: [1, 25], noun: points },
    ],
  },
  {
    title: "Closure",
    about: "What has to be seen after a fix was claimed.",
    settings: [
      { ...inPolicy("closureK"), label: "Clean runs to close a case", hint: "At most 100.", range: [1, 100], noun: ["run", "runs"] },
      { ...inPolicy("closureMinIntervalSeconds"), label: "The clean runs span at least", hint: "At most 30 days, and shorter than the time for an attempt.", range: [0, 30 * day], unit: "h" },
      { ...inPolicy("verificationWindowSeconds"), label: "Time for an attempt", hint: "From 1 hour to 365 days. After it the case goes back to Confirmed.", range: [3600, 365 * day], unit: "d" },
      { ...inPolicy("recheckIntervalSeconds"), label: "Time between checks of a closed case", hint: "From 1 hour to 90 days.", range: [3600, 90 * day], unit: "h" },
    ],
  },
  {
    title: "Domain proofs",
    about: "How long a proof lasts if the daily checks no longer renew it.",
    settings: [{ ...inPolicy("proofValiditySeconds"), label: "A proof ends after", hint: "From 2 to 90 days.", range: [2 * day, 90 * day], unit: "d" }],
  },
  {
    title: "Due dates",
    about: "Days from the confirmation of a case until it is overdue, by severity. From 1 to 3,650.",
    settings: [
      { ...inDays("critical"), label: "Critical" },
      { ...inDays("high"), label: "High" },
      { ...inDays("medium"), label: "Medium" },
      { ...inDays("low"), label: "Low" },
    ],
  },
  {
    title: "Quotas",
    about: "Bounds on the traffic that the organisation can cause. They are no part of the evidence.",
    settings: [
      { ...inQuotas("maxHostnames"), label: "Host names at most", hint: "Up to 10,000.", range: [1, 10_000] },
      { ...inQuotas("maxOpenCases"), label: "Open cases at most", hint: "Up to 100,000.", range: [1, 100_000] },
      { ...inQuotas("maxPendingRuns"), label: "Runs that wait or are under way at most", hint: "Up to 10,000.", range: [1, 10_000] },
      { ...inQuotas("maxRunsPerHour"), label: "Runs that start in an hour at most", hint: "Up to 6,000.", range: [1, 6000] },
      { ...inQuotas("minCheckSpacingSeconds"), label: "Time between two checks of a host name", hint: "From 10 seconds to 1 day.", range: [10, day], unit: "m" },
    ],
  },
];

export const settings = groups.flatMap((group) => group.settings);

/** Its values are words, so it is not among the others. */
export const fourEyesName = "policy.fourEyes";
export const fourEyesWords = (on: boolean) => (on ? "Another person" : "Also the same person");

/** What is written in the form, by the name of the field. A time has its unit in a field of its own. */
export type Draft = Readonly<Record<string, string>>;

export const unitField = (name: string) => `${name}.unit`;

/** The usual unit, or a smaller one in which the value is a whole number. */
function unitFor(seconds: number, usual: Unit): Unit {
  const smaller = (["d", "h", "m", "s"] as const).filter((unit) => units[unit] <= units[usual]);
  return smaller.find((unit) => seconds % units[unit] === 0) ?? "s";
}

export function draftOf(current: Settings): Draft {
  const draft: Record<string, string> = { [fourEyesName]: String(current.policy.fourEyes) };
  for (const { name, unit, get } of settings) {
    const value = get(current);
    if (unit === undefined) {
      draft[name] = String(value);
    } else {
      const chosen = unitFor(value, unit);
      draft[name] = String(value / units[chosen]);
      draft[unitField(name)] = chosen;
    }
  }
  return draft;
}

/**
 * What a person has written, with one more value. Only that is kept, and laid over the policy in force, so that a setting
 * which nobody touched here follows a change of somebody else. A number and its unit are one value: alone, "72" would
 * mean something else once the unit in force is another one. What is as in the policy again counts as not written.
 */
export function withEdit(edits: Draft, inForce: Draft, field: string, value: string): Draft {
  const name = field.replace(/\.unit$/, "");
  const parts = [name, unitField(name)].filter((part) => part in inForce);
  const written: Draft = { ...Object.fromEntries(parts.map((part) => [part, edits[part] ?? inForce[part] ?? ""])), [field]: value };
  const others = Object.fromEntries(Object.entries(edits).filter(([part]) => !parts.includes(part)));
  return parts.every((part) => written[part] === inForce[part]) ? others : { ...others, ...written };
}

/** The number that a field stands for, or undefined while it is not one. */
function valueIn(draft: Draft, { name, unit }: Setting): number | undefined {
  const text = (draft[name] ?? "").trim().replaceAll(",", "");
  if (!/^\d{1,9}$/.test(text)) return undefined;
  return unit === undefined ? Number(text) : Number(text) * units[draft[unitField(name)] as Unit];
}

/** The settings with everything that the form has, as far as it can be read. */
export function settingsIn(draft: Draft, current: Settings): Settings {
  // Only these two: what else the answer of the server has does not belong into a request.
  const written: Settings = { policy: { ...current.policy, fourEyes: draft[fourEyesName] === "true" }, quotas: current.quotas };
  return settings.reduce((before, setting) => {
    const value = valueIn(draft, setting);
    return value === undefined ? before : setting.put(before, value);
  }, written);
}

export const show = ({ unit, noun, get }: Setting, of: Settings): string => {
  const value = get(of);
  if (unit !== undefined) return value === 0 ? "No least time" : formatSeconds(value, unit === "d");
  return noun === undefined ? formatCount(value) : `${formatCount(value)} ${value === 1 ? noun[0] : noun[1]}`;
};

/** What is wrong, by the name of the field. The rules between several fields are those of the contract. */
export function problemsIn(draft: Draft, current: Settings): Record<string, string> {
  const problems: Record<string, string> = {};
  for (const setting of settings) {
    const { name, range, unit } = setting;
    const value = valueIn(draft, setting);
    const [least, most] = range;
    const told = (n: number) => (unit === undefined ? formatCount(n) : n === 0 ? "0" : formatSeconds(n));
    if (value === undefined) problems[name] = "Write a whole number.";
    else if (value < least || value > most) problems[name] = `Write a value from ${told(least)} to ${told(most)}.`;
  }
  const { policy, quotas } = settingsIn(draft, current);
  const add = (name: string, problem: string | undefined) => {
    if (problem !== undefined && problems[name] === undefined) problems[name] = problem;
  };
  if (problems["policy.quorumN"] === undefined) add("policy.quorumM", quorumProblem({ m: policy.quorumM, n: policy.quorumN }));
  const window = policy.verificationWindowSeconds;
  if (window <= policy.closureMinIntervalSeconds) {
    add("policy.verificationWindowSeconds", `The clean runs alone take ${formatSeconds(policy.closureMinIntervalSeconds)}, so no attempt could succeed. Write a longer time.`);
  }
  const least = (policy.closureK - 1) * quotas.minCheckSpacingSeconds;
  if (window <= least) {
    add("policy.verificationWindowSeconds", `${formatCount(policy.closureK)} runs with ${formatSeconds(quotas.minCheckSpacingSeconds)} between them take ${formatSeconds(least)}, so no attempt could succeed. Write a longer time.`);
  }
  return problems;
}

export interface Change {
  name: string;
  label: string;
  before: string;
  after: string;
}

/** The settings that are different, in the order of the form. */
export function changesBetween(before: Settings, after: Settings): Change[] {
  const changed = groups.flatMap(({ title, settings: inGroup }) =>
    inGroup
      .filter(({ get }) => get(before) !== get(after))
      .map((setting) => ({
        name: setting.name,
        label: title === "Due dates" ? `Due, ${setting.label.toLowerCase()}` : setting.label,
        before: show(setting, before),
        after: show(setting, after),
      })),
  );
  if (before.policy.fourEyes === after.policy.fourEyes) return changed;
  const approvals = { name: fourEyesName, label: "Who approves a proposal", before: fourEyesWords(before.policy.fourEyes), after: fourEyesWords(after.policy.fourEyes) };
  return [...changed.filter(({ name }) => !name.startsWith("quotas.")), approvals, ...changed.filter(({ name }) => name.startsWith("quotas."))];
}
