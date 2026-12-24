import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { getMeta, getReadiness, type Meta, type Readiness } from "../api/client";
import { describeError } from "../api/errors";
import { Button } from "../ui/Button";
import { Digest } from "../ui/Copy";
import { Fact, Facts, Section } from "../ui/Facts";
import { AlertIcon } from "../ui/icons";
import { Notice } from "../ui/Notice";
import { Loading } from "../ui/States";
import { Time } from "../ui/Time";

/** Whether the installation can work and which version it runs, for the operators who look after it. */
export function ServerStatus() {
  const readiness = useQuery({ queryKey: ["readiness"], queryFn: getReadiness });
  const meta = useQuery({ queryKey: ["meta"], queryFn: getMeta });
  return (
    <div className="grid gap-6">
      <Section
        title="Server"
        actions={
          <Button
            variant="quiet"
            className="-my-1 md:-mr-2"
            pending={readiness.isFetching || meta.isFetching}
            pendingLabel="Checking…"
            onClick={() => {
              void readiness.refetch();
              void meta.refetch();
            }}
          >
            Check again
          </Button>
        }
      >
        <div className="border-t border-line pt-3">
          <Answer query={readiness} loading="Checking whether the server is ready…">
            {(data) => <ReadinessDetails readiness={data} />}
          </Answer>
        </div>
      </Section>
      <Section title="Version">
        <div className="border-t border-line pt-3">
          <Answer query={meta} loading="Loading the server version…">
            {(data) => <MetaDetails meta={data} />}
          </Answer>
        </div>
      </Section>
    </div>
  );
}

interface AnswerProps<T> {
  loading: string;
  query: UseQueryResult<T>;
  children: (data: T) => ReactNode;
}

function Answer<T>({ loading, query, children }: AnswerProps<T>) {
  if (query.isPending) return <Loading label={loading} rows={2} />;
  // After a failed refresh the previous answer is not shown: it may no longer be true.
  if (query.isError) return <Notice tone="error">{describeError(query.error)}</Notice>;
  return children(query.data);
}

/** What the server checks, and how it says that a check passed or failed. */
const checks: readonly { name: keyof Readiness["checks"]; label: string; ok: string; failed: string }[] = [
  { name: "database", label: "Database", ok: "Reachable", failed: "Not reachable" },
  { name: "migrations", label: "Schema", ok: "Up to date", failed: "Not up to date" },
  { name: "role", label: "Database role", ok: "Restricted", failed: "Has too many rights" },
];

function ReadinessDetails({ readiness }: { readiness: Readiness }) {
  const ready = readiness.status === "ready";
  return (
    <>
      <div role="status" className="mb-2">
        <p className="flex items-center gap-1.5 font-bold">
          {!ready && <AlertIcon />}
          {ready ? "Ready" : "Not ready"}
        </p>
        {!ready && <p className="text-ink-2">Requests can fail until this is mended. The server log has the reason.</p>}
      </div>
      <Facts>
        {checks.map(({ name, label, ok, failed }) => {
          const result = readiness.checks[name];
          return (
            <Fact key={name} label={label}>
              {result === "failed" ? <b>{failed}</b> : result === "ok" ? ok : "Not checked"}
            </Fact>
          );
        })}
      </Facts>
    </>
  );
}

function MetaDetails({ meta }: { meta: Meta }) {
  return (
    <Facts>
      <Fact label="Quittance">
        <span className="data">{meta.version}</span>
      </Fact>
      {meta.commit !== undefined && (
        <Fact label="Source revision">
          <Digest label="source revision" value={meta.commit} />
        </Fact>
      )}
      {meta.commitTime !== undefined && (
        <Fact label="Source from">
          <Time value={meta.commitTime} /> UTC
        </Fact>
      )}
      {meta.modified === true && <Fact label="Source state">Built with uncommitted changes</Fact>}
      <Fact label="Go">
        <span className="data">{meta.goVersion}</span>
      </Fact>
    </Facts>
  );
}
