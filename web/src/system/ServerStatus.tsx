import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { getMeta, getReadiness, type Meta, type Readiness } from "../api/client";
import { describeError } from "../api/errors";

export function ServerStatus() {
  const readiness = useQuery({ queryKey: ["readiness"], queryFn: getReadiness });
  const meta = useQuery({ queryKey: ["meta"], queryFn: getMeta });
  const checking = readiness.isFetching || meta.isFetching;

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Server status</h1>
        <button
          type="button"
          disabled={checking}
          onClick={() => {
            void readiness.refetch();
            void meta.refetch();
          }}
          className="rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900 disabled:cursor-wait disabled:text-slate-500"
        >
          {checking ? "Checking…" : "Check again"}
        </button>
      </div>
      <div className="mt-6 grid gap-4">
        <Panel title="Readiness" query={readiness} loading="Checking whether the server is ready…">
          {(data) => <ReadinessDetails readiness={data} />}
        </Panel>
        <Panel title="Version" query={meta} loading="Loading the server version…">
          {(data) => <MetaDetails meta={data} />}
        </Panel>
      </div>
    </>
  );
}

interface PanelProps<T> {
  title: string;
  loading: string;
  query: UseQueryResult<T>;
  children: (data: T) => ReactNode;
}

function Panel<T>({ title, loading, query, children }: PanelProps<T>) {
  let content: ReactNode;
  if (query.isPending) {
    content = (
      <p role="status" className="text-slate-600">
        {loading}
      </p>
    );
  } else if (query.isError) {
    // After a failed refresh the previous answer is not shown: it may no longer be true.
    content = (
      <p role="alert" className="text-red-800">
        {describeError(query.error)}
      </p>
    );
  } else {
    content = children(query.data);
  }
  return (
    <section aria-label={title} className="rounded-lg border border-slate-200 bg-white p-4 sm:p-6">
      <h2 className="mb-3 text-sm font-medium text-slate-600">{title}</h2>
      {content}
    </section>
  );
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
      <p role="status" className={`text-lg font-semibold ${ready ? "text-emerald-800" : "text-red-800"}`}>
        {ready ? "Ready" : "Not ready"}
      </p>
      {!ready && <p className="mt-1 text-sm text-slate-600">The server log contains the reason.</p>}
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
      <p className="font-mono text-lg font-semibold break-all">{meta.version}</p>
      <Facts>
        {meta.commit !== undefined && <Fact label="Source revision">{meta.commit}</Fact>}
        {meta.modified === true && <Fact label="Source state">Built with uncommitted changes</Fact>}
        <Fact label="Go version">{meta.goVersion}</Fact>
      </Facts>
    </>
  );
}

function Facts({ children }: { children: ReactNode }) {
  return <dl className="mt-4 divide-y divide-slate-200 border-t border-slate-200 text-sm">{children}</dl>;
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap justify-between gap-x-6 gap-y-1 py-2">
      <dt className="text-slate-600">{label}</dt>
      <dd className="break-all">{children}</dd>
    </div>
  );
}
