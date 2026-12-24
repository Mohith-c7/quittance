import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { listMembers, updateMember, type Member, type Role, type UpdateMemberRequest } from "../api/client";
import { roleLabels, roleOptions } from "../session/roles";
import { useOrganizationKey, usePermission, useSession } from "../session/session";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { Dialog, DialogActions } from "../ui/Dialog";
import { Form, SelectField } from "../ui/Form";
import { List, useList } from "../ui/List";
import { Menu, MenuItem } from "../ui/Menu";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { AddMemberDialog } from "./AddMemberDialog";

type OpenDialog = { kind: "add" } | { kind: "role" | "disable" | "enable"; member: Member };

export function MembersPage() {
  const query = useList(useOrganizationKey("members"), listMembers);
  const canManage = usePermission("member.manage");
  const { user } = useSession();
  const [dialog, setDialog] = useState<OpenDialog | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const close = () => {
    setDialog(null);
  };
  const open = (next: OpenDialog) => {
    setMessage(null);
    setDialog(next);
  };

  const columns: Column<Member>[] = [
    {
      header: "Name",
      cell: (m) => (
        <span className="font-medium">
          {m.displayName}
          {m.userId === user.id && <span className="font-normal text-slate-600"> (you)</span>}
        </span>
      ),
    },
    { header: "Email address", cell: (m) => m.email },
    { header: "Role", cell: (m) => roleLabels[m.role] },
    {
      header: "Status",
      cell: (m) =>
        m.disabledAt === undefined ? <Badge tone="positive">Active</Badge> : <Badge tone="negative">Disabled</Badge>,
    },
    { header: "Added", cell: (m) => <Time value={m.createdAt} /> },
  ];
  if (canManage) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      cell: (member) => (
        <div className="lg:text-right">
          <Menu trigger={<Button aria-label={`Actions for ${member.displayName}`}>Actions</Button>}>
            <MenuItem
              onSelect={() => {
                open({ kind: "role", member });
              }}
            >
              Change role…
            </MenuItem>
            <MenuItem
              onSelect={() => {
                open({ kind: member.disabledAt === undefined ? "disable" : "enable", member });
              }}
            >
              {member.disabledAt === undefined ? "Disable…" : "Enable…"}
            </MenuItem>
          </Menu>
        </div>
      ),
    });
  }

  return (
    <>
      <PageHeader
        title="Members"
        description="People who can sign in to this organisation, and their roles."
        actions={
          canManage && (
            <Button
              variant="primary"
              onClick={() => {
                open({ kind: "add" });
              }}
            >
              Add member
            </Button>
          )
        }
      />
      <div className="grid gap-3">
        {message !== null && <Notice tone="success">{message}</Notice>}
        <List
          noun="members"
          query={query}
          columns={columns}
          rowKey={(m) => m.userId}
          empty={<EmptyState title="This organisation has no members." />}
        />
      </div>
      {dialog?.kind === "add" && (
        <AddMemberDialog
          onAdded={(m) => {
            setMessage(`${m.displayName} has been added as ${roleLabels[m.role]}.`);
          }}
          onClose={close}
        />
      )}
      {dialog?.kind === "role" && (
        <ChangeRoleDialog member={dialog.member} onDone={setMessage} onClose={close} />
      )}
      {(dialog?.kind === "disable" || dialog?.kind === "enable") && (
        <DisableDialog
          member={dialog.member}
          disable={dialog.kind === "disable"}
          onDone={setMessage}
          onClose={close}
        />
      )}
    </>
  );
}

/** A person who has created a key may know its secret, so whoever takes away their access must learn of it. */
function keysThatRemain({ activeApiKeys: n }: Member): string {
  if (n === 0) return "";
  return n === 1
    ? " 1 API key that they created keeps working until you revoke it on the page “API keys”."
    : ` ${String(n)} API keys that they created keep working until you revoke them on the page “API keys”.`;
}

interface MemberDialogProps {
  member: Member;
  onDone: (message: string) => void;
  onClose: () => void;
}

function useUpdateMember({ member, onClose }: MemberDialogProps, onSuccess: (updated: Member) => void) {
  const client = useQueryClient();
  const listKey = useOrganizationKey("members");
  return useMutation({
    mutationFn: (change: UpdateMemberRequest) => updateMember(member.userId, change),
    onSuccess: async (updated) => {
      onSuccess(updated);
      onClose();
      await client.invalidateQueries({ queryKey: listKey });
    },
  });
}

function ChangeRoleDialog(props: MemberDialogProps) {
  const { member, onDone, onClose } = props;
  const update = useUpdateMember(props, (m) => {
    onDone(`${m.displayName} now has the role ${roleLabels[m.role]}.${keysThatRemain(m)}`);
  });
  return (
    <Dialog
      title={`Change the role of ${member.displayName}`}
      description={`A new role ends their sessions in this organisation, so they must sign in again.${keysThatRemain(member)}`}
      onClose={onClose}
    >
      <Form
        fields={["role"]}
        error={update.error}
        errorFields={{ last_admin: { field: "role" } }}
        onSubmit={({ role }) => {
          // The options of the select are roles.
          update.mutate({ role: role as Role });
        }}
      >
        <SelectField name="role" label="Role" options={roleOptions} defaultValue={member.role} />
        <DialogActions>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="primary" pending={update.isPending}>
            {update.isPending ? "Changing…" : "Change role"}
          </Button>
        </DialogActions>
      </Form>
    </Dialog>
  );
}

function DisableDialog(props: MemberDialogProps & { disable: boolean }) {
  const { member, disable, onDone, onClose } = props;
  const update = useUpdateMember(props, (m) => {
    onDone(`${m.displayName} has been ${disable ? `disabled.${keysThatRemain(m)}` : "enabled."}`);
  });
  return (
    <ConfirmDialog
      title={`${disable ? "Disable" : "Enable"} ${member.displayName}?`}
      description={
        disable
          ? `Their sessions in this organisation end, and they lose access to it. They keep access to other organisations.${keysThatRemain(member)}`
          : "They can sign in to this organisation again, with the role they had."
      }
      action={disable ? "Disable" : "Enable"}
      danger={disable}
      pending={update.isPending}
      error={update.error}
      onConfirm={() => {
        update.mutate({ disabled: disable });
      }}
      onClose={onClose}
    />
  );
}
