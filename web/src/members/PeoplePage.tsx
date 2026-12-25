import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";

import { listMembers, updateMember, type Member, type Role, type UpdateMemberRequest } from "../api/client";
import { hasCode } from "../api/errors";
import { AddIcon } from "../app/navigationIcons";
import { useRequestedForm } from "../app/requestedForm";
import { roleLabels, roleOptions, roleRights } from "../session/roles";
import { useOrganizationKey, usePermission, useSession } from "../session/session";
import { Avatar } from "../ui/Avatar";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { ConfirmDialog } from "../ui/ConfirmDialog";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Actions, ChoiceField, Form } from "../ui/Form";
import { Email } from "../ui/Email";
import { DownIcon, PersonIcon } from "../ui/icons";
import { List, useList } from "../ui/List";
import { Menu, MenuItem } from "../ui/Menu";
import { useMessages } from "../ui/Messages";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { EmptyState } from "../ui/States";
import type { Column } from "../ui/Table";
import { Time } from "../ui/Time";
import { AddMemberDialog } from "./AddMemberDialog";

type OpenDialog = { kind: "add" } | { kind: "role" | "disable" | "enable"; member: Member };

export function PeoplePage() {
  const list = useList(useOrganizationKey("members"), listMembers);
  const canManage = usePermission("member.manage");
  const { user, activeOrganization } = useSession();
  const [dialog, setDialog] = useState<OpenDialog | null>(null);
  const messages = useMessages();
  // What the person may have to act on later stays in the page. Anything else is a message that leaves.
  const [remaining, setRemaining] = useState<string | null>(null);
  const report = (title: string, keys: string) => {
    if (keys === "") messages.success({ title });
    else setRemaining(`${title}.${keys}`);
  };
  const close = () => {
    setDialog(null);
  };
  const open = (next: OpenDialog) => {
    setRemaining(null);
    setDialog(next);
  };

  useRequestedForm(() => {
    if (canManage) open({ kind: "add" });
  });

  const columns: Column<Member>[] = [
    {
      header: "Name",
      wide: true,
      record: "title",
      cell: (m) => (
        <div className="q-cell">
          <Avatar name={m.displayName} />
          <div className="q-cell q-cell--stack">
            <span>
              <span className="q-strong">{m.displayName}</span>
              {m.userId === user.id && <span className="q-subtle"> (you)</span>}
            </span>
            <span className="q-text-s q-subtlest">
              <Email>{m.email}</Email>
            </span>
          </div>
        </div>
      ),
    },
    { header: "Role", record: "fact", cell: (m) => roleLabels[m.role] },
    {
      header: "State",
      record: "fact",
      cell: (m) => (
        <span className={`q-lozenge ${m.disabledAt === undefined ? "q-tone-success" : "q-tone-neutral"}`}>
          {m.disabledAt === undefined ? "Active" : "Disabled"}
        </span>
      ),
    },
    { header: "Added", record: "labelled", cell: (m) => <Time value={m.createdAt} /> },
  ];
  if (canManage) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      record: "end",
      cell: (member) => (
        <div className="q-cell q-cell--end">
          <Menu
            button={{ variant: "quiet", "aria-label": `Actions for ${member.displayName}` }}
            trigger={
              <>
                Actions
                <DownIcon />
              </>
            }
          >
            <MenuItem
              text="Change role…"
              onSelect={() => {
                open({ kind: "role", member });
              }}
            />
            <MenuItem
              text={member.disabledAt === undefined ? "Disable…" : "Enable…"}
              onSelect={() => {
                open({ kind: member.disabledAt === undefined ? "disable" : "enable", member });
              }}
            />
          </Menu>
        </div>
      ),
    });
  }

  return (
    <div className="q-page">
      <PageHeader
        title="People"
        description="Everyone who can sign in to this organisation, and what they may do."
        actions={
          canManage && (
            <Button
              variant="primary"
              onClick={() => {
                open({ kind: "add" });
              }}
            >
              <AddIcon />
              Add a person
            </Button>
          )
        }
      />
      {remaining !== null && <Notice tone="info">{remaining}</Notice>}
      <div className="q-cols">
        <div className="q-cols__main">
          <Card title={`People in ${activeOrganization?.name ?? "this organisation"}`} flush>
            <List
              nouns={["person", "people"]}
              list={list}
              columns={columns}
              rowKey={(m) => m.userId}
              empty={
                <EmptyState Icon={PersonIcon} title="Nobody is here yet">
                  Everyone who can sign in to this organisation will be listed here with their role.
                </EmptyState>
              }
            />
          </Card>
          {canManage && (
            <div className="q-message">
              <div className="q-message__body">
                <h2 className="q-message__title">Changing a role ends sessions</h2>
                <p>The person is signed out of this organisation at once and signs in again with the new role.</p>
                <p>
                  API keys that a person created keep working until you revoke them on the page{" "}
                  <Link to="/api-keys">API keys</Link>
                  .
                </p>
              </div>
            </div>
          )}
        </div>
        <div className="q-cols__side">
          <Roles />
        </div>
      </div>
      {dialog?.kind === "add" && (
        <AddMemberDialog
          onAdded={(m) => {
            messages.success({ title: `${m.displayName} has been added as ${roleLabels[m.role]}` });
          }}
          onClose={close}
        />
      )}
      {dialog?.kind === "role" && (
        <ChangeRoleDialog member={dialog.member} onDone={report} onClose={close} />
      )}
      {(dialog?.kind === "disable" || dialog?.kind === "enable") && (
        <DisableDialog
          member={dialog.member}
          disable={dialog.kind === "disable"}
          onDone={report}
          onClose={close}
        />
      )}
    </div>
  );
}

function Roles() {
  return (
    <Card
      title="What each role may do"
      foot={<p>An operator also creates organisations on this installation. That is separate from the role.</p>}
    >
      <dl className="q-stack gap-4">
        {roleOptions(roleRights).map(({ value, label, description }) => (
          <div key={value} className="q-stack gap-1">
            <dt className="q-strong">{label}</dt>
            <dd className="q-subtle">{description}</dd>
          </div>
        ))}
      </dl>
    </Card>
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
  /** Gets what was done, and which keys remain. */
  onDone: (title: string, keys: string) => void;
  onClose: () => void;
}

/** Why the server refuses to take the role or the access of the last admin, and what to do about it. */
function useLastAdminReason({ displayName }: Member): string {
  const organization = useSession().activeOrganization?.name ?? "the organisation";
  return `${displayName} is the last active admin of ${organization}, and somebody must be able to manage it. Make another person an admin first.`;
}

function useUpdateMember({ member, onClose }: MemberDialogProps, onSuccess: (updated: Member) => void) {
  const client = useQueryClient();
  const listKey = useOrganizationKey("members");
  return useMutation({
    mutationFn: (change: UpdateMemberRequest) => updateMember(member.userId, change),
    onSuccess: (updated) => {
      onSuccess(updated);
      onClose();
      void client.invalidateQueries({ queryKey: listKey });
    },
    // The server may have done it without the answer arriving, or somebody else has changed the person. The failure is
    // shown at once and does not wait for the list, so the promise is not returned.
    onError: () => {
      void client.invalidateQueries({ queryKey: listKey });
    },
  });
}

function ChangeRoleDialog(props: MemberDialogProps) {
  const { member, onDone, onClose } = props;
  const lastAdmin = useLastAdminReason(member);
  const [chosen, setChosen] = useState<string>(member.role);
  const update = useUpdateMember(props, (m) => {
    onDone(`${m.displayName} now has the role ${roleLabels[m.role]}`, keysThatRemain(m));
  });
  return (
    <Dialog
      title={`Change the role of ${member.displayName}`}
      description={`Their sessions in this organisation end now, and they sign in again with the new role.${keysThatRemain(member)}`}
      persistent={update.isPending}
      onClose={onClose}
    >
      <Form
        fields={["role"]}
        error={update.error}
        errorFields={{ last_admin: { field: "role", message: lastAdmin } }}
        onSubmit={({ role }) => {
          // The options of the select are roles.
          update.mutate({ role: role as Role });
        }}
      >
        <ChoiceField name="role" label="Role" options={roleOptions(roleRights)} defaultValue={member.role} onChange={setChosen} />
        <Actions>
          {/* The list can be old. Sending the role that it shows could undo what another admin has changed since. */}
          <Button
            type="submit"
            variant="primary"
            pending={update.isPending}
            pendingLabel="Changing…"
            unavailable={chosen === member.role ? "This is the role they have. Choose another one." : undefined}
          >
            Change role
          </Button>
          <CancelButton unavailable={update.isPending ? "Wait for the answer." : undefined} />
        </Actions>
      </Form>
    </Dialog>
  );
}

function DisableDialog(props: MemberDialogProps & { disable: boolean }) {
  const { member, disable, onDone, onClose } = props;
  const lastAdmin = useLastAdminReason(member);
  const update = useUpdateMember(props, (m) => {
    onDone(`${m.displayName} has been ${disable ? "disabled" : "enabled"}`, disable ? keysThatRemain(m) : "");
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
      pendingAction={disable ? "Disabling…" : "Enabling…"}
      pending={update.isPending}
      error={hasCode(update.error, "last_admin") ? lastAdmin : update.error}
      onConfirm={() => {
        update.mutate({ disabled: disable });
      }}
      onClose={onClose}
    />
  );
}
