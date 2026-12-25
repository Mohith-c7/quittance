import { useQuery } from "@tanstack/react-query";

import { ApiError, isRecord } from "../api/client";
import { getLedgerEntry, type LedgerEntryDetail } from "../api/ledger";
import { useOrganizationKey } from "../session/session";
import { CopyButton, Digest } from "../ui/Copy";
import { Fact, Facts } from "../ui/Facts";
import { EmptyState, ErrorState, Loading } from "../ui/States";
import { Time } from "../ui/Time";
import { useActorNames } from "./actors";
import { EntryLink } from "./EntryLink";
import { StatementFacts } from "./statement";
import { kindNames } from "./words";

const methods = { session: "signed in", api_key: "with an API key", none: undefined };

/** One entry with everything that is signed in it. An entry never changes, so it is asked for once. */
export function EntryPanel({ seq }: { seq: number }) {
  const query = useQuery({
    queryKey: useOrganizationKey("ledger", "entry", seq),
    queryFn: ({ signal }) => getLedgerEntry(seq, signal),
    staleTime: Infinity,
  });
  const { data: entry } = query;
  if (entry === undefined) {
    if (query.error instanceof ApiError && query.error.status === 404) {
      return <EmptyState title={`There is no entry #${String(seq)}`}>The ledger of this organisation does not have this number yet.</EmptyState>;
    }
    return query.isError ? (
      <ErrorState title="The entry could not be loaded" error={query.error} retrying={query.isFetching} onRetry={() => void query.refetch()} />
    ) : (
      <Loading label="Loading the entry…" rows={8} />
    );
  }
  return <Entry entry={entry} />;
}

function Entry({ entry }: { entry: LedgerEntryDetail }) {
  const nameOf = useActorNames();
  const { seq, kind, event, summary, recordedAt, actor, entryHash, prevEntryHash, envelopeDigest, signingKey } = entry;
  const envelope = decodeEnvelope(entry.envelope);
  const how = methods[actor.authMethod];
  return (
    <div className="q-stack gap-5">
      <h2 className="q-h4 wrap-anywhere">{summary}</h2>
      <div>
        <Facts inPanel>
          <Fact label="Recorded">
            <Time value={recordedAt} seconds />
          </Fact>
          <Fact label="By">
            {nameOf(actor)}
            {how !== undefined && <span className="text-text-subtle">, {how}</span>}
          </Fact>
          <Fact label="Kind">
            {kindNames[kind]}, <span className="q-mono">{event}</span>
          </Fact>
        </Facts>
      </div>
      <section className="q-stack">
        <h3 className="q-h4">Signed statement</h3>
        <StatementFacts entry={entry} />
      </section>
      <section className="q-stack">
        <h3 className="q-h4">Signature and chain</h3>
        <Facts inPanel>
          <Fact label={envelope.signatures === 2 ? "Signed by the old key" : "Signed by"}>
            <Digest label="fingerprint of the signing key" value={signingKey.fingerprint} />
            {envelope.signatures === 2 && <span className="block text-body-s text-text-subtle">And by the new key, which it names</span>}
          </Fact>
          <Fact label="Entry hash">
            <Digest label="entry hash" value={entryHash} />
          </Fact>
          <Fact label="Hash before it">
            <Digest label="hash of the entry before it" value={prevEntryHash} />
            {seq > 1 ? (
              <span className="block text-body-s text-text-subtle">
                Entry <EntryLink entry={seq - 1} underlined />
              </span>
            ) : (
              <span className="block text-body-s text-text-subtle">This is the first entry</span>
            )}
          </Fact>
          <Fact label="Envelope digest">
            <Digest label="envelope digest" value={envelopeDigest} />
          </Fact>
        </Facts>
        <div className="flex flex-wrap gap-2 pt-1">
          <CopyButton what="as it was signed" label="Copy the envelope" value={envelope.text} />
        </div>
        <p className="q-text-s q-subtle">
          The envelope is the exact text that was signed and stored, and its SHA-256 is the envelope digest. This page does not check the
          signature. <span className="q-mono">quittance verify</span> checks it in an evidence pack, without this installation.
        </p>
      </section>
    </div>
  );
}

/** The bytes of the envelope as text, and how many signatures it carries. */
function decodeEnvelope(base64: string): { text: string; signatures: number | undefined } {
  try {
    const bytes = Uint8Array.from(atob(base64), (char) => char.charCodeAt(0));
    const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
    const envelope: unknown = JSON.parse(text);
    const signatures = isRecord(envelope) ? envelope["signatures"] : undefined;
    return { text, signatures: Array.isArray(signatures) ? signatures.length : undefined };
  } catch {
    // Whoever checks it can still work with what the server sent.
    return { text: base64, signatures: undefined };
  }
}
