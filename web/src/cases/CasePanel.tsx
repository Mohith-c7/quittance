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
      <h2 className="text-balance wrap-anywhere">{titleOf(c)}</h2>
      <p className="data wrap-anywhere text-ink-2">{targetOfCase(c)}</p>
      <div className="mt-3">
        <CaseChain of={c} large />
      </div>
      <section className={part}>
        <h3 className="mb-1.5">Last run</h3>
        {lastRun === undefined ? (
          <p className="text-ink-2">{c.mapping.verifiable ? "Not run" : "No recipe"}</p>
        ) : (
          <>
            <p className="font-bold">
              <RunVerdict run={lastRun} />
            </p>
            <p className="mb-1 text-small text-ink-2">
              <Time value={lastRun.concludedAt} />.{" "}
              {lastRun.verdict === "inconclusive" ? undecided(lastRun) : quorumText(lastRun.policy)}.
            </p>
            <dl>
              {lastRun.results.map((result) => {
                const seen = result.state === "observed" ? outcomes[result.outcome] : undefined;
                return (
                  <div
                    key={result.vantage.id}
                    className="grid grid-cols-[6rem_minmax(0,1fr)] gap-2.5 border-b border-line py-1 text-small last:border-b-0"
                  >
                    <dt className="wrap-anywhere">{isolated(result.vantage.name)}</dt>
                    <dd className="flex gap-1.5">
                      {seen !== undefined && <seen.Icon className={`mt-px size-4 ${seen.color}`} />}
                      {result.state === "observed"
                        ? `${seen?.label ?? ""}, ${lowerFirst(reasonText(result.outcomeReason))}`
                        : missingText[result.state]}
                    </dd>
                  </div>
                );
              })}
            </dl>
          </>
        )}
      </section>
      <section className={part}>
        <NextStep of={c} onAct={onAct} />
      </section>
      <section className={part}>
        <Facts>
          <Fact label="Due">
            <Due value={c.dueAt} />
          </Fact>
          <Fact label="Claimed by">
            {c.sources.map((source) => sourceNames[source]).join(", ")}
            {c.findings > 1 && ` (${String(c.findings)} findings)`}
          </Fact>
        </Facts>
        <div className="mt-3 max-md:grid">
          <ButtonLink to={`/cases/${c.id}`} state={back}>
            Open full case
          </ButtonLink>
        </div>
      </section>
    </SidePanel>
  );
}

const part = "mt-3 border-t border-line pt-3";

/** "Exposed, port open", but "Exposed, TLS failed". */
function lowerFirst(text: string): string {
  return /^[A-Z][a-z]/.test(text) ? text.charAt(0).toLowerCase() + text.slice(1) : text;
}
