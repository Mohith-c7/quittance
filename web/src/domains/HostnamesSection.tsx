import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";

import { addHostname, listHostnames, removeHostname, type Domain, type Hostname } from "../api/assets";
import { hasCode, isOutcomeUnknown } from "../api/errors";
import { AddIcon } from "../app/navigationIcons";
import { usePageCommand } from "../app/pageCommands";
import { actorName } from "../cases/words";
import { usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Actions, Form, TextField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { useMessages } from "../ui/Messages";
import { returnFocus } from "../ui/modal";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { useDomainKey, useDomainsKey } from "./data";
import { casesText } from "./words";

/** The host names under a domain. They share its proof. */
export function HostnamesSection({ domain }: { domain: Domain }) {
  const canManage = usePermission("domain.manage");
  const canReadCases = usePermission("case.read");
  const list = useList(useDomainKey(domain.id, "hostnames"), (cursor, signal) => listHostnames(domain.id, cursor, signal));
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Hostname | null>(null);
  const start = () => {
    setAdding(true);
  };

  const columns: Column<Hostname>[] = [
    { header: "Host name", record: "title", wide: true, cell: ({ name }) => <span className="q-strong">{name}</span> },
    {
      header: "Added by",
      record: "line",
      cell: ({ origin, addedBy }) => (origin === "finding" ? `A finding of ${actorName(addedBy)}` : actorName(addedBy)),
    },
    {
      header: "Open cases",
      record: "labelled",
      cell: ({ name, openCases }) =>
        openCases === 0 ? (
          <span className="q-subtlest">None</span>
        ) : canReadCases ? (
          <Link
            to={`/cases?domain=${domain.id}`}
            state={{ text: name }}
            className="q-link q-link--alone max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center"
          >
            {casesText(openCases)} <span className="sr-only">on {name}</span>
          </Link>
        ) : (
          casesText(openCases)
        ),
    },
    {
      header: "Last check",
      record: "labelled",
      cell: ({ lastCheckedAt }) => (lastCheckedAt === undefined ? <span className="q-subtlest">Not run</span> : <Time value={lastCheckedAt} />),
    },
  ];
  if (canManage) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      record: "end",
      cell: (hostname) => (
        <div className="text-right max-md:-my-3 max-md:-mr-2">
          <Button
            variant="quiet"
            size="small"
            aria-label={`Remove ${hostname.name}`}
            onClick={() => {
              setRemoving(hostname);
            }}
          >
            Remove
          </Button>
        </div>
      ),
    });
  }

  return (
    <Card title="Host names" flush actions={canManage && <AddButton onPress={start} />}>
      <List
        nouns={["host name", "host names"]}
        list={list}
        columns={columns}
        rowKey={({ id }) => id}
        empty={
          <EmptyState title="No host names yet">
            A finding adds the host name that it is about.{canManage && " You can also add one by hand."}
          </EmptyState>
        }
      />
      {adding && (
        <AddDialog
          domain={domain}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
      {removing !== null && (
        <RemoveDialog
          domain={domain}
          hostname={removing}
          onClose={() => {
            setRemoving(null);
          }}
        />
      )}
    </Card>
  );
}

function AddButton({ onPress }: { onPress: () => void }) {
  usePageCommand("Add a host name", onPress);
  return (
    <Button size="small" onClick={onPress}>
      <AddIcon />
      Add a host name
    </Button>
  );
}

/** The lists change, and so do the numbers of the domain. */
function useRefreshHostnames(domainId: string) {
  const client = useQueryClient();
  const domainKey = useDomainKey(domainId);
  const domainsKey = useDomainsKey();
  return () => {
    void client.invalidateQueries({ queryKey: domainKey });
    void client.invalidateQueries({ queryKey: domainsKey });
  };
}

/** The name as the server compares it, or undefined for one in another script, which only the server can convert. */
function plainName(text: string): string | undefined {
  const name = text.trim().toLowerCase().replace(/\.$/, "");
  return /^[a-z0-9._-]*$/.test(name) ? name : undefined;
}

function AddDialog({ domain, onClose }: { domain: Domain; onClose: () => void }) {
  const messages = useMessages();
  const refresh = useRefreshHostnames(domain.id);
  const add = useMutation({
    mutationFn: (name: string) => addHostname(domain.id, name),
    onSuccess: ({ name }) => {
      messages.success({ title: `${name} was added` });
      refresh();
      onClose();
    },
    onError: (error) => {
      if (isOutcomeUnknown(error)) refresh();
    },
  });
  return (
    <Dialog title={`Add a host name to ${domain.name}`} persistent={add.isPending} onClose={onClose}>
      <Form
        fields={["name"]}
        error={add.error}
        unknownOutcome={["It is not known whether the host name was added.", "Look for it in the list before you add it again."]}
        errorFields={{
          hostname_exists: { field: "name", message: "This host name is in the list already." },
        }}
        validate={({ name }) => {
          const plain = plainName(name);
          return {
            ...(plain !== undefined &&
              plain !== "" &&
              plain !== domain.name &&
              !plain.endsWith(`.${domain.name}`) && {
                name: `Write ${domain.name} itself or a name that ends in .${domain.name}. The proof covers no other name, so another domain has to be added and proven first.`,
              }),
          };
        }}
        onSubmit={({ name }) => {
          add.mutate(name);
        }}
      >
        <TextField
          name="name"
          label="Host name"
          hint={`${domain.name} itself, or a name under it such as www.${domain.name}.`}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={1000}
          required
        />
        <p className="text-text-subtle">Adding a name starts no check. Checks belong to cases, and a finding opens one.</p>
        <Actions>
          <Button type="submit" variant="primary" pending={add.isPending} pendingLabel="Adding…">
            Add the host name
          </Button>
          <CancelButton unavailable={add.isPending ? "Wait for the answer." : undefined} />
        </Actions>
      </Form>
    </Dialog>
  );
}

function RemoveDialog({ domain, hostname, onClose }: { domain: Domain; hostname: Hostname; onClose: () => void }) {
  const messages = useMessages();
  const refresh = useRefreshHostnames(domain.id);
  const remove = useMutation({
    mutationFn: () => removeHostname(domain.id, hostname.id),
    onSuccess: () => {
      messages.success({ title: `${hostname.name} was removed` });
      flushSync(onClose);
      // The dialog has given the focus back to a button that is about to disappear.
      returnFocus(null);
      refresh();
    },
  });
  return (
    <ConfirmDialog
      title={`Remove ${hostname.name}?`}
      description="The name leaves this list. A finding about it adds it again."
      action="Remove the host name"
      pendingAction="Removing…"
      pending={remove.isPending}
      error={hasCode(remove.error, "hostname_in_use") ? "A case is about this host name, so it has to stay. This also holds for a case that is closed." : remove.error}
      onConfirm={() => {
        remove.mutate();
      }}
      onClose={onClose}
    />
  );
}
