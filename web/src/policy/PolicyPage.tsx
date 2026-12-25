import { useQuery } from "@tanstack/react-query";

import { getPolicy } from "../api/client";
import { EntryLink } from "../ledger/EntryLink";
import { useOrganizationKey, usePermission } from "../session/session";
import { ButtonLink } from "../ui/Button";
import { PageHeader } from "../ui/PageHeader";
import { SingleVantagePoint } from "../ui/Outcome";
import { ErrorState, Loading } from "../ui/States";
import { Time } from "../ui/Time";
import { quotasOf, rulesOf, type Rule } from "./words";

export function usePolicy() {
  return useQuery({ queryKey: useOrganizationKey("policy"), queryFn: ({ signal }) => getPolicy(signal) });
}

/** The policy as sentences. Changing it is a page of its own. */
export function PolicyPage() {
  const query = usePolicy();
  const canManage = usePermission("policy.manage");
  const { data } = query;
  return (
    <>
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
      {data === undefined ? (
        query.isError ? (
          <ErrorState title="The policy could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
        ) : (
          <Loading label="Loading the policy…" rows={6} />
        )
      ) : (
        <>
          <p className="mb-3 text-ink-2">
            In force since <Time value={data.changedAt} />. Entry <EntryLink entry={data.version} />
          </p>
          <dl className="max-w-[56rem] border-b border-line">
            {[...rulesOf(data.policy), quotasOf(data.quotas)].map((rule) => (
              <RuleRow key={rule.title} rule={rule} single={rule.title === "Agreement" && data.policy.quorumN === 1} />
            ))}
          </dl>
          {!canManage && <p className="mt-3 text-small text-ink-2">Only an admin can change the policy.</p>}
        </>
      )}
    </>
  );
}

function RuleRow({ rule: { title, sentences }, single }: { rule: Rule; single: boolean }) {
  const [first, ...others] = sentences;
  return (
    <div className="grid gap-x-6 gap-y-1 border-t border-line py-3 md:grid-cols-[10rem_minmax(0,1fr)]">
      <dt className="font-medium">{title}</dt>
      <dd className="grid max-w-prose justify-items-start gap-1">
        <p>{first}</p>
        {others.map((sentence) => (
          <p key={sentence} className="text-ink-2">
            {sentence}
          </p>
        ))}
        {single && <SingleVantagePoint />}
      </dd>
    </div>
  );
}
