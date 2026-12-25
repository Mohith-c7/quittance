import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { flushSync } from "react-dom";

import { createApiKey, listApiKeys, revokeApiKey, type ApiKey, type CreateApiKeyRequest, type Role } from "../api/client";
import { AddIcon } from "../app/navigationIcons";
import { useRequestedForm } from "../app/requestedForm";
import { keyRights, roleLabels, roleOptions } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Email } from "../ui/Email";
import { Actions, ChoiceField, Form, TextField } from "../ui/Form";
import { KeyIcon, LockIcon } from "../ui/icons";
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
          <span className="q-strong">{k.name}</span>
          <span className="q-text-s q-subtlest hidden md:max-xl:block">
            Begins with <span className="q-mono q-nowrap">{k.prefix}</span>
          </span>
          <span className="q-text-s q-subtlest hidden md:max-lg:block">
            by <Email>{k.createdBy.email}</Email>
          </span>
        </>
      ),
    },
    // Finds the entry of a key that turned up where it should not be. The server stores it in clear and nothing else.
    { header: "Begins with", from: "xl", record: "labelled", cell: (k) => <span className="q-mono q-nowrap">{k.prefix}</span> },
    { header: "Role", record: "fact", cell: (k) => roleLabels[k.role] },
    {
      header: "State",
      record: "fact",
      cell: (k) => (
        <span className={`q-lozenge ${k.revokedAt === undefined ? "q-tone-success" : "q-tone-neutral"}`}>
          {k.revokedAt === undefined ? "Active" : "Revoked"}
        </span>
      ),
    },
    {
      header: "Created by",
      wide: true,
      from: "lg",
      record: "line",
      cell: (k) => (
        <>
          <span className="q-subtle md:hidden">by </span>
          <Email>{k.createdBy.email}</Email>
        </>
      ),
    },
    { header: "Created", record: "labelled", cell: (k) => <Time value={k.createdAt} /> },
    { header: "Last used", record: "labelled", cell: (k) => (k.lastUsedAt === undefined ? <span className="q-subtlest">Never</span> : <Time value={k.lastUsedAt} />) },
  ];
  if (canManage) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      record: "end",
      cell: (key) =>
        key.revokedAt === undefined && (
          <div className="q-cell q-cell--end">
            <Button
              size="small"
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
    <div className="q-page">
      <PageHeader
        title="API keys"
        description="A key lets a program use the API of this organisation. Create one for each program, so that you can revoke it without stopping the others."
        actions={
          canManage && (
            <Button variant="primary" onClick={startCreating}>
              <AddIcon />
              Create an API key
            </Button>
          )
        }
      />
      <div className="q-message q-tone-info">
        <LockIcon />
        <div className="q-message__body">
          <h2 className="q-message__title">A key can never approve an action, accept a risk or attest a closure</h2>
          <p>Those need a signed-in person. A key also never manages people or other keys, whatever its role.</p>
        </div>
      </div>
      <div className="q-card">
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
    </div>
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
