import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { createApiKey, listApiKeys, revokeApiKey, type ApiKey, type Role } from "../api/client";
import { roleLabels, roleOptions } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { Dialog, DialogActions } from "../ui/Dialog";
import { Form, SelectField, TextField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { Secret } from "../ui/Secret";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";

export function ApiKeysPage() {
  const query = useList(useOrganizationKey("api-keys"), listApiKeys);
  const canManage = usePermission("api_key.manage");
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  const columns: Column<ApiKey>[] = [
    { header: "Name", cell: (k) => <span className="font-medium">{k.name}</span> },
    { header: "Begins with", cell: (k) => <code className="text-xs">{k.prefix}…</code> },
    { header: "Role", cell: (k) => roleLabels[k.role] },
    {
      header: "Status",
      cell: (k) =>
        k.revokedAt === undefined ? <Badge tone="positive">Active</Badge> : <Badge tone="negative">Revoked</Badge>,
    },
    { header: "Created by", cell: (k) => k.createdBy.email },
    { header: "Created", cell: (k) => <Time value={k.createdAt} /> },
    { header: "Last used", cell: (k) => (k.lastUsedAt === undefined ? "Never" : <Time value={k.lastUsedAt} />) },
  ];
  if (canManage) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      cell: (key) =>
        key.revokedAt === undefined && (
          <div className="lg:text-right">
            <Button
              aria-label={`Revoke ${key.name}`}
              onClick={() => {
                setMessage(null);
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
        description="Keys let programs use the API in this organisation. Actions that need a person's decision are never open to them."
        actions={
          canManage && (
            <Button
              variant="primary"
              onClick={() => {
                setMessage(null);
                setCreating(true);
              }}
            >
              Create API key
            </Button>
          )
        }
      />
      <div className="grid gap-3">
        {message !== null && <Notice tone="success">{message}</Notice>}
        <List
          noun="API keys"
          query={query}
          columns={columns}
          rowKey={(k) => k.id}
          empty={<EmptyState title="There are no API keys yet." />}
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
            setMessage(`The key ${revoking.name} has been revoked.`);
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
  const create = useMutation({
    mutationFn: createApiKey,
    onSuccess: () => client.invalidateQueries({ queryKey: listKey }),
  });

  if (create.data !== undefined) {
    const { apiKey, secret } = create.data;
    return (
      <Dialog
        key="created"
        persistent
        title={`The key ${apiKey.name} has been created`}
        description="Store the secret now. It is shown only this once and cannot be recovered."
        onClose={onClose}
      >
        <Secret label="Secret" value={secret} />
        <DialogActions>
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        </DialogActions>
      </Dialog>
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
        <TextField name="name" label="Name" hint="What the key is for." autoComplete="off" required />
        <SelectField name="role" label="Role" options={roleOptions} hint="Choose the lowest role that is enough." />
        <DialogActions>
          {/* Closing while the key is being created would lose its secret. */}
          <Button disabled={create.isPending} onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" pending={create.isPending}>
            {create.isPending ? "Creating…" : "Create"}
          </Button>
        </DialogActions>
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
    onSuccess: async () => {
      onRevoked();
      onClose();
      await client.invalidateQueries({ queryKey: listKey });
    },
  });
  return (
    <ConfirmDialog
      title={`Revoke the key ${apiKey.name}?`}
      description="Programs that use it lose access at once. This cannot be undone."
      action="Revoke"
      danger
      pending={revoke.isPending}
      error={revoke.error}
      onConfirm={() => {
        revoke.mutate();
      }}
      onClose={onClose}
    />
  );
}
