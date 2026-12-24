import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { createOrganization, listOrganizations, type Organization } from "../api/client";
import { sessionKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { Dialog, DialogActions } from "../ui/Dialog";
import { Form, TextField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { slugFrom, slugHint } from "./slug";

const listKey = ["data", "installation", "organizations"];

const columns: Column<Organization>[] = [
  { header: "Name", cell: (o) => <span className="font-medium">{o.name}</span> },
  { header: "Short name", cell: (o) => <code className="text-xs">{o.slug}</code> },
  { header: "Created", cell: (o) => <Time value={o.createdAt} /> },
];

export function OrganizationsPage() {
  const query = useList(listKey, listOrganizations);
  const canCreate = usePermission("organization.create");
  const [creating, setCreating] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  return (
    <>
      <PageHeader
        title="Organisations"
        description="All organisations of this installation. Being an operator gives no access to their data."
        actions={
          canCreate && (
            <Button
              variant="primary"
              onClick={() => {
                setMessage(null);
                setCreating(true);
              }}
            >
              Create organisation
            </Button>
          )
        }
      />
      <div className="grid gap-3">
        {message !== null && <Notice tone="success">{message}</Notice>}
        <List
          noun="organisations"
          query={query}
          columns={columns}
          rowKey={(o) => o.id}
          empty={<EmptyState title="There are no organisations." />}
        />
      </div>
      {creating && (
        <CreateDialog
          onCreated={(o) => {
            setMessage(`${o.name} has been created. You are its admin and can switch to it.`);
          }}
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
    </>
  );
}

function CreateDialog({ onCreated, onClose }: { onCreated: (o: Organization) => void; onClose: () => void }) {
  const client = useQueryClient();
  const [slug, setSlug] = useState({ value: "", edited: false });
  const create = useMutation({
    mutationFn: createOrganization,
    onSuccess: async (created) => {
      onCreated(created);
      onClose();
      await Promise.all([
        client.invalidateQueries({ queryKey: listKey }),
        // The session lists the organisations one can switch to.
        client.invalidateQueries({ queryKey: sessionKey }),
      ]);
    },
  });
  return (
    <Dialog title="Create an organisation" description="You become its first admin." onClose={onClose}>
      <Form
        fields={["name", "slug"]}
        error={create.error}
        errorFields={{ slug_taken: { field: "slug", message: "Another organisation has this short name." } }}
        onSubmit={(values) => {
          create.mutate(values);
        }}
      >
        <TextField
          name="name"
          label="Name"
          autoComplete="off"
          required
          onChange={(event) => {
            if (!slug.edited) setSlug({ value: slugFrom(event.currentTarget.value), edited: false });
          }}
        />
        <TextField
          name="slug"
          label="Short name"
          hint={slugHint}
          autoComplete="off"
          spellCheck={false}
          required
          value={slug.value}
          onChange={(event) => {
            setSlug({ value: event.currentTarget.value, edited: true });
          }}
        />
        <DialogActions>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" pending={create.isPending}>
            {create.isPending ? "Creating…" : "Create"}
          </Button>
        </DialogActions>
      </Form>
    </Dialog>
  );
}
