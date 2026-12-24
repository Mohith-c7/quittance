import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router";

import { downloadCheckpoint, issueCheckpoint, listLedgerKeys, rotateLedgerKey, type LedgerCheckpoint, type LedgerKey } from "../api/ledger";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { useRequestedForm } from "../app/requestedForm";
import { useOrganizationKey, usePermission, useSession } from "../session/session";
import { Button } from "../ui/Button";
import { CopyButton, Digest } from "../ui/Copy";
import { CancelButton, Dialog } from "../ui/Dialog";
import { saveFile } from "../ui/download";
import { Fact, Facts, Section } from "../ui/Facts";
import { Actions } from "../ui/Form";
import { KeyIcon } from "../ui/icons";
import { List, useList } from "../ui/List";
import { useMessages } from "../ui/Messages";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { EntryLink, SeeEntry } from "./EntryLink";
import { checkpointText, ledgerLimits } from "./words";

const useLedgerKey = () => useOrganizationKey("ledger");

/** What somebody outside needs to check the evidence, and what the evidence cannot show. */
export function KeysPage() {
  const list = useList(useOrganizationKey("ledger", "keys"), listLedgerKeys);
  const canRotate = usePermission("ledger.rotate_key");
  const [rotating, setRotating] = useState<LedgerKey>();
  const current = list.rows.find(({ retiredAtSeq }) => retiredAtSeq === undefined);
  const { hash } = useLocation();
  useEffect(() => {
    if (hash !== "#limits") return;
    const target = document.getElementById("limits");
    target?.scrollIntoView({ block: "start" });
    target?.focus({ preventScroll: true });
  }, [hash]);

  const columns: Column<LedgerKey>[] = [
    { header: "Fingerprint", record: "title", cell: ({ fingerprint }) => <Digest label="key fingerprint" value={fingerprint} /> },
    {
      header: "Signs the entries",
      record: "line",
      cell: ({ activeFromSeq, retiredAtSeq }) => (
        <span className="whitespace-nowrap">
          <EntryLink entry={activeFromSeq} /> to {retiredAtSeq === undefined ? "now" : <EntryLink entry={retiredAtSeq} />}
        </span>
      ),
    },
    { header: "Created", record: "labelled", cell: ({ createdAt }) => <Time value={createdAt} /> },
    { header: "Replaced", record: "labelled", cell: ({ retiredAt }) => (retiredAt === undefined ? <span className="text-ink-2">In use</span> : <Time value={retiredAt} />) },
  ];

  return (
    <>
      <PageHeader
        title="Keys and checkpoints"
        description="Whoever checks your evidence without this installation needs the fingerprint of your ledger key. An earlier checkpoint shows them also that nothing before it was changed."
      />
      <div className="grid gap-x-10 gap-y-8 xl:grid-cols-[minmax(0,1fr)_23.75rem]">
        <div className="grid min-w-0 content-start gap-8">
          {current !== undefined && (
            <Section title="Fingerprint of the ledger key">
              <div className="flex flex-wrap items-center gap-3 rounded-frame border border-line-strong px-3.5 py-3">
                <code className="min-w-0 flex-1 basis-72 text-section wrap-anywhere">{current.fingerprint}</code>
                <CopyButton what="fingerprint of the ledger key" value={current.fingerprint} />
              </div>
              <p className="mt-2 max-w-prose">
                <b>Give this to your auditor through a channel you both trust,</b> and not together with an evidence pack. On the server,{" "}
                <span className="data">quittance key</span> prints the same fingerprint.
              </p>
            </Section>
          )}
          <Checkpoint />
          <Section
            title="Key history"
            actions={
              canRotate &&
              current !== undefined && (
                <Button
                  onClick={() => {
                    setRotating(current);
                  }}
                >
                  Replace the key
                </Button>
              )
            }
          >
            <List
              nouns={["key", "keys"]}
              list={list}
              columns={columns}
              rowKey={({ fingerprint }) => fingerprint}
              empty={<EmptyState Icon={KeyIcon} title="No key yet">The first entry of the ledger brings the first key.</EmptyState>}
            />
          </Section>
        </div>
        <section id="limits" tabIndex={-1} aria-label="What the ledger cannot show" className="outline-none">
          <h2 className="mb-1">What the ledger cannot show</h2>
          <ul className="text-small">
            {ledgerLimits.map((limit) => (
              <li key={limit} className="border-line py-2 not-first:border-t">
                {limit}
              </li>
            ))}
          </ul>
        </section>
      </div>
      {rotating !== undefined && (
        <RotateDialog
          current={rotating}
          onClose={() => {
            setRotating(undefined);
          }}
        />
      )}
    </>
  );
}

const fileOf = ({ seq }: LedgerCheckpoint) => `quittance-checkpoint-${String(seq)}.json`;

function Checkpoint() {
  const canIssue = usePermission("ledger.issue_checkpoint");
  const messages = useMessages();
  const button = useRef<HTMLDivElement>(null);
  const [last, setLast] = useState<LedgerCheckpoint>();
  // The palette leads to the button and does not press it.
  const [wanted, setWanted] = useState(false);
  useRequestedForm(() => {
    setWanted(true);
  });
  useEffect(() => {
    // In a step of its own, because a new page takes the focus first.
    if (wanted) button.current?.querySelector("button")?.focus();
  }, [wanted]);
  const download = useMutation({
    mutationFn: async () => {
      const checkpoint = await issueCheckpoint();
      return { checkpoint, content: await downloadCheckpoint(checkpoint.id) };
    },
    onSuccess: ({ checkpoint, content }) => {
      setLast(checkpoint);
      saveFile(fileOf(checkpoint), content);
      messages.success({ title: `${fileOf(checkpoint)} was downloaded`, detail: "Give it to somebody outside, or keep it where nobody here can change it." });
    },
  });
  return (
    <Section title="Checkpoint">
      <p className="max-w-prose text-ink-2">{checkpointText}</p>
      <div ref={button} className="mt-3 grid justify-items-start gap-3">
        {canIssue ? (
          <Button
            variant="primary"
            pending={download.isPending}
            pendingLabel="Downloading…"
            onClick={() => {
              download.mutate();
            }}
          >
            Download a checkpoint
          </Button>
        ) : (
          <p className="text-small text-ink-2">Your role cannot issue one. Ask an admin of the organisation.</p>
        )}
        {download.isError && (
          <Notice tone="error">
            <b>No checkpoint was downloaded.</b> {describeError(download.error)}
          </Notice>
        )}
        {last !== undefined && (
          <div className="min-w-0">
            <Facts>
              <Fact label="Downloaded">{fileOf(last)}</Fact>
              <Fact label="Last entry">
                <EntryLink entry={last.seq} />
              </Fact>
              <Fact label="Its hash">
                <Digest label="hash of the last entry" value={last.headHash} />
              </Fact>
              <Fact label="Issued">
                <Time value={last.issuedAt} seconds />
              </Fact>
              <Fact label="Check a pack with it">
                <span className="data">
                  quittance verify pack.json --trusted-key ledger-key.txt --checkpoint {fileOf(last)}
                </span>
              </Fact>
            </Facts>
          </div>
        )}
      </div>
    </Section>
  );
}

function RotateDialog({ current, onClose }: { current: LedgerKey; onClose: () => void }) {
  const client = useQueryClient();
  const key = useLedgerKey();
  const messages = useMessages();
  const { user } = useSession();
  const refresh = () => client.invalidateQueries({ queryKey: key });
  const rotate = useMutation({
    mutationFn: () => rotateLedgerKey(current.fingerprint),
    onSuccess: async (next) => {
      // The entry that names a key is the last one that the key before it signs.
      const entry = next.activeFromSeq - 1;
      messages.success({
        title: `Key replaced as entry #${String(entry)}`,
        detail: "Fingerprints that you gave out before stay valid.",
        action: <SeeEntry entry={entry} />,
      });
      onClose();
      await refresh();
    },
    onError: (error) => {
      if (hasCode(error, "ledger_key_changed")) void refresh();
    },
  });
  const late = hasCode(rotate.error, "ledger_key_changed");
  return (
    // Whoever closed it while the request runs would not learn that it was refused, and it cannot be undone.
    <Dialog title="Replace the ledger key?" persistent={rotate.isPending} onClose={onClose}>
      <Facts>
        <Fact label="Key now">
          <Digest label="fingerprint of the current key" value={current.fingerprint} />
          <span className="block text-small text-ink-2">
            In use since entry <EntryLink entry={current.activeFromSeq} />
          </span>
        </Fact>
      </Facts>
      <section className="mt-4 border-t border-line pt-3">
        <h3 className="mb-1.5">What will be recorded</h3>
        <Facts>
          <Fact label="By">{user.displayName}</Fact>
          <Fact label="Entry">The new key, signed by the old and the new one</Fact>
          <Fact label="Old key">Its private part is erased. This cannot be undone.</Fact>
          <Fact label="No change">Entries, packs and checkpoints stay valid, and so do the fingerprints that you gave out</Fact>
        </Facts>
      </section>
      <div className="mt-4">
        {rotate.error !== null && (
          <div className="mb-3">
            <Notice tone="error">
              {late ? (
                <>
                  <b>Somebody else has just replaced the key.</b> Nothing was recorded for you.
                </>
              ) : (
                <>
                  <b>{isOutcomeUnknown(rotate.error) ? "It is not known whether the key was replaced." : "The key was not replaced."}</b>{" "}
                  {describeError(rotate.error)}
                </>
              )}
            </Notice>
          </div>
        )}
        <Actions>
          {late ? (
            <Button variant="primary" onClick={onClose}>
              Show the keys
            </Button>
          ) : (
            <>
              <Button
                variant="primary"
                pending={rotate.isPending}
                pendingLabel="Replacing…"
                onClick={() => {
                  rotate.mutate();
                }}
              >
                Replace the key
              </Button>
              <CancelButton unavailable={rotate.isPending ? "Wait for the answer." : undefined} />
            </>
          )}
        </Actions>
      </div>
    </Dialog>
  );
}
