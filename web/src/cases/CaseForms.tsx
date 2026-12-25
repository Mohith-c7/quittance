import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";

import type { Case, CaseActionName, CaseDetail, ClosingRule } from "../api/cases";
import { getPolicy } from "../api/client";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { SeeEntry } from "../ledger/EntryLink";
import { useOrganizationKey, usePermission, useSession } from "../session/session";
import { Button } from "../ui/Button";
import { CaseStateMark, caseStates } from "../ui/CaseState";
import { useNow } from "../ui/clock";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Fact, Facts } from "../ui/Facts";
import { Actions } from "../ui/Form";
import { useMessages } from "../ui/Messages";
import { Notice } from "../ui/Notice";
import { Time } from "../ui/Time";
import { useCaseAction, useRefreshCase } from "./data";
import { RunVerdict } from "./RunVerdict";
import { atText, ruleText, targetOfCase, titleOf, undecided } from "./words";

interface FormText {
  title: (c: Case) => string;
  button: string;
  pending: string;
  /** What the message says that did not happen. */
  failed: string;
}

const texts: Record<CaseActionName, FormText> = {
  claim_fix: {
    title: (c) => `Claim that ${titleOf(c)} is fixed?`,
    button: "Claim the fix",
    pending: "Claiming…",
    failed: "The fix was not claimed",
  },
  start_work: {
    title: (c) => `Start work on ${titleOf(c)}?`,
    button: "Start work",
    pending: "Starting…",
    failed: "Work was not started",
  },
  withdraw_work: {
    title: (c) => `Withdraw the work on ${titleOf(c)}?`,
    button: "Withdraw the work",
    pending: "Withdrawing…",
    failed: "The work was not withdrawn",
  },
  check_again: {
    title: (c) => `Check ${titleOf(c)} again?`,
    button: "Check again",
    pending: "Starting…",
    failed: "No check was started",
  },
};

/** The policy that a claim fixes now, for the forms that tell what will be recorded. */
export function useClosingRule(): { rule: ClosingRule | undefined; pending: boolean } {
  const key = useOrganizationKey("policy");
  const allowed = usePermission("policy.read");
  const query = useQuery({ queryKey: key, queryFn: ({ signal }) => getPolicy(signal), enabled: allowed });
  const policy = query.data?.policy;
  return {
    pending: query.isLoading,
    rule: policy && {
      m: policy.quorumM,
      n: policy.quorumN,
      k: policy.closureK,
      minIntervalSeconds: policy.closureMinIntervalSeconds,
      windowSeconds: policy.verificationWindowSeconds,
    },
  };
}

/** What the ledger or the page will hold after the button, and what does not happen. */
export function Recorded({ title = "What will be recorded", children }: { title?: string | undefined; children: ReactNode }) {
  return (
    <section className="q-message">
      <div className="q-message__body gap-3">
        <h3 className="q-message__title">{title}</h3>
        {children}
      </div>
    </section>
  );
}

export function RuleFact() {
  const { rule, pending } = useClosingRule();
  return (
    <Fact label="Closing rule">
      {rule !== undefined ? capital(ruleText(rule)) : pending ? "Loading…" : "The policy in force at that moment"}
    </Fact>
  );
}

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** Refusals that mean that somebody or a check was faster. Nothing was recorded for this attempt. */
const isStale = (error: Error | null) => hasCode(error, "case_changed") || hasCode(error, "illegal_transition");

/** The case as it is after an attempt that failed. */
type Seen = Case | "reading" | "unreadable";

/** Whether the case is as this form shows it, so that the same act can be sent again. */
const isUnchanged = (before: Case, now: Case, action: CaseActionName) =>
  now.version === before.version && now.actions.some((entry) => entry.action === action && entry.allowed);

interface CaseFormProps {
  action: CaseActionName;
  of: Case;
  onClose: () => void;
}

/** One form for each act on a case (DESIGN.md, 6.11). Only its named button writes. */
export function CaseForm({ action, of: c, onClose }: CaseFormProps) {
  const text = texts[action];
  const act = useCaseAction(action);
  const refresh = useRefreshCase();
  const messages = useMessages();
  const now = useNow();
  const { user } = useSession();
  const [seen, setSeen] = useState<Seen>();
  // An attempt got no clear answer. From then on a change of the case can be the person's own act.
  const [unsure, setUnsure] = useState(false);

  const submit = () => {
    setSeen(undefined);
    act.mutate(c, {
      onSuccess: (detail) => {
        messages.success({
          ...doneText(action, detail, now),
          ...(action !== "check_again" && { action: <SeeEntry entry={detail.case.stateChange.entry} /> }),
        });
        onClose();
      },
      onError: (error) => {
        const unknown = isOutcomeUnknown(error);
        if (!unknown && !isStale(error)) return;
        if (unknown) setUnsure(true);
        setSeen("reading");
        refresh(c.id).then(
          (detail) => {
            setSeen(detail.case);
          },
          () => {
            setSeen("unreadable");
          },
        );
      },
    });
  };

  const over = isStale(act.error) || (typeof seen === "object" && !isUnchanged(c, seen, action));
  return (
    // What the server answers is told here and nowhere else, so the form stays until it has.
    <Dialog title={text.title(c)} persistent={act.isPending} onClose={onClose}>
      <div className="q-stack gap-4">
        <p className="q-mono q-subtle wrap-anywhere">{targetOfCase(c)}</p>
        {c.lastRun !== undefined && (
          <section className="q-stack gap-1">
            <h3 className="q-overline">Last run</h3>
            <RunVerdict run={c.lastRun} />
            <p className="q-text-s q-subtle">
              <Time value={c.lastRun.concludedAt} />
              {c.lastRun.verdict === "inconclusive" && `. ${undecided(c.lastRun)}`}
            </p>
          </section>
        )}
        <Recorded title={action === "check_again" ? "What will happen" : undefined}>
          <Facts>
            {action !== "check_again" && <Fact label="By">{user.displayName}</Fact>}
            <Content action={action} of={c} />
          </Facts>
        </Recorded>
        {act.error !== null && (
          <Notice tone="error">
            <Failure action={action} of={c} error={act.error} seen={seen} unsure={unsure} />
          </Notice>
        )}
        <Actions>
          {over ? (
            <Button variant="primary" onClick={onClose}>
              Show the case
            </Button>
          ) : (
            <>
              <Button
                variant="primary"
                pending={act.isPending || seen === "reading"}
                pendingLabel={seen === "reading" ? "Reading the case…" : text.pending}
                onClick={submit}
              >
                {text.button}
              </Button>
              <CancelButton unavailable={act.isPending ? "Wait for the answer. It says whether this was recorded." : undefined} />
            </>
          )}
        </Actions>
      </div>
    </Dialog>
  );
}

interface FailureProps {
  action: CaseActionName;
  /** The case as the form shows it. */
  of: Case;
  error: Error;
  seen: Seen | undefined;
  unsure: boolean;
}

/** What went wrong, and what became of the case. It says that nothing was recorded only if that is certain. */
function Failure({ action, of: c, error, seen, unsure }: FailureProps) {
  const now = typeof seen === "object" ? seen : undefined;
  if (isStale(error)) {
    return (
      <>
        <b>{unsure ? "The case has changed." : "The case changed while you were reading."}</b>{" "}
        {now !== undefined && `It is now ${caseStates[now.state].label}. `}
        {unsure ? "This attempt recorded nothing, but an earlier one had no clear answer, so the change can be your own." : "Nothing was recorded."}
      </>
    );
  }
  if (!isOutcomeUnknown(error)) {
    return (
      <>
        <b>{unsure ? "This attempt was refused." : `${texts[action].failed}.`}</b> {describeError(error)}
      </>
    );
  }
  return (
    <>
      <b>It is not known whether this was recorded.</b> {describeError(error)}{" "}
      {seen === "reading" && "The case is being read again."}
      {seen === "unreadable" && "The case could not be read again either. A second attempt records nothing if the first one has changed the case."}
      {now !== undefined && afterwards(action, c, now)}
    </>
  );
}

function afterwards(action: CaseActionName, before: Case, now: Case): string {
  const { label } = caseStates[now.state];
  if (isUnchanged(before, now, action)) return `The case is still ${label} and has no new entry, so you can try again.`;
  if (action === "check_again" && now.version === before.version && now.nextStep.actor === "check") {
    return `A check is ${now.nextStep.running ? "under way" : "planned"} now. It can be the one that you asked for.`;
  }
  return `The case has changed and is now ${label}. That can be your own act. Its signed record says who did what.`;
}

function Content({ action, of: c }: { action: CaseActionName; of: Case }) {
  switch (action) {
    case "claim_fix":
      return (
        <>
          <Fact label="New state">
            <CaseStateMark state="verifying" />
          </Fact>
          <RuleFact />
          <Fact label="First run">Planned as soon as the claim is recorded</Fact>
          <Fact label="Closure">
            The claim does not close the case. Runs from the vantage points have to show that the exposure is gone.
          </Fact>
        </>
      );
    case "start_work":
      return (
        <>
          <Fact label="New state">
            <CaseStateMark state="remediating" />
          </Fact>
          <Fact label="Meaning">You are fixing it. The case then waits for you to claim the fix.</Fact>
        </>
      );
    case "withdraw_work":
      return (
        <>
          <Fact label="New state">
            <CaseStateMark state="confirmed" />
          </Fact>
          <Fact label="Meaning">Nobody is fixing it any more. The exposure and the due date stay as they are.</Fact>
        </>
      );
    case "check_again":
      return (
        <>
          <Fact label="Run">One more, with the same recipe from every vantage point that is available</Fact>
          <Fact label="Quotas">It counts like any other run</Fact>
          <Fact label="State">{caseStates[c.state].label}, until a run settles the claim</Fact>
          <Fact label="Record">The result becomes a ledger entry</Fact>
        </>
      );
  }
}

/** Repeats what the server has recorded. */
function doneText(action: CaseActionName, { case: c }: CaseDetail, now: Date) {
  const entry = `entry #${String(c.stateChange.entry)}`;
  switch (action) {
    case "claim_fix": {
      const at = c.verification?.nextRunAt;
      return {
        title: `Fix claimed as ${entry}`,
        detail: `${titleOf(c)} is now Verifying.${at === undefined ? "" : ` The first run is planned ${atText(at, now)}.`}`,
      };
    }
    case "start_work":
      return { title: `Work started as ${entry}`, detail: `${titleOf(c)} is now Remediating.` };
    case "withdraw_work":
      return { title: `Work withdrawn as ${entry}`, detail: `${titleOf(c)} is now Confirmed.` };
    case "check_again":
      return { title: "A check is under way", detail: `The result for ${titleOf(c)} becomes the next entry.` };
  }
}
