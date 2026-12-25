import { useMutation, useQueryClient, type InfiniteData } from "@tanstack/react-query";
import { useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";

import { createEnrolmentToken, listVantages, revokeVantage, type Vantage, type VantageEnrolmentToken, type VantageList } from "../api/assets";
import { hasCode } from "../api/errors";
import { AddIcon } from "../app/navigationIcons";
import { usePageCommand } from "../app/pageCommands";
import { useRequestedForm } from "../app/requestedForm";
import { useOrganizationKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { formatCount } from "../ui/clock";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { Digest } from "../ui/Copy";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Fact, Facts } from "../ui/Facts";
import { Actions, Form, TextField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { useMessages } from "../ui/Messages";
import { returnFocus } from "../ui/modal";
import { Note } from "../ui/Notice";
import { OneTimeSecret, SecretValue } from "../ui/OneTimeSecret";
import { SingleVantagePoint } from "../ui/Outcome";
import { PageHeader } from "../ui/PageHeader";
import { SidePanel } from "../ui/SidePanel";
import { EmptyState, PartialNote } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { useRowSelection } from "../ui/useRowSelection";
import { vantageParam } from "./VantageLink";
import { clockText, quorumEffect, troubleOf, vantageStates, withoutOne } from "./words";

const useVantagesKey = () => useOrganizationKey("vantages");

/** The machines that look from outside. They belong to the installation, and operators manage them. */
export function VantagesPage() {
  const canManage = usePermission("vantage.manage");
  const list = useList(useVantagesKey(), listVantages);
  const { rows } = list;
  // Every page of the list says the same about the quorum.
  const pages = (list.query.data as InfiniteData<VantageList> | undefined)?.pages;
  const quorum = pages?.at(-1)?.quorum;
  const [enrolling, setEnrolling] = useState(false);
  const [revoking, setRevoking] = useState<Vantage | null>(null);
  const start = () => {
    setEnrolling(true);
  };
  useRequestedForm(() => {
    if (canManage) start();
  });
  const selection = useRowSelection({ param: vantageParam, keys: rows.map(({ id }) => id), noun: "vantage point" });
  const selected = rows.find(({ id }) => id === selection.selected);

  const columns: Column<Vantage>[] = [
    {
      header: "Name",
      record: "title",
      wide: true,
      cell: ({ id, name }) => (
        <button
          type="button"
          data-row={id}
          aria-expanded={id === selected?.id}
          onClick={() => {
            selection.select(id);
          }}
          className="q-link--strong min-h-6 text-left hover:underline max-md:-my-2 max-md:min-h-11"
        >
          {name}
        </button>
      ),
    },
    { header: "Operated", record: "line", from: "lg", cell: (v) => (v.class === "built_in" ? "Built in" : "By an operator") },
    { header: "State", record: "end", cell: (v) => <State of={v} /> },
    { header: "Last report", record: "labelled", cell: ({ lastReportAt }) => (lastReportAt === undefined ? <Grey>None yet</Grey> : <Time value={lastReportAt} />) },
    { header: "Checks in 24 h", record: "labelled", inPanel: true, cell: ({ checks24h }) => (checks24h.total === 0 ? <Grey>None</Grey> : formatCount(checks24h.total)) },
    { header: "Could not tell in 24 h", record: "labelled", inPanel: true, cell: ({ checks24h }) => <Undecided of={checks24h} /> },
  ];

  return (
    <div className="q-page">
      <PageHeader
        title="Vantage points"
        description="The machines that look at your hosts from outside. They belong to this installation. The checks counted here are those of your organisation."
        actions={
          canManage && (
            <Button variant="primary" onClick={start}>
              <AddIcon />
              Enrol a vantage point
            </Button>
          )
        }
      />
      {quorum !== undefined && <QuorumNote quorum={quorum} canManage={canManage} silent={rows.filter(({ state }) => state === "not_reporting")} />}
      <div className="flex items-start gap-6">
        <div className="min-w-0 flex-1">
          <List
            nouns={["vantage point", "vantage points"]}
            list={list}
            columns={columns}
            rowKey={({ id }) => id}
            selection={{
              selected: selected?.id ?? null,
              onSelect: ({ id }) => {
                selection.select(id);
              },
            }}
            empty={
              <EmptyState title="No vantage points">
                No run can start without one. {canManage ? "Enrol one on another machine." : "Ask an operator of this installation to enrol one."}
              </EmptyState>
            }
          />
        </div>
        {selected !== undefined && quorum !== undefined && (
          <SidePanel
            label="Selected vantage point"
            noun="vantage point"
            slide={selection.slide}
            head={<State of={selected} />}
            onPrevious={selection.step(-1)}
            onNext={selection.step(1)}
            onClose={selection.close}
            opener={selection.opener}
          >
            <Details
              of={selected}
              onRevoke={
                canManage && selected.class !== "built_in" && selected.state !== "revoked"
                  ? () => {
                      setRevoking(selected);
                    }
                  : undefined
              }
            />
          </SidePanel>
        )}
      </div>
      {enrolling && (
        <EnrolDialog
          onClose={() => {
            setEnrolling(false);
          }}
        />
      )}
      {revoking !== null && quorum !== undefined && (
        <RevokeDialog
          vantage={revoking}
          quorum={quorum}
          onClose={() => {
            setRevoking(null);
          }}
        />
      )}
    </div>
  );
}

const Grey = ({ children }: { children: string }) => <span className="q-subtlest">{children}</span>;

const stateTones: Record<Vantage["state"], string> = { reporting: "q-tone-success", not_reporting: "q-tone-warning", revoked: "q-tone-neutral" };

function State({ of: { state, clock } }: { of: Vantage }) {
  return (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-0.5">
      <span className={`q-lozenge ${stateTones[state]}`}>{vantageStates[state]}</span>
      {state !== "revoked" && clock.state === "out_of_bounds" && <span className="q-lozenge q-tone-warning">Clock is wrong</span>}
    </span>
  );
}

function Undecided({ of: { total, undecided } }: { of: Vantage["checks24h"] }) {
  // A 0 would look like a good result where nothing was measured.
  if (total === 0) return <Grey>Not measured</Grey>;
  return undecided === 0 ? "None" : formatCount(undecided);
}

interface QuorumNoteProps {
  quorum: VantageList["quorum"];
  canManage: boolean;
  /** Those that should report and do not. */
  silent: readonly Vantage[];
}

function QuorumNote({ quorum, canManage, silent }: QuorumNoteProps) {
  const { enough, what, effect } = quorumEffect(quorum);
  const canReadPolicy = usePermission("policy.read");
  const text = (
    <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
      <span>
        <b>{what}</b> {effect}
        {!enough && !canManage && " Operators of this installation can add one."}
        {silent.map(({ id, name, lastReportAt }) => (
          <span key={id}>
            {" "}
            {name} {lastReportAt === undefined ? "has not reported yet." : <>has not reported since <Time value={lastReportAt} />.</>}
          </span>
        ))}
      </span>
      {quorum.n === 1 && <SingleVantagePoint />}
      {canReadPolicy && (
        <Link to="/policy" className="q-link max-md:inline-flex max-md:min-h-11 max-md:items-center">
          See the policy
        </Link>
      )}
    </span>
  );
  return enough ? <Note tone={silent.length === 0 ? "neutral" : "unsure"}>{text}</Note> : <PartialNote>{text}</PartialNote>;
}

function Details({ of: vantage, onRevoke }: { of: Vantage; onRevoke: (() => void) | undefined }) {
  const { name, enrolledAt, lastReportAt, revokedAt, agentVersion, keyFingerprint, addressFamilies, checks24h, clock } = vantage;
  const canReadLedger = usePermission("ledger.read");
  const troubles = troubleOf(vantage);
  return (
    <>
      <h2 className="q-h3 wrap-anywhere">{name}</h2>
      <p className="mb-3 text-text-subtle">{vantage.class === "built_in" ? "Built in: it runs inside the server" : "Run by an operator on another machine"}</p>
      {troubles.length > 0 && (
        <div className="mb-3 grid gap-2">
          {troubles.map((text) => (
            <Note key={text}>{text}</Note>
          ))}
        </div>
      )}
      <Facts>
        <Fact label="Last report">{lastReportAt === undefined ? "None yet" : <Time value={lastReportAt} />}</Fact>
        <Fact label="Checks in 24 h">{checks24h.total === 0 ? "None" : formatCount(checks24h.total)}</Fact>
        <Fact label="Could not tell">
          <Undecided of={checks24h} />
        </Fact>
        <Fact label="Networks">
          {addressFamilies.length === 0 ? "Not reported yet" : addressFamilies.map((family) => (family === "ipv4" ? "IPv4" : "IPv6")).join(" and ")}
        </Fact>
        <Fact label="Clock">{clockText(clock)}</Fact>
        <Fact label="Version">{agentVersion === undefined ? "Not reported yet" : <span className="q-mono">{agentVersion}</span>}</Fact>
        <Fact label="Enrolled">
          <Time value={enrolledAt} />
        </Fact>
        {revokedAt !== undefined && (
          <Fact label="Revoked">
            <Time value={revokedAt} />
          </Fact>
        )}
        <Fact label="Key">
          <Digest label={`key fingerprint of ${name}`} value={keyFingerprint} />
        </Fact>
      </Facts>
      <p className="mt-3 text-body-s text-text-subtle">
        It signs every observation with this key.{" "}
        {canReadLedger && (
          <Link to="/evidence/ledger?kind=key-event" className="q-link">
            See the keys on the ledger
          </Link>
        )}
      </p>
      {onRevoke !== undefined && (
        <div className="mt-4 border-t border-border pt-3">
          <RevokeButton name={name} onPress={onRevoke} />
        </div>
      )}
    </>
  );
}

function RevokeButton({ name, onPress }: { name: string; onPress: () => void }) {
  usePageCommand(`Revoke ${name}`, onPress);
  return <Button onClick={onPress}>Revoke</Button>;
}

// ---------- enrolment ----------

/** What `quittance vantage` reads (internal/config). */
const enrolSettings = ({ name, token }: Pick<VantageEnrolmentToken, "name" | "token">) => [
  ["QUITTANCE_VANTAGE_SERVER_URL", window.location.origin],
  ["QUITTANCE_VANTAGE_ENROLMENT_TOKEN", token],
  ["QUITTANCE_VANTAGE_STATE_FILE", `./${name}.json`],
  ["QUITTANCE_DNS_RESOLVERS", "1.1.1.1,8.8.8.8"],
] as const;

type EnrolCommand = (created: Pick<VantageEnrolmentToken, "name" | "token">) => string;

/** For sh and those like it, which pass the settings on to the program and keep none. No value needs quotes. */
const posixCommand: EnrolCommand = (created) =>
  [...enrolSettings(created).map(([name, value]) => `${name}=${value}`), "quittance vantage"].join(" \\\n");

/** PowerShell has no such form: it sets them for its window. */
const powerShellCommand: EnrolCommand = (created) =>
  [...enrolSettings(created).map(([name, value]) => `$env:${name} = '${value}'`), "quittance vantage"].join("\n");

/** Whether the address of this page leads every computer to itself. */
const onLoopback = () => /^(localhost|.+\.localhost|127(\.\d+){3}|\[::1\])$/.test(window.location.hostname);

const nameRule = "Use lower case letters, digits and hyphens, at most 63, with a letter or digit at both ends.";

function EnrolDialog({ onClose }: { onClose: () => void }) {
  // Only here: neither the cache of mutations nor anything else that outlives this dialog gets the token.
  const [created, setCreated] = useState<VantageEnrolmentToken | null>(null);
  const create = useMutation({
    mutationFn: async (name: string) => {
      setCreated(await createEnrolmentToken(name));
    },
  });

  if (created !== null) {
    return (
      <OneTimeSecret
        title={`Copy the token for ${created.name} now`}
        description="It is stored as a hash and cannot be shown again. If you lose it, let it run out and create another."
        label="Enrolment token"
        value={created.token}
        confirmation="I have stored the token"
        onDone={onClose}
      >
        <p>
          It enrols one vantage point, once, until <Time value={created.expiresAt} />.
        </p>
        <section className="border-t border-border pt-3">
          <h3 className="q-h4 mb-1.5">On the other machine</h3>
          <p className="mb-2">
            Run one of these there, with the program that this server runs. It keeps running, and makes its own key. If the shell does not find{" "}
            <span className="q-mono">quittance</span>, write the whole path of the program instead.
          </p>
          {onLoopback() && (
            <div className="mb-3">
              <Note>
                <b>{window.location.origin} is this computer only.</b> On another machine write the address at which it reaches this server. If the
                server listens only here, no other machine can.
              </Note>
            </div>
          )}
          <div className="grid gap-3">
            <SecretValue label="Command for a Linux or macOS shell" value={posixCommand(created)} lines />
            <SecretValue label="Command for PowerShell on Windows" value={powerShellCommand(created)} lines />
          </div>
          <ul className="mt-2 list-disc pl-4.5 text-body-s text-text-subtle *:py-0.5">
            <li>The key stays in the file beside it. Whoever has the file is this vantage point, so keep it secret. Later starts need the file and not the token.</li>
            <li>The two name servers belong to Cloudflare and Google, who see which host names are checked. You can write others that answer everybody.</li>
          </ul>
        </section>
      </OneTimeSecret>
    );
  }

  return (
    <Dialog key="form" title="Enrol a vantage point" persistent={create.isPending} onClose={onClose}>
      <Form
        fields={["name"]}
        error={create.error}
        unknownOutcome={["It is not known whether a token was made.", "If one was, nobody has seen it, and it runs out within an hour. Until then its name is taken, so use another one or wait."]}
        errorFields={{
          vantage_name_taken: { field: "name", message: "A vantage point or a token that was not used yet has this name. Choose another." },
        }}
        validate={({ name }) => ({ ...(name !== "" && !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(name) && { name: nameRule }) })}
        onSubmit={({ name }) => {
          create.mutate(name);
        }}
      >
        <TextField
          name="name"
          label="Name"
          hint={`It stands beside everything that the vantage point sees, so name its place or network. ${nameRule}`}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={63}
          required
        />
        <section className="border-t border-border pt-3">
          <h3 className="q-h4 mb-1.5">What will happen</h3>
          <Facts>
            <Fact label="Now">You get a token that enrols one vantage point within an hour</Fact>
            <Fact label="Later">The enrolment becomes an entry on the ledger of every organisation</Fact>
          </Facts>
        </section>
        <Actions>
          <Button type="submit" variant="primary" pending={create.isPending} pendingLabel="Creating…">
            Create the token
          </Button>
          <CancelButton unavailable={create.isPending ? "Wait for the answer. Closing now would lose the token." : undefined} />
        </Actions>
      </Form>
    </Dialog>
  );
}

// ---------- revocation ----------

interface RevokeDialogProps {
  vantage: Vantage;
  quorum: VantageList["quorum"];
  onClose: () => void;
}

function RevokeDialog({ vantage, quorum, onClose }: RevokeDialogProps) {
  const client = useQueryClient();
  const messages = useMessages();
  const key = useVantagesKey();
  const revoke = useMutation({
    mutationFn: () => revokeVantage(vantage.id),
    onSuccess: async () => {
      messages.success({ title: `${vantage.name} was revoked`, detail: "The ledger of every organisation records it." });
      flushSync(onClose);
      // The dialog has given the focus back to a button that is about to disappear.
      returnFocus(null);
      await client.invalidateQueries({ queryKey: key });
    },
  });
  const left = quorumEffect(withoutOne(quorum, vantage));
  return (
    <ConfirmDialog
      title={`Revoke ${vantage.name}?`}
      description={
        <>
          Its key and its access stop working at once and for good. Runs that are under way are concluded without it. What it signed before stays
          valid. <b>Without it:</b> {left.what} {left.effect}
        </>
      }
      action="Revoke the vantage point"
      pendingAction="Revoking…"
      pending={revoke.isPending}
      error={hasCode(revoke.error, "built_in_vantage") ? "The vantage point inside the server cannot be revoked." : revoke.error}
      onConfirm={() => {
        revoke.mutate();
      }}
      onClose={onClose}
    />
  );
}
