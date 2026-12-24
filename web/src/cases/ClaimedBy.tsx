import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";

import { listCaseFindings, type Case, type CaseDetail, type Finding } from "../api/cases";
import { describeError } from "../api/errors";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { formatCount } from "../ui/clock";
import { Digest } from "../ui/Copy";
import { severities } from "../ui/Severity";
import { Time } from "../ui/Time";
import { actorName, sourceNames, titleOf } from "./words";

/** More findings than this are behind a button. */
const few = 2;

/** The findings that share the case. They are claims, so nothing here is evidence. */
export function ClaimedBy({ detail: { case: c, findings } }: { detail: CaseDetail }) {
  const [all, setAll] = useState(false);
  const older = useInfiniteQuery({
    queryKey: useOrganizationKey("case", c.id, "more", "findings", findings.nextCursor),
    queryFn: ({ pageParam, signal }) => listCaseFindings(c.id, pageParam, signal),
    initialPageParam: findings.nextCursor,
    getNextPageParam: (page) => page.nextCursor,
    enabled: false,
  });
  const loaded = [...findings.items, ...(older.data?.pages.flatMap((page) => page.items) ?? [])];
  const shown = all ? loaded : loaded.slice(0, few);
  const more = all && (older.data === undefined ? findings.nextCursor !== undefined : older.hasNextPage);
  return (
    <div className="grid gap-2">
      <ul className="grid gap-2">
        {shown.map((finding) => (
          <li key={finding.id}>
            <Claim finding={finding} of={c} />
          </li>
        ))}
      </ul>
      {older.isError && <p className="text-small text-ink-2">{describeError(older.error)}</p>}
      {!all && loaded.length > few && (
        <div>
          <Button
            onClick={() => {
              setAll(true);
            }}
          >
            Show all {formatCount(c.findings)} findings
          </Button>
        </div>
      )}
      {more && (
        <div>
          <Button
            pending={older.isFetching}
            pendingLabel="Loading…"
            onClick={() => void (older.data === undefined ? older.refetch() : older.fetchNextPage())}
          >
            Show older findings
          </Button>
        </div>
      )}
    </div>
  );
}

/** The title and the severity are only told where they differ from those of the case. */
function Claim({ finding, of: c }: { finding: Finding; of: Case }) {
  const { source, sourceRuleId, severity, receivedAt, receivedBy, fileSha256 } = finding;
  return (
    <>
      {sourceNames[source]}, <Time value={receivedAt} dayOnly />
      <span className="block text-small text-ink-2">
        {finding.title !== c.title && finding.title !== "" && `“${titleOf(finding)}”. `}
        {severity !== c.severity && `${severities[severity].label}. `}
        Added by {actorName(receivedBy)}
        {sourceRuleId !== undefined && (
          <>
            , template <span className="data">{sourceRuleId}</span>
          </>
        )}
      </span>
      {fileSha256 !== undefined && (
        <span className="block text-small text-ink-2">
          File <Digest label="digest of the uploaded file" value={fileSha256} />
        </span>
      )}
    </>
  );
}
