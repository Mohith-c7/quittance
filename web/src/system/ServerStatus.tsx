import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { getMeta, getReadiness, type Meta, type Readiness } from "../api/client";
import { describeError } from "../api/errors";
import { Button } from "../ui/Button";
import { Fact, Facts, Panel } from "../ui/Facts";

export function ServerStatus() {
  const readiness = useQuery({ queryKey: ["readiness"], queryFn: getReadiness });
  const meta = useQuery({ queryKey: ["meta"], queryFn: getMeta });
  const checking = readiness.isFetching || meta.isFetching;

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-base font-semibold tracking-tight">Server status</h2>
        <Button
          pending={checking}
          onClick={() => {
            void readiness.refetch();
            void meta.refetch();
          }}
        >
          {checking ? "Checking…" : "Check again"}
        </Button>
      </div>
      <div className="grid items-start gap-4 lg:grid-cols-2">
        <StatusPanel title="Readiness" query={readiness} loading="Checking whether the server is ready…">
          {(data) => <ReadinessDetails readiness={data} />}
        </StatusPanel>
        <StatusPanel title="Version" query={meta} loading="Loading the server version…">
          {(data) => <MetaDetails meta={data} />}
        </StatusPanel>
      </div>
    </>
  );
}

interface StatusPanelProps<T> {
  title: string;
  loading: string;
  query: UseQueryResult<T>;
  children: (data: T) => ReactNode;
}

function StatusPanel<T>({ title, loading, query, children }: StatusPanelProps<T>) {
  let content: ReactNode;
  if (query.isPending) {
    content = (
      <p role="status" className="text-sm text-slate-600">
        {loading}
      </p>
    );
  } else if (query.isError) {
    // After a failed refresh the previous answer is not shown: it may no longer be true.
    content = (
      <p role="alert" className="text-sm text-red-800">
        {describeError(query.error)}
      </p>
    );
  } else {
    content = children(query.data);
  }
  return <Panel title={title}>{content}</Panel>;
}

const checkLabels: Record<keyof Readiness["checks"], string> = {
  database: "Database reachable",
  migrations: "Database schema up to date",
  role: "Database role restricted",
};

const resultLabels: Record<Readiness["checks"]["database"], string> = {
  ok: "OK",
  failed: "Failed",
  not_checked: "Not checked",
};

function ReadinessDetails({ readiness }: { readiness: Readiness }) {
  const ready = readiness.status === "ready";
  return (
    <>
      <p role="status" className={`mb-3 font-semibold ${ready ? "text-emerald-800" : "text-red-800"}`}>
        {ready ? "Ready" : "Not ready"}
      </p>
      {!ready && <p className="mb-3 text-sm text-slate-600">The server log contains the reason.</p>}
      <Facts>
        {(["database", "migrations", "role"] as const).map((name) => (
          <Fact key={name} label={checkLabels[name]}>
            {resultLabels[readiness.checks[name]]}
          </Fact>
        ))}
      </Facts>
    </>
  );
}

function MetaDetails({ meta }: { meta: Meta }) {
  return (
    <>
      <p className="mb-3 font-mono font-semibold break-all">{meta.version}</p>
      <Facts>
        {meta.commit !== undefined && <Fact label="Source revision">{meta.commit}</Fact>}
        {meta.modified === true && <Fact label="Source state">Built with uncommitted changes</Fact>}
        <Fact label="Go version">{meta.goVersion}</Fact>
      </Facts>
    </>
  );
}
