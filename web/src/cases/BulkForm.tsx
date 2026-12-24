import { useState, type ReactNode } from "react";

import { actOnCase, type Case } from "../api/cases";
import { describeError, isOutcomeUnknown } from "../api/errors";
import { useSession } from "../session/session";
import { Button } from "../ui/Button";
import { CaseStateMark, caseStates } from "../ui/CaseState";
import { formatCount } from "../ui/clock";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Fact, Facts } from "../ui/Facts";
import { Actions } from "../ui/Form";
import { AlertIcon } from "../ui/icons";
import { Note } from "../ui/Notice";
import { Recorded, RuleFact } from "./CaseForms";
import { useRefreshCases, useStoreCase } from "./data";
import { titleOf } from "./words";

export type BulkAct = "claim_fix" | "start_work";

const cases = (n: number) => `${formatCount(n)} ${n === 1 ? "case" : "cases"}`;

const texts = {
  claim_fix: {
    title: (n: number) => `Claim that ${cases(n)} ${n === 1 ? "is" : "are"} fixed?`,
    button: (n: number) => `Claim the fix for ${cases(n)}`,
    pending: "Claiming…",
    done: (n: number) => `${cases(n)} ${n === 1 ? "is" : "are"} now being verified`,
    refused: "A fix can be claimed only while a case is Confirmed or Remediating and its domain is proven.",
    state: "verifying",
  },
  start_work: {
    title: (n: number) => `Start work on ${cases(n)}?`,
    button: (n: number) => `Start work on ${cases(n)}`,
    pending: "Starting…",
    done: (n: number) => `Work has started on ${cases(n)}`,
    refused: "Work can start only while a case is Confirmed.",
    state: "remediating",
  },
} as const;

type Result = { of: Case; error?: Error };
type Failed = Required<Result>;

interface BulkFormProps {
  action: BulkAct;
  of: readonly Case[];
  /** `done` once something has been sent, so that the marks are of no more use. */
  onClose: (done: boolean) => void;
}

/** The same act on several cases. Each is an entry of its own, and each can fail on its own. */
export function BulkForm({ action, of, onClose }: BulkFormProps) {
  const text = texts[action];
  const store = useStoreCase();
  const refresh = useRefreshCases();
  const { user } = useSession();
  const applies = of.filter((c) => c.actions.some((entry) => entry.action === action && entry.allowed));
  const left = of.filter((c) => !applies.includes(c));
  const [results, setResults] = useState<readonly Result[]>([]);
  const [phase, setPhase] = useState<"ask" | "working" | "done">("ask");

  const submit = async () => {
    setPhase("working");
    // One after another: each changes the ledger, which takes one entry at a time.
    for (const c of applies) {
      let result: Result;
      try {
        store(await actOnCase(action, c));
        result = { of: c };
      } catch (error) {
        result = { of: c, error: error instanceof Error ? error : new Error(String(error)) };
      }
      setResults((before) => [...before, result]);
    }
    // A refusal means that a case is not what the list shows, and an answer that says nothing that it may not be.
    refresh();
    setPhase("done");
  };

  const failed = results.filter((result): result is Failed => result.error !== undefined);
  const unknown = failed.filter(({ error }) => isOutcomeUnknown(error));
  const refused = failed.filter(({ error }) => !isOutcomeUnknown(error));
  const recorded = results.length - failed.length;
  if (phase === "done") {
    return (
      <Dialog
        title={recorded > 0 ? text.done(recorded) : unknown.length > 0 ? "It is not known what was recorded" : "Nothing was recorded"}
        onClose={() => {
          onClose(true);
        }}
      >
        <p role="status">
          {(recorded > 0 || unknown.length === 0) &&
            `${formatCount(recorded)} of ${cases(results.length)} ${results.length === 1 ? "was" : "were"} recorded on the ledger. `}
          {unknown.length > 0 && `For ${formatCount(unknown.length)} of ${cases(results.length)} the server has not said what happened.`}
        </p>
        <Failures title="Not known whether recorded" of={unknown}>
          The list reads these cases again. Look at their state there before you repeat the act.
        </Failures>
        <Failures title="Not recorded" of={refused} />
        <div className="mt-4">
          <Actions>
            <Button
              variant="primary"
              onClick={() => {
                onClose(true);
              }}
            >
              Close
            </Button>
          </Actions>
        </div>
      </Dialog>
    );
  }
  return (
    <Dialog
      title={text.title(applies.length)}
      persistent={phase === "working"}
      onClose={() => {
        onClose(false);
      }}
    >
      <ul className="grid max-h-56 gap-1 overflow-y-auto border-y border-line py-2" tabIndex={0} aria-label="Cases">
        {applies.map((c) => (
          <li key={c.id} className="flex flex-wrap items-baseline justify-between gap-x-3">
            <Name of={c} />
            <CaseStateMark state={c.state} />
          </li>
        ))}
      </ul>
      {left.length > 0 && (
        <div className="mt-3">
          <Note>
            <b>
              {cases(left.length)} {left.length === 1 ? "is" : "are"} left out.
            </b>{" "}
            {text.refused}
            <ul className="mt-1">
              {left.map((c) => (
                <li key={c.id}>
                  {titleOf(c)}, {c.hostname}: {caseStates[c.state].label}
                </li>
              ))}
            </ul>
          </Note>
        </div>
      )}
      <Recorded>
        <Facts>
          <Fact label="Entries">One for each case</Fact>
          <Fact label="By">{user.displayName}</Fact>
          <Fact label="New state">
            <CaseStateMark state={text.state} />
          </Fact>
          {action === "claim_fix" && (
            <>
              <RuleFact />
              <Fact label="Closure">A claim closes no case. Runs have to show that the exposures are gone.</Fact>
            </>
          )}
        </Facts>
      </Recorded>
      <div className="mt-4">
        <Actions>
          <Button variant="primary" pending={phase === "working"} pendingLabel={text.pending} onClick={() => void submit()}>
            {text.button(applies.length)}
          </Button>
          {phase === "ask" && <CancelButton />}
          <p role="status" className="self-center text-small text-ink-2">
            {phase === "working" && `${formatCount(results.length)} of ${formatCount(applies.length)}`}
          </p>
        </Actions>
      </div>
    </Dialog>
  );
}

function Failures({ title, of, children }: { title: string; of: readonly Failed[]; children?: ReactNode }) {
  if (of.length === 0) return null;
  return (
    <section aria-label={title} className="mt-4 border-t border-line pt-3">
      <h3 className="mb-1.5 flex items-center gap-1.5">
        <AlertIcon />
        {title}
      </h3>
      {children !== undefined && <p className="mb-2">{children}</p>}
      <ul className="grid gap-2">
        {of.map(({ of: c, error }) => (
          <li key={c.id}>
            <Name of={c} />
            <span className="block text-small text-ink-2">{describeError(error)}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Name({ of: c }: { of: Case }) {
  return (
    <span className="min-w-0 wrap-anywhere">
      <span className="font-medium">{titleOf(c)}</span> <span className="text-small text-ink-2">{c.hostname}</span>
    </span>
  );
}
