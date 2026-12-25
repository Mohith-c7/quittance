import type { Case, CaseActionName, CaseDetail, NextStep as Step, Outcome } from "../api/cases";
import { usePageCommand } from "../app/pageCommands";
import { openForm } from "../app/requestedForm";
import { Button, ButtonLink, Key } from "../ui/Button";
import { useNow } from "../ui/clock";
import { useShortcut } from "../ui/keyboard";
import { Note } from "../ui/Notice";
import { outcomes } from "../ui/Outcome";
import { RunLink } from "./RunLink";
import { OutcomeDot } from "./SeenDot";
import {
  actionNames,
  atText,
  causes,
  claimLabel,
  countOf,
  eventReasons,
  fromNow,
  leastRole,
  nth,
  otherName,
  placeOf,
  titleOf,
  undecided,
} from "./words";

interface NextStepProps {
  of: Case;
  /** Everything on the page, where it is the page and not the panel. */
  detail?: CaseDetail;
  onAct: (action: CaseActionName) => void;
}

/** Who has to act, what follows from it, and the buttons for what this person may do. */
export function NextStep({ of: c, detail, onAct }: NextStepProps) {
  const now = useNow();
  const Heading = detail === undefined ? "h3" : "h2";
  const { title, text } = words(c, now);
  return (
    <>
      <div className="q-stack">
        <Heading className="q-h4">{title}</Heading>
        {detail !== undefined && <Cause detail={detail} />}
        <p className="q-subtle">{text}</p>
      </div>
      {c.nextStep.actor === "check" && <WhatFollows of={c} />}
      <Elsewhere of={c} />
      <CaseButtons of={c} onAct={onAct} />
    </>
  );
}

/** The way to a step that is done on another page. */
function Elsewhere({ of: c }: { of: Case }) {
  const to = placeOf(c);
  if (to === undefined || c.nextStep.actor !== "you") return null;
  const adds = c.nextStep.move === "add_vantage_point";
  return (
    <div className="mt-1 flex flex-wrap gap-2 max-md:grid">
      <ButtonLink variant="primary" to={to} {...(adds && { state: openForm })}>
        {adds ? "Add a vantage point" : `Prove ${c.block?.ownership.domain ?? c.hostname}`}
      </ButtonLink>
    </div>
  );
}

/** What brought the case back into the hands of people. */
function Cause({ detail: { case: c } }: { detail: CaseDetail }) {
  if (c.state !== "confirmed") return null;
  const { event, reason, runId } = c.stateChange;
  const see = runId !== undefined && <RunLink runId={runId}>See the run</RunLink>;
  if (event === "regression") {
    return (
      <Note tone="exposed">
        <b>Reopened.</b> The case was closed as verified, and then a quorum saw the exposure again. {see}
      </Note>
    );
  }
  if (reason === "still_exposed") {
    return (
      <Note tone="exposed">
        <b>The last fix did not work.</b> {eventReasons.still_exposed}. {see}
      </Note>
    );
  }
  if (reason === "verification_stalled") {
    return (
      <Note>
        <b>The last attempt ran out of time.</b> {eventReasons.verification_stalled}.
      </Note>
    );
  }
  return null;
}

function words(c: Case, now: Date): { title: string; text: string } {
  const step = c.nextStep;
  switch (step.actor) {
    case "you":
      return yourMove(c);
    case "check":
      return waiting(step, now);
    case "other":
      return someoneElse(c, step);
    case "nobody":
      return step.reason === "no_recipe"
        ? {
            title: "No next step",
            text: `${c.mapping.verifiable ? "" : `${causes[c.mapping.cause]} `}So Quittance can neither confirm the claim nor show that it is gone.`,
          }
        : {
            title: "Nothing to do",
            text: "A quorum looked and did not see it. If another finding reports the same, it is checked again.",
          };
  }
}

function yourMove(c: Case): { title: string; text: string } {
  const { nextStep, lastRun, block } = c;
  if (nextStep.actor !== "you") throw new Error("this is not the move of the caller");
  switch (nextStep.move) {
    case "claim_fix":
      return {
        title: `Your move: ${c.fixAttempts > 0 ? "claim the next fix" : "claim the fix"}`,
        text:
          c.state === "remediating"
            ? "Once the exposure is gone, claim the fix. Runs from the vantage points then have to show that it is gone."
            : "Fix the exposure, then claim the fix. Runs from the vantage points then have to show that it is gone.",
      };
    case "check_again":
      return {
        title: "Your move: check again",
        text: `The automatic retries are used up.${lastRun === undefined ? "" : ` ${undecided(lastRun)}.`}`,
      };
    case "prove_domain": {
      const domain = block?.ownership.domain ?? c.hostname;
      return {
        title: `Your move: prove ${domain}`,
        text: `No check may run before DNS shows that the organisation controls ${domain}. The checks of this case start by themselves once it does.`,
      };
    }
    case "add_vantage_point":
      return { title: "Your move: add a vantage point", text: tooFew(c) };
  }
}

const tooFew = ({ lastRun, verification }: Case) => {
  const m = verification?.rule.m ?? lastRun?.policy.m;
  const needed = m === undefined ? "Fewer vantage points are available than have to agree" : `${countOf(m, "vantage point has", "vantage points have")} to agree, and fewer are available`;
  return `${needed}, so no run can decide.`;
};

function waiting(step: Extract<Step, { actor: "check" }>, now: Date): { title: string; text: string } {
  const which = step.purpose === "regression" ? "The next check of the closed case" : "The next check";
  if (step.running) {
    return { title: "Nothing for you to do", text: "A check is under way. Its result decides what happens to this case:" };
  }
  const left = step.at === undefined ? "" : fromNow(step.at, now);
  const when = step.at === undefined ? "is planned" : left === "" ? "is due now" : `runs ${atText(step.at, now)}, ${left}`;
  return { title: "Nothing for you to do", text: `${which} ${when}. It decides what happens to this case:` };
}

function someoneElse(c: Case, step: Extract<Step, { actor: "other" }>): { title: string; text: string } {
  const name = otherName(step);
  if (step.who === "operator") return { title: "Waiting for an operator", text: `${tooFew(c)} Only an operator of the installation can add one.` };
  const does = {
    claim_fix: "claims the fix",
    check_again: "starts another check",
    prove_domain: `proves ${c.block?.ownership.domain ?? "the domain"}`,
    add_vantage_point: "adds a vantage point",
  }[step.move];
  if (step.who === "person") {
    return { title: `Waiting for ${name}`, text: `${name} started work on it. The case waits until the exposure is gone and ${name} ${does}.` };
  }
  return { title: `Waiting for ${leastRole(step.roles)}`, text: `The case goes on when ${leastRole(step.roles)} ${does}. Your role only reads cases.` };
}

/** What each result of the next run would do. */
function WhatFollows({ of: c }: { of: Case }) {
  const follows = followsOf(c);
  return (
    <ul className="q-stack q-text-s q-subtle">
      {(["not_exposed", "exposed", "inconclusive"] as const).map((outcome) => (
        <li key={outcome} className="flex items-start gap-2">
          <OutcomeDot outcome={outcome} className="mt-0.5" />
          <span className="min-w-0">
            <span className="q-strong">{outcomes[outcome].label}:</span> {follows[outcome]}
          </span>
        </li>
      ))}
    </ul>
  );
}

function followsOf(c: Case): Record<Outcome, string> {
  const { nextStep, verification, lastRun } = c;
  if (nextStep.actor === "check" && nextStep.purpose === "verify_fix" && verification !== undefined) {
    const { rule, cleanRuns, closesIfNextIsClean } = verification;
    const missing = rule.k - cleanRuns - 1;
    const next = `${nth(cleanRuns + 1, "clean run")}.`;
    const quorum = rule.m === rule.n && rule.n === 1 ? "Back to Confirmed." : `If ${String(rule.m)} of ${String(rule.n)} agree, back to Confirmed.`;
    return {
      not_exposed: closesIfNextIsClean
        ? `${next} The case closes as verified and stays on watch.`
        : missing > 0
          ? `${next} ${countOf(missing, "more is", "more are")} needed.`
          : `${next} The runs do not span the minimum time yet.`,
      exposed: rule.n === 1 ? quorum : `${quorum} A single sighting restarts the count.`,
      inconclusive: cleanRuns === 0 ? "The run is not counted." : `The run is not counted. The ${cleanRuns === 1 ? "clean run remains" : `${String(cleanRuns)} clean runs remain`}.`,
    };
  }
  if (nextStep.actor === "check" && nextStep.purpose === "regression") {
    return {
      not_exposed: "The case stays closed and is checked again later.",
      exposed: "The case opens again as Confirmed.",
      inconclusive: "The case stays closed. The next check is on time.",
    };
  }
  return {
    not_exposed: "The case becomes Not reproduced.",
    exposed: "The case becomes Confirmed and gets a due date.",
    inconclusive: lastRun === undefined ? "It is tried again." : "It is tried again, or waits for somebody once the retries are used up.",
  };
}

const refusals = {
  no_ownership_proof: "It needs the proof of the domain first.",
  check_running: "A check is under way.",
  check_spacing: "This host name was checked only just now.",
  run_quota_exceeded: "The quota of runs is used up.",
};

const keys: Partial<Record<CaseActionName, string>> = { claim_fix: "f", start_work: "s" };

/** Every act that is possible in the state of the case, the one that it waits for first. */
export function CaseButtons({ of: c, onAct }: { of: Case; onAct: (action: CaseActionName) => void }) {
  const { nextStep } = c;
  const next = nextStep.actor === "you" ? nextStep.move : undefined;
  const now = useNow();
  const buttons = c.actions.flatMap((entry): { action: CaseActionName; unavailable: string | undefined }[] => {
    if (entry.allowed) return [{ action: entry.action, unavailable: undefined }];
    // The others do not belong to the state, or the person can never do them.
    if (!(entry.reason in refusals)) return [];
    // A new case is checked by itself once its domain is proven, as its next step says.
    if (entry.action === "check_again" && entry.reason === "no_ownership_proof") return [];
    const retry = entry.retryAt === undefined ? "" : ` It is possible again ${atText(entry.retryAt, now)}.`;
    return [{ action: entry.action, unavailable: refusals[entry.reason as keyof typeof refusals] + retry }];
  });
  if (buttons.length === 0) return null;
  buttons.sort((a, b) => Number(b.action === next) - Number(a.action === next));
  return (
    <div className="mt-1 flex flex-wrap gap-2 max-md:[&>button]:flex-1">
      {buttons.map(({ action, unavailable }) => (
        <ActButton
          key={action}
          label={action === "claim_fix" ? claimLabel(c) : actionNames[action]}
          about={titleOf(c)}
          shortcut={unavailable === undefined ? keys[action] : undefined}
          primary={action === next}
          unavailable={unavailable}
          onPress={() => {
            onAct(action);
          }}
        />
      ))}
    </div>
  );
}

interface ActButtonProps {
  label: string;
  about: string;
  shortcut: string | undefined;
  primary: boolean;
  unavailable: string | undefined;
  onPress: () => void;
}

function ActButton({ label, about, shortcut, primary, unavailable, onPress }: ActButtonProps) {
  return (
    <>
      <Button variant={primary ? "primary" : "secondary"} unavailable={unavailable} onClick={onPress}>
        {label}
        {shortcut !== undefined && <Key>{shortcut}</Key>}
      </Button>
      {shortcut !== undefined && <OnKey shortcut={shortcut} label={label} run={onPress} />}
      {unavailable === undefined && <InPalette label={`${label}: ${about}`} run={onPress} />}
    </>
  );
}

/** Works only while the button is shown. */
function OnKey({ shortcut, label, run }: { shortcut: string; label: string; run: () => void }) {
  useShortcut(shortcut, label, run);
  return null;
}

function InPalette({ label, run }: { label: string; run: () => void }) {
  usePageCommand(label, run);
  return null;
}
