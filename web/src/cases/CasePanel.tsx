import type { Case, CaseActionName } from "../api/cases";
import { isolated } from "../ui/bidi";
import { ButtonLink } from "../ui/Button";
import { CaseStateMark } from "../ui/CaseState";
import { Due } from "../ui/Due";
import { Fact, Facts } from "../ui/Facts";
import { missingText, outcomes, reasonText } from "../ui/Outcome";
import { SeverityMark } from "../ui/Severity";
import { SidePanel } from "../ui/SidePanel";
import { Time } from "../ui/Time";
import { CaseChain } from "./chain";
import { NextStep } from "./NextStep";
import { RunVerdict } from "./RunVerdict";
import { SeenDot } from "./SeenDot";
import type { BackToList } from "./view";
import { quorumText, sourceNames, targetOfCase, titleOf, undecided } from "./words";

interface CasePanelProps {
  of: Case;
  onAct: (action: CaseActionName) => void;
  onPrevious: (() => void) | undefined;
  onNext: (() => void) | undefined;
  onClose: () => void;
  opener: () => HTMLElement | null;
  slide: boolean;
  back: BackToList;
}

/** What somebody needs to decide about the selected case. All of it is in the row, so it opens at once. */
export function CasePanel({ of: c, onAct, back, ...panel }: CasePanelProps) {
  const { lastRun } = c;
  return (
    <SidePanel
      label="Selected case"
      noun="case"
      head={
        <>
          <CaseStateMark state={c.state} />
          <SeverityMark severity={c.severity} />
        </>
      }
      {...panel}
    >
      <div className="q-stack gap-5">
        <div className="q-stack gap-1">
          <h2 className="q-h2 text-balance wrap-anywhere">{titleOf(c)}</h2>
          <p className="q-mono q-subtle wrap-anywhere">{targetOfCase(c)}</p>
        </div>
        <section aria-label="Next step" className={`q-message ${c.nextStep.actor === "you" ? "q-tone-brand" : ""}`}>
          <div className="q-message__body gap-3">
            <NextStep of={c} onAct={onAct} />
          </div>
        </section>
        <section className="q-stack gap-3">
          <h3 className="q-overline">Chain of evidence</h3>
          <CaseChain of={c} large />
        </section>
        <section className="q-stack gap-3">
          <h3 className="q-overline">Last run</h3>
          {lastRun === undefined ? (
            <p className="q-subtle">{c.mapping.verifiable ? "Not run" : "No recipe"}</p>
          ) : (
            <>
              <div className="q-stack gap-1">
                <p>
                  <RunVerdict run={lastRun} />
                </p>
                <p className="q-text-s q-subtle">
                  <Time value={lastRun.concludedAt} />.{" "}
                  {lastRun.verdict === "inconclusive" ? undecided(lastRun) : quorumText(lastRun.policy)}.
                </p>
              </div>
              <dl className="q-stack">
                {lastRun.results.map((result) => (
                  <div key={result.vantage.id} className="flex items-start gap-2">
                    <SeenDot result={result} className="mt-1" />
                    <dt className="min-w-0 flex-1 wrap-anywhere">{isolated(result.vantage.name)}</dt>
                    <dd className="q-text-s q-subtle min-w-0 flex-1 pt-0.5 text-right wrap-anywhere">
                      {result.state === "observed"
                        ? `${outcomes[result.outcome].label}, ${lowerFirst(reasonText(result.outcomeReason))}`
                        : missingText[result.state]}
                    </dd>
                  </div>
                ))}
              </dl>
            </>
          )}
        </section>
        <Facts>
          <Fact label="Due">
            {c.dueAt !== undefined && (
              <>
                <Time value={c.dueAt} />,{" "}
              </>
            )}
            <Due value={c.dueAt} />
          </Fact>
          <Fact label="Claimed by">
            {c.sources.map((source) => sourceNames[source]).join(", ")}
            {c.findings > 1 && ` (${String(c.findings)} findings)`}
          </Fact>
        </Facts>
        <ButtonLink to={`/cases/${c.id}`} state={back} className="w-full">
          Open full case
        </ButtonLink>
      </div>
    </SidePanel>
  );
}

/** "Exposed, port open", but "Exposed, TLS failed". */
function lowerFirst(text: string): string {
  return /^[A-Z][a-z]/.test(text) ? text.charAt(0).toLowerCase() + text.slice(1) : text;
}
