import type { DomainCheck, NameServerAnswer } from "../api/assets";
import { classes } from "../cases/RunEvidence";
import { CouldNotTellIcon, NotPublishedIcon, PublishedIcon } from "../ui/icons";
import { missingText, OutcomeMark } from "../ui/Outcome";
import { VantageLink } from "../vantages/VantageLink";
import { answerText, proofReason, serversOf, verdictText } from "./words";

const marks: Record<NameServerAnswer["result"], { Icon: typeof PublishedIcon; color: string }> = {
  match: { Icon: PublishedIcon, color: "" },
  no_match: { Icon: NotPublishedIcon, color: "" },
  alias: { Icon: NotPublishedIcon, color: "" },
  not_authoritative: { Icon: CouldNotTellIcon, color: "text-unsure" },
  no_answer: { Icon: CouldNotTellIcon, color: "text-unsure" },
};

/** What one vantage point got from one name server, which can have several addresses. */
function Answers({ answers }: { answers: readonly NameServerAnswer[] }) {
  if (answers.length === 0) return <span className="text-ink-2">Not asked</span>;
  const same = answers.every((answer) => answerText(answer) === answerText(answers[0] as NameServerAnswer));
  return (same ? answers.slice(0, 1) : answers).map((answer) => {
    const { Icon, color } = marks[answer.result];
    return (
      <span key={answer.address} className="flex items-start gap-1.5">
        <Icon className={`mt-0.5 size-4 ${color}`} />
        <span className="min-w-0">
          {answerText(answer)}
          {!same && <span className="data block text-ink-2 wrap-anywhere">{answer.address}</span>}
        </span>
      </span>
    );
  });
}

const tones = { exposed: "bg-ground", not_exposed: "bg-ground", inconclusive: "bg-unsure-soft" };

/** Where there is no room for a column for each server, each vantage point is a block with a line for each. */
const layouts = {
  few: {
    block: "max-md:block",
    head: "max-md:sr-only",
    row: "max-md:block max-md:py-2",
    cell: "py-2.5 pr-2.5 align-top max-md:block max-md:py-1 max-md:pr-0",
    label: "md:hidden",
    verdict: "max-md:block max-md:px-2.5 max-md:py-2",
    verdictCell: "max-md:block max-md:p-0",
  },
  many: {
    block: "@max-[58rem]:block",
    head: "@max-[58rem]:sr-only",
    row: "@max-[58rem]:block @max-[58rem]:py-2",
    cell: "py-2.5 pr-2.5 align-top @max-[58rem]:block @max-[58rem]:py-1 @max-[58rem]:pr-0",
    label: "@min-[58rem]:hidden",
    verdict: "@max-[58rem]:block @max-[58rem]:px-2.5 @max-[58rem]:py-2",
    verdictCell: "@max-[58rem]:block @max-[58rem]:p-0",
  },
};

/** More name servers than this have columns only where the table is wide. The width of the window does not say that. */
const fewServers = 4;

/** Every name server for every vantage point. */
export function ServerTable({ check }: { check: DomainCheck }) {
  const { summary, results } = check;
  const servers = serversOf(results);
  const layout = layouts[servers.length > fewServers ? "many" : "few"];
  const label = (text: string) => (
    <span aria-hidden="true" className={`block text-small text-ink-2 wrap-anywhere ${layout.label}`}>
      {text}
    </span>
  );
  return (
    <table role="table" aria-label="What each name server answered" className={`w-full border-collapse text-left ${layout.block}`}>
      <thead role="rowgroup" className={layout.head}>
        <tr role="row">
          {["Vantage point", ...servers, "Result"].map((name) => (
            <th key={name} role="columnheader" scope="col" className="py-2 pr-2.5 align-bottom text-small font-medium text-ink-2 wrap-anywhere">
              {name}
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup" className={layout.block}>
        {results.map((result) => (
          <tr key={result.vantage.id} role="row" className={`border-t border-line ${layout.row}`}>
            <th role="rowheader" scope="row" className={`${layout.cell} font-medium wrap-anywhere`}>
              <VantageLink {...result.vantage} />
              <span className="block text-small font-normal text-ink-2">{classes[result.vantage.class]}</span>
            </th>
            {result.state === "observed" ? (
              <>
                {servers.map((server) => (
                  <td key={server} role="cell" className={layout.cell}>
                    {label(server)}
                    <Answers answers={result.nameServers.filter(({ name }) => name === server)} />
                  </td>
                ))}
                <td role="cell" className={layout.cell}>
                  {label("Result")}
                  <OutcomeMark outcome={result.outcome} proof />
                  <span className="block text-small text-ink-2">{proofReason(result)}</span>
                </td>
              </>
            ) : (
              <td role="cell" colSpan={servers.length + 1} className={`${layout.cell} text-ink-2`}>
                {missingText[result.state]}, which is not counted
              </td>
            )}
          </tr>
        ))}
        <tr role="row" className={`border-t border-line font-bold ${layout.verdict} ${tones[summary.verdict]}`}>
          <th role="rowheader" scope="row" className={`px-2.5 py-2.5 ${layout.verdictCell}`}>
            Verdict
          </th>
          <td role="cell" colSpan={servers.length + 1} className={`py-2.5 pr-2.5 ${layout.verdictCell}`}>
            {verdictText(check)}
          </td>
        </tr>
      </tbody>
    </table>
  );
}
