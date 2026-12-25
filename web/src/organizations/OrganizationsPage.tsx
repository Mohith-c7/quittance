import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { createOrganization, listOrganizations, type Organization } from "../api/client";
import { useRequestedForm } from "../app/requestedForm";
import { sessionKey, usePermission } from "../session/session";
import { ServerStatus } from "../system/ServerStatus";
import { Button } from "../ui/Button";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Actions, Form, TextField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { useMessages } from "../ui/Messages";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { slugFrom, slugHint } from "./slug";

const listKey = ["data", "installation", "organizations"];

const columns: Column<Organization>[] = [
  { header: "Name", wide: true, record: "title", cell: (o) => <span className="font-medium">{o.name}</span> },
  { header: "Short name", wide: true, record: "line", cell: (o) => <code>{o.slug}</code> },
  { header: "Created", record: "labelled", cell: (o) => <Time value={o.createdAt} /> },
];

export function OrganizationsPage() {
  const list = useList(listKey, listOrganizations);
  const canCreate = usePermission("organization.create");
  // The start page has it for an operator who reads no cases.
  const showsServer = usePermission("case.read");
  const [creating, setCreating] = useState(false);
  const messages = useMessages();
  const startCreating = () => {
    setCreating(true);
  };
  useRequestedForm(() => {
    if (canCreate) startCreating();
  });
  return (
    <>
      <PageHeader
        title="Organisations"
        description="Every organisation of this installation. As an operator you can list and create them, but you see the data only of those you are a member of."
        actions={
          canCreate && (
            <Button variant="primary" onClick={startCreating}>
              Create an organisation
            </Button>
          )
        }
      />
      <div>
        <List
          nouns={["organisation", "organisations"]}
          list={list}
          columns={columns}
          rowKey={(o) => o.id}
          empty={
            <EmptyState title="There are no organisations">
              Each organisation has its own people, keys and audit log, which no other can see.
            </EmptyState>
          }
        />
      </div>
      {showsServer && (
        <div className="mt-8 max-w-form">
          <ServerStatus />
        </div>
      )}
      {creating && (
        <CreateDialog
          onCreated={(o) => {
            messages.success({
              title: `${o.name} has been created`,
              detail: "You are its admin. Switch to it in the bar at the top.",
            });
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
        <Actions>
          <Button type="submit" variant="primary" pending={create.isPending} pendingLabel="Creating…">
            Create the organisation
          </Button>
          <CancelButton />
        </Actions>
      </Form>
    </Dialog>
  );
}
