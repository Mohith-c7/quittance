import { useQuery } from "@tanstack/react-query";
import { getPolicy } from "../api/client";
import type { Policy } from "../api/ledger";
import { EntryLink } from "../ledger/EntryLink";
import { useOrganizationKey, usePermission } from "../session/session";
import { ButtonLink } from "../ui/Button";
import { Card } from "../ui/Card";
import { PageHeader } from "../ui/PageHeader";
import { SingleVantagePoint } from "../ui/Outcome";
import { SeverityMark } from "../ui/Severity";
import { ErrorState, Loading } from "../ui/States";
import { Time } from "../ui/Time";
import { dueAfter, dueSentence, quotasOf, tilesOf } from "./words";

/** Wide enough for a sentence below the value, and one column on a phone. */
const tileGrid = "grid gap-4 grid-cols-[repeat(auto-fit,minmax(min(18.75rem,100%),1fr))]";

export function usePolicy() {
  return useQuery({ queryKey: useOrganizationKey("policy"), queryFn: ({ signal }) => getPolicy(signal) });
}

/** The policy as sentences. Changing it is a page of its own. */
export function PolicyPage() {
  const query = usePolicy();
  const canManage = usePermission("policy.manage");
  const { data } = query;
  const quotas = data && quotasOf(data.quotas);
  return (
    <div className="q-page">
      <PageHeader
        title="Policy"
        description="The rules by which Quittance decides. Every change of them is on the ledger, so a verdict can always be checked against the rules of its time."
        actions={
          canManage &&
          data !== undefined && (
            <ButtonLink variant="primary" to="/policy/edit">
              Change the policy
            </ButtonLink>
          )
        }
      />
      {data === undefined || quotas === undefined ? (
        <div className="q-card">
          {query.isError ? (
            <ErrorState title="The policy could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
          ) : (
            <Loading label="Loading the policy…" rows={6} />
          )}
        </div>
      ) : (
        <>
          <p className="q-subtle">
            In force since <Time value={data.changedAt} />. Entry <EntryLink entry={data.version} underlined />
          </p>
          <section aria-label="Rules" className={tileGrid}>
            {tilesOf(data.policy).map(({ label, value, sentences }, i) => (
              <div key={label} className="q-card q-stat">
                <h2 className="q-stat__label">{label}</h2>
                <p className="q-stat__value">{value}</p>
                {sentences.map((sentence) => (
                  <p key={sentence} className="q-stat__meta">
                    {sentence}
                  </p>
                ))}
                {i === 0 && data.policy.quorumN === 1 && <SingleVantagePoint />}
              </div>
            ))}
          </section>
          <div className="q-cols">
            <div className="q-cols__main">
              <DueDates policy={data.policy} />
              <Card title={quotas.title}>
                {quotas.sentences.map((sentence) => (
                  <p key={sentence}>{sentence}</p>
                ))}
              </Card>
            </div>
            <div className="q-cols__side">
              <Card title="What a change applies to">
                <ul className="q-stack gap-3 q-subtle">
                  {data.runningWork.map((sentence) => (
                    <li key={sentence}>{sentence}</li>
                  ))}
                </ul>
              </Card>
            </div>
          </div>
          {!canManage && <p className="q-text-s q-subtle">Only an admin can change the policy.</p>}
        </>
      )}
    </div>
  );
}

function DueDates({ policy }: { policy: Policy }) {
  return (
    <Card title="Due dates" note={dueSentence(policy)} flush>
      <div className="q-tablewrap">
        <table className="q-table" aria-label="Due dates">
          <thead>
            <tr>
              <th scope="col">Severity</th>
              <th scope="col">Due after</th>
            </tr>
          </thead>
          <tbody>
            {(["critical", "high", "medium", "low", "info"] as const).map((severity) => (
              <tr key={severity}>
                <th scope="row">
                  <SeverityMark severity={severity} />
                </th>
                <td>{severity === "info" ? <span className="q-subtlest">None</span> : dueAfter(policy.slaDays[severity])}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}
