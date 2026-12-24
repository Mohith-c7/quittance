import { useState } from "react";
import { Link, useLocation, useSearchParams } from "react-router";

import { listDomains, type Domain, type DomainFilter, type ProofState } from "../api/assets";
import { ApiError } from "../api/client";
import { useRequestedForm } from "../app/requestedForm";
import { textOf } from "../cases/view";
import { usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { formatCount } from "../ui/clock";
import { FilterBar } from "../ui/FilterBar";
import { KeyIcon } from "../ui/icons";
import { List, pagesParam, useList } from "../ui/List";
import { OutcomeMark, SingleVantagePoint } from "../ui/Outcome";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState, NoMatch, Refused } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { AddDomainDialog } from "./AddDomainDialog";
import { useDomainsKey } from "./data";
import { ProofMark } from "./ProofMark";
import { casesText, proofStates, stoppedCases } from "./words";

/** The name in the address of the only state of the proof that is shown. */
const proofParam = "proof";

/** When the proof ends, or ended, without a renewal. */
function Validity({ proof: { validUntil, state, checksAllowed } }: Domain) {
  if (validUntil === undefined) return <span className="text-ink-2">Not valid yet</span>;
  return (
    <>
      <Time value={validUntil} dayOnly />
      {state === "failing" && !checksAllowed && <span className="block text-small text-ink-2">Not in effect</span>}
    </>
  );
}

export function DomainsPage() {
  const [search, setSearch] = useSearchParams();
  const location = useLocation() as { state: unknown };
  const canManage = usePermission("domain.manage");
  const [adding, setAdding] = useState(false);
  const startAdding = () => {
    setAdding(true);
  };
  useRequestedForm(() => {
    if (canManage) startAdding();
  });

  const proof = search.get(proofParam) ?? "";
  // Free text never goes into an address (DESIGN.md, 4.2), so it is in the entry of the history.
  const text = textOf(location.state);
  const filter: DomainFilter = { ...(proof !== "" && { proofState: proof }), ...(text !== "" && { q: text }) };
  const filtered = proof !== "" || text !== "";
  const list = useList(useDomainsKey("list", filter), (cursor, signal) => listDomains(filter, cursor, signal), { keepPrevious: true });
  const { error } = list.query;
  const refusal = error instanceof ApiError && error.code === "validation_failed" ? error : undefined;
  const clear = () => {
    setSearch({}, { state: {} });
  };
  const known = proof in proofStates;

  const columns: Column<Domain>[] = [
    {
      header: "Domain",
      record: "title",
      wide: true,
      cell: ({ id, name }) => (
        <Link to={`/domains/${id}`} className="font-medium hover:underline max-md:inline-flex max-md:min-h-11 max-md:items-center">
          {name}
        </Link>
      ),
    },
    { header: "Proof", record: "end", cell: (domain) => <ProofMark state={domain.proof.state} /> },
    { header: "Valid until", record: "labelled", cell: (domain) => <Validity {...domain} /> },
    {
      header: "Last check",
      record: "line",
      cell: ({ lastCheck }) =>
        lastCheck === undefined ? (
          <span className="text-ink-2">Not checked yet</span>
        ) : (
          <span className="inline-flex flex-wrap items-center gap-x-2">
            <OutcomeMark outcome={lastCheck.verdict} proof>
              , <Time value={lastCheck.checkedAt} />
            </OutcomeMark>
            {lastCheck.policy.n === 1 && <SingleVantagePoint />}
          </span>
        ),
    },
    { header: "Host names", record: "labelled", from: "lg", cell: ({ hostnames }) => (hostnames === 0 ? <None /> : formatCount(hostnames)) },
    {
      header: "Cases stopped",
      record: "labelled",
      cell: ({ id, name, blockedCases }) =>
        blockedCases === 0 ? (
          <None />
        ) : (
          <Link to={stoppedCases(id)} className="link max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center">
            {casesText(blockedCases)} <span className="sr-only">of {name}</span>
          </Link>
        ),
    },
  ];

  return (
    <>
      <PageHeader
        title="Domains"
        description="Quittance checks only host names under a domain that you have proven to control. The proof is a DNS record, and it is checked again every day."
        actions={
          canManage && (
            <Button variant="primary" onClick={startAdding}>
              Add a domain
            </Button>
          )
        }
      />
      <div className="mb-2.5 flex flex-wrap items-center gap-2">
        <div className="min-w-0 flex-1 basis-65 md:max-w-115">
          <FilterBar
            label="Filter domains"
            hint="Filter by domain"
            text={text}
            onText={(typed) => {
              const next = new URLSearchParams(search);
              next.delete(pagesParam);
              setSearch(next, { state: { text: typed }, replace: true });
            }}
            facets={[]}
            onFacet={() => undefined}
            onClear={clear}
          />
        </div>
        <select
          aria-label="Proof"
          value={proof}
          onChange={(event) => {
            const { value } = event.currentTarget;
            const next = new URLSearchParams(search);
            next.delete(pagesParam);
            if (value === "") next.delete(proofParam);
            else next.set(proofParam, value);
            setSearch(next, { state: { text } });
          }}
          className="min-h-control rounded-control border border-line-strong bg-surface px-2 font-medium hover:border-ink-2 max-md:w-full"
        >
          <option value="">Every proof</option>
          {!known && proof !== "" && <option value={proof}>{proof}</option>}
          {Object.entries(proofStates).map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
        </select>
      </div>
      <List
        nouns={["domain", "domains"]}
        list={list}
        columns={columns}
        rowKey={({ id }) => id}
        refused={
          refusal && (
            <Refused title="The server does not know this filter" actions={<Button onClick={clear}>Show all domains</Button>}>
              {Object.values(refusal.fields).join(" ") || refusal.message}
            </Refused>
          )
        }
        empty={
          filtered ? (
            <NoMatch title="No domain matches these filters" onClear={clear}>
              Shown are only domains{text !== "" && ` with the text “${text}”`}
              {known && ` whose proof is ${proofStates[proof as ProofState].toLowerCase()}`}.
            </NoMatch>
          ) : (
            <EmptyState
              Icon={KeyIcon}
              title="No domains yet"
              actions={
                canManage && (
                  <Button variant="primary" onClick={startAdding}>
                    Add a domain
                  </Button>
                )
              }
            >
              Add a domain that you control and create one DNS record. Findings are accepted only for host names under your domains.
              {!canManage && " Analysts, approvers and admins can add domains."}
            </EmptyState>
          )
        }
      />
      {adding && (
        <AddDomainDialog
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </>
  );
}

const None = () => <span className="text-ink-2">None</span>;
