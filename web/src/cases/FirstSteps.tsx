import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router";

import { listVantages, type VantageList } from "../api/assets";
import { openForm } from "../app/requestedForm";
import { useFirstDomains } from "../domains/data";
import { ProofMark } from "../domains/ProofMark";
import { useOrganizationKey, usePermission } from "../session/session";
import { ButtonLink } from "../ui/Button";
import { NewIcon } from "../ui/icons";
import { EmptyState } from "../ui/States";
import { quorumEffect } from "../vantages/words";

/** What a new organisation does before it has a case: prove a domain, have enough vantage points, then bring in a finding. */
export function FirstSteps({ canAdd }: { canAdd: boolean }) {
  const canReadDomains = usePermission("domain.read");
  const canManage = usePermission("domain.manage");
  const guided = canAdd && canManage && canReadDomains;
  const domains = useFirstDomains(guided);
  const items = domains.data?.items;
  const canReadVantages = usePermission("vantage.read");
  const vantages = useQuery({
    queryKey: useOrganizationKey("vantages-first"),
    queryFn: ({ signal }) => listVantages(undefined, signal),
    enabled: guided && canReadVantages,
  });
  const quorum = vantages.data?.quorum;
  // Without the domains nothing is known about the first step, and a finding is refused or accepted by the server.
  if (!guided || domains.isError) {
    return (
      <EmptyState Icon={NewIcon} title="No cases yet" actions={canAdd && <AddFindings main />}>
        {about}
        {!canAdd && " Analysts, approvers and admins can add findings."}
      </EmptyState>
    );
  }
  const proven = items?.find(({ proof }) => proof.checksAllowed);
  const waiting = items?.[0];
  return (
    <EmptyState Icon={NewIcon} title="No cases yet">
      {about}
      {items !== undefined && (
        <ol aria-label="First steps" className="mt-4 overflow-hidden rounded-lg border border-border text-left text-text">
          <Step n={1} title="Prove a domain">
            {proven !== undefined ? (
              <p className="flex flex-wrap items-center gap-x-3">
                <Link to={`/domains/${proven.id}`} className="q-link q-link--alone">
                  {proven.name}
                </Link>
                <ProofMark state={proven.proof.state} />
              </p>
            ) : waiting !== undefined ? (
              <>
                <p className="mb-2.5 text-text-subtle">The DNS record of {waiting.name} has not been seen yet.</p>
                <ButtonLink variant="primary" to={`/domains/${waiting.id}`}>
                  Prove {waiting.name}
                </ButtonLink>
              </>
            ) : (
              <>
                <p className="mb-2.5 text-text-subtle">Show with one DNS record that you control it. Quittance checks nothing without that.</p>
                <ButtonLink variant="primary" to="/domains" state={openForm}>
                  Add a domain
                </ButtonLink>
              </>
            )}
          </Step>
          {quorum !== undefined && <VantageStep quorum={quorum} main={proven !== undefined} />}
          <Step n={quorum === undefined ? 2 : 3} title="Add or import a finding">
            {waiting === undefined ? (
              <p className="text-text-subtle">Findings are accepted only for host names under your domains, so the domain comes first.</p>
            ) : (
              <div className="flex flex-wrap gap-2">
                <AddFindings main={proven !== undefined && (quorum === undefined || quorum.available >= quorum.m)} />
              </div>
            )}
          </Step>
        </ol>
      )}
    </EmptyState>
  );
}

const about =
  "Each exposure that a scanner or a person reports becomes a case here. Quittance then checks from outside whether it is real, and later whether it is gone.";

/** Without enough of them not even the proof of a domain can be seen. */
function VantageStep({ quorum, main }: { quorum: VantageList["quorum"]; main: boolean }) {
  const canManage = usePermission("vantage.manage");
  const { enough, what, effect } = quorumEffect(quorum);
  return (
    <Step n={2} title="Have enough vantage points">
      <p className="text-text-subtle">
        {what} {!enough && effect} {!enough && !canManage && "Operators of this installation can add one."}
      </p>
      {!enough && canManage && (
        <div className="mt-2.5">
          <ButtonLink variant={main ? "primary" : "secondary"} to="/vantage-points" state={openForm}>
            Add a vantage point
          </ButtonLink>
        </div>
      )}
    </Step>
  );
}

function Step({ n, title, children }: { n: number; title: string; children: ReactNode }) {
  return (
    <li className="flex items-start gap-3 border-border p-4 not-first:border-t">
      <span aria-hidden="true" className="q-badge">
        {n}
      </span>
      <div className="q-grow">
        <h2 className="q-h4 mb-1">{title}</h2>
        {children}
      </div>
    </li>
  );
}

function AddFindings({ main }: { main: boolean }) {
  return (
    <>
      <ButtonLink variant={main ? "primary" : "secondary"} to="/cases/import">
        Import findings
      </ButtonLink>
      <ButtonLink to="/cases/new">Add a finding</ButtonLink>
    </>
  );
}
