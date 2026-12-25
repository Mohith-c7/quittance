import type { CSSProperties } from "react";

import type { DomainCheck, DomainCheckResult, NameServerAnswer } from "../api/assets";
import { isolated } from "../ui/bidi";
import { missingText, OutcomeMark } from "../ui/Outcome";
import { VantageLink } from "../vantages/VantageLink";
import { classNames } from "../vantages/words";
import { answerText, proofReason, serversOf } from "./words";

/** An answer is a fact and has no colour. A dashed edge sets the record apart from its absence, and only an answer that settles nothing is amber. */
const answerStyles: Record<NameServerAnswer["result"], string> = {
  match: "q-tone-neutral",
  no_match: "q-lozenge--outline q-tone-neutral",
  alias: "q-lozenge--outline q-tone-neutral",
  not_authoritative: "q-tone-warning",
  no_answer: "q-tone-warning",
};

/** What one vantage point got from one name server, which can have several addresses. */
function Answers({ answers }: { answers: readonly NameServerAnswer[] }) {
  if (answers.length === 0) return <span className="q-subtlest">Not asked</span>;
  const same = answers.every((answer) => answerText(answer) === answerText(answers[0] as NameServerAnswer));
  return (
    <span className="grid justify-items-start gap-1">
      {(same ? answers.slice(0, 1) : answers).map((answer) => (
        <span key={answer.address}>
          <span className={`q-lozenge ${answerStyles[answer.result]}`}>{answerText(answer)}</span>
          {!same && <span className="q-mono q-subtle block">{answer.address}</span>}
        </span>
      ))}
    </span>
  );
}

function Result({ of: result }: { of: DomainCheckResult }) {
  return result.state === "observed" ? (
    <>
      <OutcomeMark outcome={result.outcome} proof />
      <span className="q-text-s q-subtle block">{proofReason(result)}</span>
    </>
  ) : (
    <>
      <span className="q-subtle">{missingText[result.state]}</span>
      <span className="q-text-s q-subtle block">Not counted</span>
    </>
  );
}

/** With more vantage points than this the columns are narrower than the answers in them. */
const mostColumns = 3;

/**
 * Every name server for every vantage point. Where the columns do not fit, each name server is a record with a line for each
 * vantage point (.q-servers). The roles are explicit, because browsers drop those of table elements displayed as blocks.
 */
export function ServerTable({ check: { results } }: { check: DomainCheck }) {
  return (
    <div className="q-frame" style={{ "--many": results.length > mostColumns ? 1 : 0 } as CSSProperties}>
      <div className="q-tablewrap">
        <table role="table" aria-label="What each name server answered" className="q-table q-servers">
          <thead role="rowgroup">
            <tr role="row">
              <th role="columnheader" scope="col">
                Name server
              </th>
              {results.map(({ vantage }) => (
                <th key={vantage.id} role="columnheader" scope="col" className="py-1.5">
                  <VantageLink {...vantage} />
                  <span className="q-text-s q-subtlest block">{classNames[vantage.class]}</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody role="rowgroup">
            {serversOf(results).map((server) => (
              <tr key={server} role="row">
                <th role="rowheader" scope="row">
                  <span className="q-mono">{server}</span>
                </th>
                {results.map((result) => (
                  <td key={result.vantage.id} role="cell" data-point={isolated(result.vantage.name)}>
                    {result.state === "observed" ? (
                      <Answers answers={result.nameServers.filter(({ name }) => name === server)} />
                    ) : (
                      <span className="q-subtlest">{missingText[result.state]}</span>
                    )}
                  </td>
                ))}
              </tr>
            ))}
            <tr role="row">
              <th role="rowheader" scope="row">
                <span className="q-strong">Result</span>
              </th>
              {results.map((result) => (
                <td key={result.vantage.id} role="cell" data-point={isolated(result.vantage.name)}>
                  <div>
                    <Result of={result} />
                  </div>
                </td>
              ))}
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  );
}
