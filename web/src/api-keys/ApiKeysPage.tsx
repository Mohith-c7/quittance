import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { flushSync } from "react-dom";

import { createApiKey, listApiKeys, revokeApiKey, type ApiKey, type CreateApiKeyRequest, type Role } from "../api/client";
import { useRequestedForm } from "../app/requestedForm";
import { keyRights, roleLabels, roleOptions } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Email } from "../ui/Email";
import { Actions, ChoiceField, Form, TextField } from "../ui/Form";
import { KeyIcon } from "../ui/icons";
import { List, useList } from "../ui/List";
import { useMessages } from "../ui/Messages";
import { returnFocus } from "../ui/modal";
import { OneTimeSecret } from "../ui/OneTimeSecret";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";

export function ApiKeysPage() {
  const list = useList(useOrganizationKey("api-keys"), listApiKeys);
  const canManage = usePermission("api_key.manage");
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const messages = useMessages();
  const startCreating = () => {
    setCreating(true);
  };
  useRequestedForm(() => {
    if (canManage) startCreating();
  });

  const columns: Column<ApiKey>[] = [
    {
      header: "Name",
      wide: true,
      record: "title",
      cell: (k) => (
        <>
          <span className="font-medium">{k.name}</span>
          <span className="hidden text-small text-ink-2 md:max-xl:block">
            Begins with <span className="data whitespace-nowrap">{k.prefix}</span>
          </span>
          <span className="hidden text-small text-ink-2 md:max-lg:block">
            by <Email>{k.createdBy.email}</Email>
          </span>
        </>
      ),
    },
    // Finds the entry of a key that turned up where it should not be. The server stores it in clear and nothing else.
    { header: "Begins with", from: "xl", record: "labelled", cell: (k) => <span className="data whitespace-nowrap">{k.prefix}</span> },
    { header: "Role", record: "fact", cell: (k) => roleLabels[k.role] },
    {
      header: "State",
      record: "fact",
      cell: (k) => (k.revokedAt === undefined ? "Active" : <Badge>Revoked</Badge>),
    },
    {
      header: "Created by",
      wide: true,
      from: "lg",
      record: "line",
      cell: (k) => (
        <>
          <span className="text-ink-2 md:hidden">by </span>
          <Email>{k.createdBy.email}</Email>
        </>
      ),
    },
    { header: "Created", record: "labelled", cell: (k) => <Time value={k.createdAt} /> },
    { header: "Last used", record: "labelled", cell: (k) => (k.lastUsedAt === undefined ? "Never" : <Time value={k.lastUsedAt} />) },
  ];
  if (canManage) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      record: "end",
      cell: (key) =>
        key.revokedAt === undefined && (
          <div className="text-right max-md:-my-3 max-md:-mr-2">
            <Button
              variant="quiet"
              aria-label={`Revoke ${key.name}`}
              onClick={() => {
                setRevoking(key);
              }}
            >
              Revoke
            </Button>
          </div>
        ),
    });
  }

  return (
    <>
      <PageHeader
        title="API keys"
        description="A key lets a program use the API of this organisation. It can never approve an action, accept a risk or attest a closure: those need a signed-in person."
        actions={
          canManage && (
            <Button variant="primary" onClick={startCreating}>
              Create an API key
            </Button>
          )
        }
      />
      <div>
        <List
          nouns={["API key", "API keys"]}
          list={list}
          columns={columns}
          rowKey={(k) => k.id}
          empty={
            <EmptyState
              Icon={KeyIcon}
              title="No API keys yet"
              actions={canManage && <Button onClick={startCreating}>Create the first key</Button>}
            >
              Create one for each program that uses the API, so that you can revoke it without stopping the others.
            </EmptyState>
          }
        />
      </div>
      {creating && (
        <CreateDialog
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
      {revoking !== null && (
        <RevokeDialog
          apiKey={revoking}
          onRevoked={() => {
            messages.success({ title: `The key ${revoking.name} has been revoked` });
          }}
          onClose={() => {
            setRevoking(null);
          }}
        />
      )}
    </>
  );
}

function CreateDialog({ onClose }: { onClose: () => void }) {
  const client = useQueryClient();
  const listKey = useOrganizationKey("api-keys");
  // Only here: neither the cache of mutations nor anything else that outlives this dialog gets the secret.
  const [created, setCreated] = useState<{ name: string; secret: string } | null>(null);
  const create = useMutation({
    mutationFn: async (request: CreateApiKeyRequest) => {
      const { apiKey, secret } = await createApiKey(request);
      setCreated({ name: apiKey.name, secret });
    },
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: listKey });
    },
  });

  if (created !== null) {
    return (
      <OneTimeSecret
        title={`Copy the key ${created.name} now`}
        description="It is stored as a hash and cannot be shown again. If you lose it, revoke it and create another."
        label="API key"
        value={created.secret}
        confirmation="I have stored the key"
        onDone={onClose}
      />
    );
  }

  return (
    <Dialog key="form" title="Create an API key" persistent={create.isPending} onClose={onClose}>
      <Form
        fields={["name", "role"]}
        error={create.error}
        onSubmit={({ name, role }) => {
          // The options of the select are roles.
          create.mutate({ name, role: role as Role });
        }}
      >
        <TextField name="name" label="Name" hint="What the key is for, such as the program that uses it." autoComplete="off" required />
        <ChoiceField
          name="role"
          label="Role"
          hint="Choose the lowest role that is enough. A key never manages people or other keys."
          options={roleOptions(keyRights)}
          defaultValue="viewer"
        />
        <Actions>
          <Button type="submit" variant="primary" pending={create.isPending} pendingLabel="Creating…">
            Create the key
          </Button>
          <CancelButton
            unavailable={create.isPending ? "Wait for the answer. Closing now would lose the secret." : undefined}
          />
        </Actions>
      </Form>
    </Dialog>
  );
}

interface RevokeDialogProps {
  apiKey: ApiKey;
  onRevoked: () => void;
  onClose: () => void;
}

function RevokeDialog({ apiKey, onRevoked, onClose }: RevokeDialogProps) {
  const client = useQueryClient();
  const listKey = useOrganizationKey("api-keys");
  const revoke = useMutation({
    mutationFn: () => revokeApiKey(apiKey.id),
    onSuccess: () => {
      onRevoked();
      flushSync(onClose);
      // The dialog has given the focus back to a button that is about to disappear.
      returnFocus(null);
      void client.invalidateQueries({ queryKey: listKey });
    },
    // The list shows whether the key still works: the server may have revoked it without the answer arriving. The
    // failure is shown at once and does not wait for the list, so the promise is not returned.
    onError: () => {
      void client.invalidateQueries({ queryKey: listKey });
    },
  });
  return (
    <ConfirmDialog
      title={`Revoke the key ${apiKey.name}?`}
      description="Programs that use it lose access at once. This cannot be undone. The key stays in the list as revoked."
      action="Revoke the key"
      pendingAction="Revoking…"
      pending={revoke.isPending}
      error={revoke.error}
      onConfirm={() => {
        revoke.mutate();
      }}
      onClose={onClose}
    />
  );
}
