import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { downloadCheckpoint, issueCheckpoint, listLedgerKeys, rotateLedgerKey, type LedgerCheckpoint, type LedgerKey } from "../api/ledger";
import { describeError, hasCode, isOutcomeUnknown } from "../api/errors";
import { useRequestedForm } from "../app/requestedForm";
import { useOrganizationKey, usePermission, useSession } from "../session/session";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { CopyButton, Digest } from "../ui/Copy";
import { CancelButton, Dialog } from "../ui/Dialog";
import { saveFile } from "../ui/download";
import { Fact, Facts } from "../ui/Facts";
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
import { LedgerLimits } from "./LedgerLimits";
import { checkpointText } from "./words";

const useLedgerKey = () => useOrganizationKey("ledger");

/** What somebody outside needs to check the evidence, and what the evidence cannot show. */
export function KeysPage() {
  const list = useList(useOrganizationKey("ledger", "keys"), listLedgerKeys);
  const canRotate = usePermission("ledger.rotate_key");
  const [rotating, setRotating] = useState<LedgerKey>();
  const current = list.rows.find(({ retiredAtSeq }) => retiredAtSeq === undefined);

  const columns: Column<LedgerKey>[] = [
    { header: "Fingerprint", record: "title", cell: ({ fingerprint }) => <Digest label="key fingerprint" value={fingerprint} /> },
    {
      header: "Signs the entries",
      record: "line",
      cell: ({ activeFromSeq, retiredAtSeq }) => (
        <span className="whitespace-nowrap">
          <EntryLink entry={activeFromSeq} inSentence /> to {retiredAtSeq === undefined ? "now" : <EntryLink entry={retiredAtSeq} inSentence />}
        </span>
      ),
    },
    { header: "Created", record: "labelled", cell: ({ createdAt }) => <Time value={createdAt} /> },
    { header: "Replaced", record: "labelled", cell: ({ retiredAt }) => (retiredAt === undefined ? <span className="q-lozenge q-tone-success">In use</span> : <Time value={retiredAt} />) },
  ];

  return (
    <div className="q-page">
      <PageHeader
        title="Keys and checkpoints"
        description="Whoever checks your evidence without this installation needs the fingerprint of your ledger key. An earlier checkpoint shows them also that nothing before it was changed."
      />
      <div className="q-cols">
        <div className="q-cols__main">
          {current !== undefined && (
            <Card
              title="Fingerprint of the ledger key"
              foot={
                <span>
                  In use since entry <EntryLink entry={current.activeFromSeq} inSentence />. On the server,{" "}
                  <span className="q-mono">quittance key</span> prints the same fingerprint.
                </span>
              }
            >
              <div className="flex flex-wrap items-center gap-4">
                <code className="q-mono--lg min-w-0 flex-1 basis-72">{current.fingerprint}</code>
                <CopyButton what="fingerprint of the ledger key" value={current.fingerprint} />
              </div>
              <p className="max-w-prose">
                <b>Give this to your auditor through a channel you both trust,</b> and not together with an evidence pack.
              </p>
            </Card>
          )}
          <Card
            title="Key history"
            flush
            actions={
              canRotate && current !== undefined && (
                <Button
                  size="small"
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
          </Card>
        </div>
        <div className="q-cols__side">
          <Checkpoint />
          <LedgerLimits />
        </div>
      </div>
      {rotating !== undefined && (
        <RotateDialog
          current={rotating}
          onClose={() => {
            setRotating(undefined);
          }}
        />
      )}
    </div>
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
    <Card title="Checkpoint">
      <div ref={button} className="q-stack q-gap-4">
        <p className="q-subtle max-w-prose">{checkpointText}</p>
        {canIssue && (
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
                <span className="q-mono wrap-anywhere">
                  quittance verify pack.json --trusted-key ledger-key.txt --checkpoint {fileOf(last)}
                </span>
              </Fact>
            </Facts>
          </div>
        )}
      </div>
    </Card>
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
          <span className="block text-body-s text-text-subtle">
            In use since entry <EntryLink entry={current.activeFromSeq} underlined />
          </span>
        </Fact>
      </Facts>
      <section className="mt-4 border-t border-border pt-3">
        <h3 className="q-h4 mb-1.5">What will be recorded</h3>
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
