import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";

import { checkDomain, removeDomain, type Domain, type DomainCheck, type DomainDetail } from "../api/assets";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { usePageCommand } from "../app/pageCommands";
import { RunEvidence, useRun } from "../cases/RunEvidence";
import { evidenceAnchor, runParam } from "../cases/RunLink";
import { actorName, atText } from "../cases/words";
import { EntryLink } from "../ledger/EntryLink";
import { useEntryShown } from "../ledger/head";
import { usePermission } from "../session/session";
import { Breadcrumb } from "../ui/Breadcrumb";
import { Button, ButtonLink } from "../ui/Button";
import { Card, CardTitle } from "../ui/Card";
import { ChainBand, type ChainLink } from "../ui/Chain";
import { formatCount, formatDay, useNow } from "../ui/clock";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { CopyButton } from "../ui/Copy";
import { Fact, Facts } from "../ui/Facts";
import { CouldNotTellIcon, DownIcon, KeyIcon, NotPublishedIcon, PlannedIcon, PublishedIcon, RecordIcon } from "../ui/icons";
import { useMessages } from "../ui/Messages";
import { Note, Notice } from "../ui/Notice";
import { RelaxedNetworkRules, SingleVantagePoint } from "../ui/Outcome";
import { PageHeader } from "../ui/PageHeader";
import { ErrorState, Loading } from "../ui/States";
import { Time } from "../ui/Time";
import { useDomainDetail, useDomainKey, useDomainsKey, useStoreDomain } from "./data";
import { HostnamesSection } from "./HostnamesSection";
import { ProofMark } from "./ProofMark";
import { ServerTable } from "./ServerTable";
import { Validity } from "./Validity";
import { adviceFor, casesText, checkTitles, instructions, nobodyLooked, serversOf, stoppedCases, verdictText } from "./words";

/** One domain: the record that proves it, what the last check saw, and the host names that share the proof. */
export function DomainPage() {
  const { domainId } = useParams();
  const query = useDomainDetail(domainId);
  const detail = query.data;
  const now = useNow();
  const title = detail === undefined ? "Domain" : titleOf(detail.domain, now);
  if (detail === undefined) {
    return (
      <div className="q-page">
        <div className="q-stack">
          <Breadcrumb to="/domains" label="Domains" />
          <PageHeader title={title} />
        </div>
        <section className="q-card" aria-label="Domain">
          {query.isError ? (
            <ErrorState title="The domain could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
          ) : (
            <div className="q-card__body">
              <Loading label="Loading the domain…" rows={8} />
            </div>
          )}
        </section>
      </div>
    );
  }
  return <DomainView key={detail.domain.id} detail={detail} title={title} stale={query.isError} now={now} />;
}

/** The answer to the question whether the organisation controls the domain. */
function titleOf({ name, proof }: Domain, now: Date): string {
  switch (proof.state) {
    case "not_proven":
      return `Prove that you control ${name}`;
    case "proven":
      return `${name} is proven${proof.validUntil === undefined ? "" : ` until ${formatDay(new Date(proof.validUntil), now)}`}`;
    case "failing":
      return proof.checksAllowed ? `The proof of ${name} is failing` : `The proof of ${name} has failed`;
    case "expired":
      return `The proof of ${name} has expired`;
  }
}

interface DomainViewProps {
  detail: DomainDetail;
  title: string;
  stale: boolean;
  now: Date;
}

function DomainView({ detail, title, stale, now }: DomainViewProps) {
  const { domain, record, lastCheck } = detail;
  const { name, proof } = domain;
  const proven = proof.state === "proven";
  const canRemove = usePermission("domain.remove");
  const [search] = useSearchParams();
  const run = search.get(runParam);
  useEntryShown(Math.max(detail.issuedEntry, proof.entry ?? 0, lastCheck?.entry ?? 0));
  const relaxed = useRelaxed(lastCheck);
  const check = useCheck(domain.id);
  return (
    <div className="q-page">
      <div className="q-stack">
        <Breadcrumb to="/domains" label="Domains" here={name} />
        <PageHeader
          title={title}
          description={
            <>
              <Meaning domain={domain} />
              <Waiting domain={domain} />
            </>
          }
          {...(canRemove && { actions: <RemoveButton domain={domain} /> })}
        />
      </div>
      {/* The page follows the checks by itself, so a change of the proof has to be heard too. */}
      <p role="status" className="sr-only">
        {title}
      </p>
      {stale && <Note>The domain could not be read again just now. What you see may be out of date.</Note>}
      <ProofChain detail={detail} relaxed={relaxed} />
      <div className="q-cols">
        <div className="q-cols__main">
          {proven && domain.hostnames === 0 && <NextStep />}
          {!proven && <RecordToCreate detail={detail} check={check} />}
          <LastCheck detail={detail} relaxed={relaxed} now={now} check={check} />
          {run !== null && <CheckEvidence runId={run} domain={domain} last={lastCheck?.summary.runId} />}
          {proven && <RecordToKeep detail={detail} />}
          <HostnamesSection domain={domain} />
        </div>
        <aside className="q-cols__side">
          <Details detail={detail} now={now} />
          {!proven && <Help recordName={record.name} checked={lastCheck !== undefined} />}
          <SideList title="What the proof covers">
            <li>Every host name under {name}, such as api.{name}.</li>
            <li>Your organisation only. The value is made for it and for this domain.</li>
            <li>A limited time, which daily checks renew. If the record disappears, checks stop and the affected cases say why.</li>
          </SideList>
          <SideList title="What it does not cover">
            <li>It shows control of the DNS, not who owns the servers behind it.</li>
            <li>It gives no access to your systems. The record holds no secret.</li>
          </SideList>
        </aside>
      </div>
    </div>
  );
}

/** Whether the last check was made with relaxed network rules. Only its run tells, which not everybody may read. */
function useRelaxed(check: DomainCheck | undefined): boolean {
  const canRead = usePermission("run.read");
  const run = useRun(canRead ? check?.summary.runId : undefined, false).data?.run;
  return run?.state === "concluded" && run.netguard === "relaxed";
}

/** What the state of the proof means for the checks. */
function Meaning({ domain: { proof } }: { domain: Domain }) {
  switch (proof.state) {
    case "not_proven":
      return "Quittance checks nothing under this domain until the proof holds.";
    case "proven":
      return "Host names under it may be checked. The record is checked again every day, which renews the proof.";
    case "failing": {
      const { count, limit } = proof.misses ?? { count: 1, limit: 1 };
      const missing = `The DNS record was missing in ${count === 1 ? "the last check" : `the last ${formatCount(count)} checks`}.`;
      return proof.checksAllowed
        ? `${missing} Checks under this domain go on for now, and stop when it is missing ${formatCount(limit)} times in a row.`
        : `${missing} Nothing under this domain is checked until the record is back.`;
    }
    case "expired":
      return "No check has seen the DNS record for so long that the proof ended. Nothing under this domain is checked until the record is seen again.";
  }
}

function Waiting({ domain: { id, blockedCases: count } }: { domain: Domain }) {
  const canRead = usePermission("case.read");
  if (count === 0) return null;
  const text = casesText(count);
  return (
    <>
      {" "}
      {canRead ? (
        <Link to={stoppedCases(id)} className="q-link">
          {text}
        </Link>
      ) : (
        text
      )}{" "}
      {count === 1 ? "is" : "are"} waiting for it.
    </>
  );
}

// ---------- the four steps ----------

function ProofChain({ detail, relaxed }: { detail: DomainDetail; relaxed: boolean }) {
  const { domain, issuedEntry, addedBy, lastCheck, runningCheck } = detail;
  const { proof } = domain;
  return (
    <ChainBand
      label="Steps to prove control"
      links={[
        {
          title: "Domain added",
          state: "recorded",
          Icon: RecordIcon,
          entry: <EntryLink entry={issuedEntry} />,
          fact: `By ${actorName(addedBy)}`,
          detail: <Time value={domain.addedAt} />,
        },
        { title: "Record published", ...published(lastCheck) },
        { title: "Quorum agrees", ...agreed(lastCheck, runningCheck !== undefined, relaxed) },
        {
          title: "Control proven",
          Icon: KeyIcon,
          ...(proof.entry !== undefined && { entry: <EntryLink entry={proof.entry} /> }),
          ...held(domain),
        },
      ]}
    />
  );
}

type Step = Omit<ChainLink, "title">;

/** Whether the record was seen anywhere, as the name servers told it. */
function published(check: DomainCheck | undefined): Step {
  if (check === undefined) return { state: "todo", Icon: PublishedIcon, fact: "Not checked yet", detail: "Create the record below" };
  const servers = serversOf(check.results);
  const answers = check.results.flatMap((result) => (result.state === "observed" ? result.nameServers : []));
  const gave = (server: string, ...kinds: string[]) => answers.some(({ name, result }) => name === server && kinds.includes(result));
  const seen = servers.filter((server) => gave(server, "match"));
  // A server that answered somebody without the record does not have it everywhere yet.
  const having = seen.filter((server) => !gave(server, "no_match", "alias")).length;
  const checked = (
    <>
      Checked <Time value={check.summary.checkedAt} />
    </>
  );
  if (nobodyLooked(check.results)) return { state: "unsure", Icon: CouldNotTellIcon, fact: "No vantage point gave a result", detail: checked };
  if (seen.length === 0) {
    const asked = check.results.some((result) => result.state === "observed" && result.outcome === "not_exposed");
    return asked
      ? { state: "blocked", Icon: NotPublishedIcon, fact: "Not seen on any name server", detail: checked }
      : { state: "unsure", Icon: CouldNotTellIcon, fact: "No name server answered", detail: checked };
  }
  const all = having === servers.length;
  return {
    state: "recorded",
    Icon: PublishedIcon,
    fact: all
      ? `Seen on ${servers.length === 1 ? "the only name server" : servers.length === 2 ? "both name servers" : `all ${String(servers.length)} name servers`}`
      : having === 0
        ? "Seen, but on no name server by everyone"
        : `Seen on ${String(having)} of ${String(servers.length)} name servers`,
    detail: checked,
  };
}

function agreed(check: DomainCheck | undefined, running: boolean, relaxed: boolean): Step {
  if (check === undefined) {
    return running
      ? { state: "in_progress", holds: false, Icon: PlannedIcon, fact: "Check under way" }
      : { state: "todo", Icon: PlannedIcon, fact: "Not checked yet" };
  }
  const { summary, results, entry } = check;
  const { m, n } = summary.policy;
  const counted = summary.verdict === "inconclusive" ? "exposed" : summary.verdict;
  const agreeing = results.filter((result) => result.state === "observed" && result.outcome === counted).length;
  const points = `${String(agreeing)} of ${String(results.length)} vantage ${results.length === 1 ? "point" : "points"}`;
  const fact = n === 1 ? points : `${points}, ${String(m)} must agree`;
  const link = entry !== undefined && { entry: <EntryLink entry={entry} /> };
  const marks = (n === 1 || relaxed) && (
    <span className="flex flex-wrap gap-x-2">
      {n === 1 && <SingleVantagePoint />}
      {relaxed && <RelaxedNetworkRules />}
    </span>
  );
  switch (summary.verdict) {
    case "exposed":
      return { state: "recorded", Icon: PublishedIcon, ...link, fact, detail: marks };
    case "not_exposed":
      return { state: "blocked", Icon: NotPublishedIcon, ...link, fact: `Not found by ${fact}`, detail: marks };
    case "inconclusive":
      return { state: "unsure", Icon: CouldNotTellIcon, ...link, fact, detail: "Not settled yet" };
  }
}

function held({ proof: { state, checksAllowed, validUntil, misses } }: Domain): Omit<Step, "Icon"> {
  const until = validUntil !== undefined && <Time value={validUntil} dayOnly />;
  switch (state) {
    case "not_proven":
      return { state: "todo", fact: "Not yet", detail: "Lasts for a limited time, re-checked daily" };
    case "proven":
      return { state: "recorded", fact: <>Valid until {until}</>, detail: "Re-checked daily" };
    case "failing":
      return checksAllowed
        ? { state: "recorded", holds: false, fact: <>Valid until {until}</>, detail: `Missing ${formatCount(misses?.count ?? 1)} of ${formatCount(misses?.limit ?? 1)} times` }
        : { state: "blocked", fact: "Ended, the record is missing" };
    case "expired":
      return { state: "blocked", fact: <>Expired {until}</> };
  }
}

// ---------- the record ----------

function RecordToCreate({ detail, check }: { detail: DomainDetail; check: Check }) {
  const { domain } = detail;
  const canManage = usePermission("domain.manage");
  const again = domain.proof.state !== "not_proven";
  return (
    <Card
      title={again ? "Put this DNS record back" : "Create this DNS record"}
      note={`Add it where the DNS for ${domain.name} is managed. Keep it there after the proof succeeds: it is checked again every day.`}
      flush
      foot={
        <>
          {canManage && <CheckButton detail={detail} check={check} variant="primary" />}
          <CopyInstructions detail={detail} />
        </>
      }
    >
      <DnsRecord detail={detail} />
      <CheckProblem check={check} />
    </Card>
  );
}

function RecordToKeep({ detail }: { detail: DomainDetail }) {
  return (
    <details className="q-card group">
      {/* The card cuts off what leaves it, so the outline of the focus lies inside. */}
      <summary className="q-card__head cursor-pointer border-b-0 group-open:border-b focus-visible:-outline-offset-2">
        <CardTitle title="Keep this record in place" note="The proof lasts only as long as the daily checks see it." />
        <DownIcon className="size-4 text-text-subtle group-open:rotate-180" />
      </summary>
      <DnsRecord detail={detail} />
      <div className="q-card__foot">
        <CopyInstructions detail={detail} />
      </div>
    </details>
  );
}

function CopyInstructions({ detail: { domain, record } }: { detail: DomainDetail }) {
  return (
    <>
      <CopyButton what="for a DNS team" label="Copy instructions" value={instructions(domain.name, record)} />
      <span className="min-w-0 flex-1 basis-48">Someone else manages the DNS? Send them the record and one sentence on why it is needed.</span>
    </>
  );
}

function DnsRecord({ detail: { record } }: { detail: DomainDetail }) {
  return (
    <dl>
      <Part label="Type" copy={<CopyButton what="record type" value={record.type} />}>
        <code className="q-mono">{record.type}</code>
      </Part>
      <Part label="Name" copy={<CopyButton what="record name" value={record.name} />}>
        <code className="q-mono wrap-anywhere">{record.name}</code>
        <p className="q-text-s q-subtle">
          Many providers add the name of the zone by themselves. Then enter only the part before it, such as{" "}
          <span className="q-mono">_quittance-challenge</span>.
        </p>
      </Part>
      <Part label="Value" copy={<CopyButton what="record value" value={record.value} />}>
        <code className="q-mono wrap-anywhere">{record.value}</code>
      </Part>
      <Part label="TTL">
        Any value
        <p className="q-text-s q-subtle">Your own name servers are asked directly, so cached answers do not delay the check.</p>
      </Part>
    </dl>
  );
}

function Part({ label, copy, children }: { label: string; copy?: ReactNode; children: ReactNode }) {
  return (
    <div className="q-list__item flex-wrap">
      <dt className="q-text-s q-subtle w-16 shrink-0">{label}</dt>
      <dd className="flex min-w-0 flex-1 basis-60 flex-wrap items-center gap-x-3 gap-y-2">
        <div className="min-w-0 flex-1 basis-48">{children}</div>
        {copy}
      </dd>
    </div>
  );
}

// ---------- the last check ----------

const noteTones = { exposed: "neutral", not_exposed: "neutral", inconclusive: "unsure" } as const;

type Check = ReturnType<typeof useCheck>;

/** Starts a check. The button is where the page wants it pressed, and the result has a place of its own. */
function useCheck(domainId: string) {
  const store = useStoreDomain();
  const client = useQueryClient();
  const domainKey = useDomainKey(domainId);
  return useMutation({
    mutationFn: () => checkDomain(domainId),
    onSuccess: store,
    onError: (error) => {
      // Somebody else, or the daily check, was faster, or it is not known whether this one runs. The page then shows it.
      if (hasCode(error, "check_running") || isOutcomeUnknown(error)) void client.invalidateQueries({ queryKey: domainKey });
    },
  });
}

function CheckButton({ detail: { lastCheck, runningCheck }, check, variant }: { detail: DomainDetail; check: Check; variant: "primary" | "secondary" }) {
  return (
    <Button
      variant={variant}
      pending={check.isPending || runningCheck !== undefined}
      pendingLabel={runningCheck === undefined ? "Starting…" : "Checking…"}
      onClick={() => {
        check.mutate();
      }}
    >
      {lastCheck === undefined ? "Check now" : "Check again"}
    </Button>
  );
}

/** Beside the button that was pressed. */
function CheckProblem({ check: { error } }: { check: Check }) {
  if (error === null || hasCode(error, "check_running")) return null;
  return (
    <div className="p-4">
      <Notice tone="error">
        <b>{isOutcomeUnknown(error) ? "It is not known whether a check was started." : "No check was started."}</b> {describeError(error)}
      </Notice>
    </div>
  );
}

function LastCheck({ detail, relaxed, now, check }: { detail: DomainDetail; relaxed: boolean; now: Date; check: Check }) {
  const { domain, record, lastCheck, runningCheck, nextCheckAt } = detail;
  const canManage = usePermission("domain.manage");
  const canReadRuns = usePermission("run.read");
  const [search] = useSearchParams();
  // Until the proof holds, the button is below the record, because that comes first.
  const proven = domain.proof.state === "proven";
  const advice = lastCheck && adviceFor(lastCheck, record.name);
  const next = nextCheckAt !== undefined && new Date(nextCheckAt) > now ? `The next automatic check is ${atText(nextCheckAt, now)}.` : "";
  const runId = lastCheck?.summary.runId;
  return (
    <Card
      title={lastCheck === undefined ? "Not checked yet" : checkTitles[lastCheck.summary.verdict]}
      note={
        lastCheck !== undefined && (
          <span className="flex flex-wrap items-baseline gap-x-2">
            <Time value={lastCheck.summary.checkedAt} />
            {lastCheck.entry !== undefined && (
              <span>
                Entry <EntryLink entry={lastCheck.entry} inSentence />
              </span>
            )}
            {lastCheck.summary.policy.n === 1 && <SingleVantagePoint />}
            {relaxed && <RelaxedNetworkRules />}
          </span>
        )
      }
      actions={canManage && proven && <CheckButton detail={detail} check={check} variant="secondary" />}
      flush
      {...(lastCheck !== undefined && {
        foot: (
          <>
            <span>
              <b className="q-strong">Verdict:</b> <span>{verdictText(lastCheck)}</span>
            </span>
            {next !== "" && runningCheck === undefined && <span>{next}</span>}
            {canReadRuns && runId !== undefined && search.get(runParam) !== runId && (
              <Link
                to={{ search: `?${runParam}=${runId}`, hash: evidenceAnchor }}
                className="q-link q-link--alone md:ml-auto max-md:inline-flex max-md:min-h-11 max-md:items-center"
              >
                Show the signed evidence of this check
              </Link>
            )}
          </>
        ),
      })}
    >
      {proven && <CheckProblem check={check} />}
      <div className="q-card__body">
        <div role="status" className="empty:hidden">
          {runningCheck !== undefined && (
            <Note>
              <b>
                A check is under way since <Time value={runningCheck.startedAt} />.
              </b>{" "}
              {lastCheck === undefined ? "Its result appears here by itself." : "Its result replaces the one below by itself."}
            </Note>
          )}
        </div>
        {lastCheck === undefined && runningCheck === undefined && <p className="q-subtle max-w-prose">Create the record first. {next}</p>}
        {lastCheck !== undefined && advice !== undefined && (
          <Note tone={noteTones[lastCheck.summary.verdict]}>
            <b>{advice.what}</b> {advice.todo}
            {advice.aboutVantages && (
              <>
                {" "}
                <Link to="/vantage-points" className="q-link">
                  See the vantage points
                </Link>
              </>
            )}
          </Note>
        )}
      </div>
      {lastCheck !== undefined && <ServerTable check={lastCheck} />}
    </Card>
  );
}

/** The run that the address names, for example from an entry of the ledger. A newer check does not take its place, so it says so. */
function CheckEvidence({ runId, domain, last }: { runId: string; domain: Domain; last: string | undefined }) {
  const query = useRun(runId, false);
  const title = query.data?.run.state === "concluded" && last !== undefined && last !== runId ? "Signed evidence of an earlier check" : "Signed evidence";
  const other = query.data !== undefined && query.data.domainId !== domain.id;
  useEffect(() => {
    const frame = document.getElementById(evidenceAnchor);
    frame?.scrollIntoView({ block: "nearest" });
    frame?.focus({ preventScroll: true });
  }, [runId]);
  return (
    <section aria-label={title} className="q-stack">
      <div className="flex flex-wrap items-baseline gap-x-3">
        <h2 className="q-h3">{title}</h2>
        <Link to={{ search: "" }} replace className="q-link q-link--alone q-text-s ml-auto max-md:inline-flex max-md:min-h-11 max-md:items-center">
          Hide it
        </Link>
      </div>
      {other ? (
        <Notice tone="error">The run in this address does not belong to {domain.name}.</Notice>
      ) : (
        <RunEvidence known={undefined} needed={undefined} query={query} checkOfCase={undefined} isHere={() => false} />
      )}
    </section>
  );
}

function Help({ recordName, checked }: { recordName: string; checked: boolean }) {
  return (
    <SideList title={checked ? "If it still fails" : "If the check fails"}>
      <li>
        Look for the domain written twice, such as{" "}
        <span className="q-mono wrap-anywhere">
          {recordName}.{recordName.replace("_quittance-challenge.", "")}
        </span>
        .
      </li>
      <li>Compare the value letter by letter. Capitals matter.</li>
      <li>Make sure the change was published at your DNS provider, not only saved.</li>
      <li>Make sure that every name server of the domain has the same records.</li>
    </SideList>
  );
}

/** A proof is of use only for findings, so they come next. */
function NextStep() {
  const canAdd = usePermission("finding.create");
  if (!canAdd) return null;
  return (
    <Card
      title="Next: bring in what was found"
      note="A finding about a host name under this domain opens a case, and Quittance checks from outside whether it is real."
    >
      <div className="flex flex-wrap gap-2">
        <ButtonLink variant="primary" to="/cases/new">
          Add a finding
        </ButtonLink>
        <ButtonLink to="/cases/import">Import findings</ButtonLink>
      </div>
    </Card>
  );
}

function Details({ detail: { domain, addedBy, nextCheckAt }, now }: { detail: DomainDetail; now: Date }) {
  const { id, name, proof, blockedCases, hostnames, addedAt } = domain;
  const canReadCases = usePermission("case.read");
  return (
    <Card title="Details">
      <Facts>
        <Fact label="Proof">
          <ProofMark state={proof.state} />
        </Fact>
        <Fact label="Valid until">
          <Validity {...domain} />
        </Fact>
        <Fact label="Cases stopped">
          {blockedCases === 0 ? (
            <span className="q-subtlest">None</span>
          ) : canReadCases ? (
            <Link to={stoppedCases(id)} className="q-link q-link--alone">
              {casesText(blockedCases)} <span className="sr-only">of {name}</span>
            </Link>
          ) : (
            casesText(blockedCases)
          )}
        </Fact>
        <Fact label="Host names">{hostnames === 0 ? <span className="q-subtlest">None</span> : formatCount(hostnames)}</Fact>
        <Fact label="Added by">{actorName(addedBy)}</Fact>
        <Fact label="Added on">
          <Time value={addedAt} />
        </Fact>
        {nextCheckAt !== undefined && new Date(nextCheckAt) > now && (
          <Fact label="Next check">
            <Time value={nextCheckAt} />, automatic
          </Fact>
        )}
      </Facts>
    </Card>
  );
}

function SideList({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card title={title}>
      <ul className="q-stack q-subtle gap-3 wrap-anywhere">{children}</ul>
    </Card>
  );
}

// ---------- removing ----------

function RemoveButton({ domain }: { domain: Domain }) {
  const [asking, setAsking] = useState(false);
  const start = () => {
    setAsking(true);
  };
  usePageCommand(`Remove ${domain.name}`, start);
  return (
    <>
      <Button onClick={start}>
        Remove domain
      </Button>
      {asking && (
        <RemoveDialog
          domain={domain}
          onClose={() => {
            setAsking(false);
          }}
        />
      )}
    </>
  );
}

function RemoveDialog({ domain, onClose }: { domain: Domain; onClose: () => void }) {
  const client = useQueryClient();
  const navigate = useNavigate();
  const messages = useMessages();
  const domainsKey = useDomainsKey();
  const domainKey = useDomainKey(domain.id);
  const remove = useMutation({
    mutationFn: () => removeDomain(domain.id),
    onSuccess: async () => {
      messages.success({ title: `${domain.name} was removed`, detail: "Checks under it have stopped. Cases and evidence stay." });
      onClose();
      await navigate("/domains", { replace: true });
      client.removeQueries({ queryKey: domainKey });
      await client.invalidateQueries({ queryKey: domainsKey });
    },
  });
  const names = domain.hostnames === 0 ? "" : ` with its ${formatCount(domain.hostnames)} ${domain.hostnames === 1 ? "host name" : "host names"}`;
  return (
    <ConfirmDialog
      title={`Remove ${domain.name}?`}
      description={`The proof ends with a ledger entry, and the domain leaves the list${names}. Checks under it stop at once, also those that watch closed cases. Cases and evidence stay. To check them again, somebody has to add the domain again and prove it with a new record.`}
      action="Remove the domain"
      pendingAction="Removing…"
      pending={remove.isPending}
      error={remove.error}
      onConfirm={() => {
        remove.mutate();
      }}
      onClose={onClose}
    />
  );
}
