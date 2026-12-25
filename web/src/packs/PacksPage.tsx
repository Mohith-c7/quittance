import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useLocation } from "react-router";

import { createPack, downloadPack, listPacks, type Pack } from "../api/cases";
import { describeError, isOutcomeUnknown } from "../api/errors";
import { AddIcon } from "../app/navigationIcons";
import { useRequestedForm } from "../app/requestedForm";
import { isDay, startOfDay } from "../audit/dates";
import { actorName } from "../cases/words";
import { EntryLink } from "../ledger/EntryLink";
import { useOrganizationKey } from "../session/session";
import { Button } from "../ui/Button";
import { formatCount } from "../ui/clock";
import { CopyButton, Digest } from "../ui/Copy";
import { CancelButton, Dialog } from "../ui/Dialog";
import { formatBytes, saveFile } from "../ui/download";
import { Fact, Facts } from "../ui/Facts";
import { Actions, DateField, Form } from "../ui/Form";
import { RecordIcon } from "../ui/icons";
import { List, useList } from "../ui/List";
import { useMessages } from "../ui/Messages";
import { Notice } from "../ui/Notice";
import { SingleVantagePoint } from "../ui/Outcome";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";

/**
 * With the beginning of its digest: two packs can cover the same entries, and the browser would give the second a name of its
 * own, so that the command below checked the first.
 */
const fileName = ({ fromEntry, toEntry, sha256 }: Pack) => `quittance-pack-${String(fromEntry)}-${String(toEntry)}-${sha256.slice(0, 8)}.json`;

/** The command of the offline verifier, for exactly this file and this key. */
const command = (pack: Pack) => `quittance verify ${fileName(pack)} --trusted-key ${pack.ledgerKey}`;

function Period({ of: { from, to } }: { of: Pack }) {
  // The end is excluded. A pack of whole days is told by its last day.
  const end = new Date(to);
  const wholeDays = [from, to].every((time) => /T00:00:00(\.0+)?Z$/.test(time));
  if (!wholeDays) {
    return (
      <>
        <Time value={from} /> to <Time value={to} />
      </>
    );
  }
  return (
    <>
      <Time value={from} dayOnly /> to <Time value={new Date(end.getTime() - 1).toISOString()} dayOnly />
    </>
  );
}

const Entries = ({ of: { fromEntry, toEntry } }: { of: Pack }) => (
  <span className="whitespace-nowrap">
    <EntryLink entry={fromEntry} inSentence /> to <EntryLink entry={toEntry} inSentence />
  </span>
);

/** Evidence for somebody who does not have to trust this installation. */
export function PacksPage() {
  const packsKey = useOrganizationKey("packs");
  const list = useList(packsKey, listPacks);
  const location = useLocation() as { state: unknown };
  const [creating, setCreating] = useState<{ from: string }>();
  const [opened, setOpened] = useState<{ pack: Pack; isNew: boolean }>();
  useRequestedForm(() => {
    setCreating({ from: requestedDay(location.state) });
  });
  const columns: Column<Pack>[] = [
    {
      header: "Period",
      record: "title",
      cell: (pack) => (
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1 q-strong">
          <span>
            <Period of={pack} />
          </span>
          {pack.singleVantagePoint && <SingleVantagePoint />}
        </span>
      ),
    },
    { header: "Entries", record: "line", cell: (pack) => <Entries of={pack} /> },
    { header: "Size", record: "labelled", from: "lg", cell: (pack) => <span className="whitespace-nowrap">{formatBytes(pack.sizeBytes)}</span> },
    { header: "Created by", record: "labelled", cell: (pack) => actorName(pack.createdBy) },
    { header: "Created", record: "labelled", from: "lg", cell: (pack) => <Time value={pack.createdAt} /> },
    { header: "File digest", record: "none", from: "xl", cell: (pack) => <Digest label="digest of the pack" value={pack.sha256} /> },
    {
      header: "Actions",
      headerHidden: true,
      record: "line",
      cell: (pack) => (
        <Button
          size="small"
          onClick={() => {
            setOpened({ pack, isNew: false });
          }}
        >
          Download or verify
          <span className="sr-only">: entries {pack.fromEntry} to {pack.toEntry}</span>
        </Button>
      ),
    },
  ];
  return (
    <div className="q-page">
      <PageHeader
        title="Evidence packs"
        description="One file with the signed ledger entries of a period and the observations they rest on. It is checked offline, without this installation."
        actions={
          <Button
            variant="primary"
            onClick={() => {
              setCreating({ from: "" });
            }}
          >
            <AddIcon />
            Create a pack
          </Button>
        }
      />
      <List
        nouns={["pack", "packs"]}
        list={list}
        columns={columns}
        rowKey={({ id }) => id}
        empty={
          <EmptyState
            Icon={RecordIcon}
            title="No packs yet"
            actions={
              <Button
                variant="primary"
                onClick={() => {
                  setCreating({ from: "" });
                }}
              >
                <AddIcon />
                Create a pack
              </Button>
            }
          >
            A pack lets an auditor, a customer or an insurer check your closures without access to Quittance.
          </EmptyState>
        }
      />
      {creating !== undefined && (
        <CreateDialog
          from={creating.from}
          onCreated={(pack) => {
            setCreating(undefined);
            setOpened({ pack, isNew: true });
          }}
          onClose={() => {
            setCreating(undefined);
          }}
        />
      )}
      {opened !== undefined && (
        <PackDialog
          {...opened}
          onClose={() => {
            setOpened(undefined);
          }}
        />
      )}
    </div>
  );
}

/** The day that the page of a case asks for with the form. */
function requestedDay(state: unknown): string {
  if (typeof state !== "object" || state === null || !("from" in state) || typeof state.from !== "string") return "";
  return isDay(state.from) ? state.from : "";
}

const today = () => new Date().toISOString().slice(0, 10);

interface CreateDialogProps {
  from: string;
  onCreated: (pack: Pack) => void;
  onClose: () => void;
}

function CreateDialog({ from, onCreated, onClose }: CreateDialogProps) {
  const client = useQueryClient();
  const packsKey = useOrganizationKey("packs");
  const create = useMutation({
    mutationFn: createPack,
    onSuccess: async (pack) => {
      onCreated(pack);
      await client.invalidateQueries({ queryKey: packsKey });
    },
    onError: (error) => {
      if (isOutcomeUnknown(error)) void client.invalidateQueries({ queryKey: packsKey });
    },
  });
  return (
    <Dialog title="Create an evidence pack" persistent={create.isPending} onClose={onClose}>
      <Form
        fields={["from", "to"]}
        error={create.error}
        unknownOutcome={["It is not known whether the pack was made.", "Look for it in the list before you create it again."]}
        errorFields={{
          empty_period: { field: "to", message: "The ledger has no entry in this period. Choose an earlier first day or a later last day." },
          pack_too_large: { field: "from", message: "The file would be larger than the server allows. Choose a shorter period." },
        }}
        validate={(values) => {
          const wrong = "Write a day that exists as YYYY-MM-DD.";
          return {
            ...(!isDay(values.from) && { from: wrong }),
            ...(!isDay(values.to) ? { to: wrong } : isDay(values.from) && values.to < values.from && { to: "The last day is before the first day." }),
          };
        }}
        onSubmit={(values) => {
          // The API excludes the end, and a person expects the last day to be included.
          create.mutate({ from: startOfDay(values.from), to: startOfDay(values.to, 1) });
        }}
      >
        <div className="grid gap-4 md:grid-cols-2">
          <DateField name="from" label="First day" defaultValue={from} />
          <DateField name="to" label="Last day" defaultValue={today()} />
        </div>
        <section className="border-t border-border pt-3">
          <h3 className="q-h4 mb-1.5">What the file will hold</h3>
          <ul className="list-disc pl-4.5 *:py-0.5">
            <li>Every ledger entry of these days without a gap, so also those about other cases, domains and the policy.</li>
            <li>The signed observations that they rest on, the entries needed to check them, and a new checkpoint.</li>
            <li>No response bodies, because they are never stored.</li>
          </ul>
        </section>
        <Actions>
          <Button type="submit" variant="primary" pending={create.isPending} pendingLabel="Creating…">
            Create the pack
          </Button>
          <CancelButton unavailable={create.isPending ? "Wait for the answer." : undefined} />
        </Actions>
        <p role="status" className="text-body-s text-text-subtle">
          {create.isPending && "The pack is being made. That can take a minute, and longer while the server works on others."}
        </p>
      </Form>
    </Dialog>
  );
}

function PackDialog({ pack, isNew, onClose }: { pack: Pack; isNew: boolean; onClose: () => void }) {
  const messages = useMessages();
  const download = useMutation({
    mutationFn: downloadPack,
    onSuccess: (content) => {
      saveFile(fileName(pack), content);
      messages.success({ title: `${fileName(pack)} was downloaded`, detail: "Send it together with the command, but the key through another channel." });
    },
  });
  return (
    <Dialog title={isNew ? "The pack is ready" : "Evidence pack"} onClose={onClose}>
      <Facts>
        <Fact label="Period">
          <Period of={pack} />
        </Fact>
        <Fact label="Entries">
          <Entries of={pack} />, all of them without a gap
        </Fact>
        <Fact label="Ledger head">
          <EntryLink entry={pack.headEntry} inSentence /> when the pack was made
        </Fact>
        <Fact label="Observations">{formatCount(pack.observations)}</Fact>
        <Fact label="Created">
          <Time value={pack.createdAt} /> by {actorName(pack.createdBy)}
        </Fact>
        <Fact label="File">
          {fileName(pack)}, {formatBytes(pack.sizeBytes)}
        </Fact>
        <Fact label="File digest">
          <Digest label="digest of the pack" value={pack.sha256} />
        </Fact>
      </Facts>
      {pack.singleVantagePoint && (
        <p className="mt-3 flex flex-wrap items-center gap-2">
          <SingleVantagePoint /> At least one verdict in it rests on one vantage point alone.
        </p>
      )}
      <section className="mt-4 border-t border-border pt-3">
        <h3 className="q-h4 mb-1.5">Check it offline</h3>
        <pre className="q-codeblock">{command(pack)}</pre>
        <div className="mt-2 flex flex-wrap gap-2">
          <CopyButton what="the command" value={command(pack)} />
        </div>
        <p className="mt-2 text-body-s text-text-subtle">
          The fingerprint in it is that of your ledger key. The check is worth something only if the recipient has this fingerprint from a
          channel that both of you trust, and not from the message with the pack.
        </p>
      </section>
      {download.isError && (
        <div className="mt-4">
          <Notice tone="error">
            <b>The pack was not downloaded.</b> {describeError(download.error)}
          </Notice>
        </div>
      )}
      <div className="mt-4">
        <Actions>
          <Button
            variant="primary"
            pending={download.isPending}
            pendingLabel="Downloading…"
            onClick={() => {
              download.mutate(pack);
            }}
          >
            Download the pack
          </Button>
          <CancelButton>Close</CancelButton>
        </Actions>
      </div>
    </Dialog>
  );
}
