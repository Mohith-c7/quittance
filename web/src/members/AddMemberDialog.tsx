import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useBeforeUnload, useBlocker } from "react-router";

import { createMember, type CreateMemberRequest, type Member, type Role } from "../api/client";
import { hasCode, isOutcomeUnknown } from "../api/errors";
import { roleOptions } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { Dialog, DialogActions } from "../ui/Dialog";
import { Form, SelectField, TextField } from "../ui/Form";
import { Notice } from "../ui/Notice";
import { Secret } from "../ui/Secret";
import { newTemporaryPassword } from "./temporaryPassword";

const kinds = [
  { value: "new", label: "Is new to Quittance" },
  { value: "existing", label: "Has an account already" },
];

interface AddMemberDialogProps {
  onAdded: (member: Member) => void;
  onClose: () => void;
}

export function AddMemberDialog({ onAdded, onClose }: AddMemberDialogProps) {
  const client = useQueryClient();
  const listKey = useOrganizationKey("members");
  const [kind, setKind] = useState("new");
  // Only an operator can add an existing account, so nobody else is asked.
  const canAddExisting = usePermission("member.add_existing");
  const isNew = kind === "new" || !canAddExisting;
  const [typedEmail, setTypedEmail] = useState("");
  // Temporary passwords of attempts that the server may have carried out without the answer arriving, by address.
  // Nobody else knows them, so they stay visible, and another attempt for the same address uses the same one.
  const [unanswered, setUnanswered] = useState<Readonly<Record<string, string>>>({});
  const add = useMutation({
    mutationFn: async (request: CreateMemberRequest) => ({
      member: await createMember(request),
      email: request.email,
      temporaryPassword: request.temporaryPassword,
    }),
    onSuccess: async ({ member }) => {
      onAdded(member);
      await client.invalidateQueries({ queryKey: listKey });
    },
    onError: async (error, { email, temporaryPassword }) => {
      if (temporaryPassword === undefined || !isOutcomeUnknown(error)) return;
      setUnanswered((before) => ({ ...before, [email]: temporaryPassword }));
      await client.invalidateQueries({ queryKey: listKey });
    },
  });
  // The operator has read where this account comes from, so sending the form again for the same address confirms it.
  const unconfirmed = hasCode(add.error, "account_unconfirmed") ? add.variables?.email : undefined;
  const confirms = (email: string) => !isNew && email === unconfirmed;

  // Once a member has been added, the password of that attempt is known to be right and is shown by itself.
  const known = add.data?.temporaryPassword === undefined ? undefined : add.data.email;
  const uncertain = Object.entries(unanswered).filter(([email]) => email !== known);
  // Every way to close the dialog leads through here, so none loses such a password without a second decision.
  const [closing, setClosing] = useState(false);
  const requestClose = () => {
    if (uncertain.length === 0) onClose();
    else setClosing(true);
  };
  // Leaving the page would close the dialog too. Going back in the history is like Escape: it leads to the same second
  // decision, or does nothing while the request is running or the only way out is "Done". For a reload and for closing
  // the tab, the browser asks.
  const sending = add.isPending && add.variables.temporaryPassword !== undefined;
  const holdsPassword = sending || known !== undefined || uncertain.length > 0;
  useBlocker(() => {
    if (!add.isPending && uncertain.length > 0) setClosing(true);
    return holdsPassword;
  });
  useBeforeUnload((event) => {
    if (holdsPassword) event.preventDefault();
  });
  const confirmClosing = (
    <ConfirmClosing
      emails={uncertain.map(([email]) => email)}
      onKeepOpen={() => {
        setClosing(false);
      }}
      onClose={onClose}
    />
  );

  if (add.data !== undefined && (known !== undefined || uncertain.length > 0)) {
    const { member, temporaryPassword } = add.data;
    return (
      <Dialog
        key="created"
        persistent
        title={`${member.displayName} has been added`}
        description={
          temporaryPassword === undefined
            ? "They keep their password."
            : "Give this temporary password to them in a safe way. It is shown only now. They must replace it when they first sign in."
        }
        onClose={requestClose}
      >
        {temporaryPassword !== undefined && <Secret label="Temporary password" value={temporaryPassword} />}
        <UncertainPasswords passwords={uncertain} />
        {closing ? (
          confirmClosing
        ) : (
          <DialogActions>
            <Button variant="primary" onClick={requestClose}>
              Done
            </Button>
          </DialogActions>
        )}
      </Dialog>
    );
  }

  return (
    <Dialog key="form" title="Add a member" persistent={add.isPending} onClose={requestClose}>
      <Form
        fields={["kind", "displayName", "email", "role"]}
        error={add.error}
        errorFields={{
          user_exists: {
            field: "email",
            message: canAddExisting
              ? "This address has an account already. If the person has told you that it is theirs, choose “Has an account already”."
              : "This address has an account already. An operator of this installation can add it.",
          },
          user_not_found: {
            field: "email",
            message: "This address has no account. Choose “Is new to Quittance” to create one.",
          },
          member_exists: { field: "email" },
          account_unused: { field: "email" },
        }}
        onSubmit={({ displayName, email, role }) => {
          add.mutate(
            {
              email,
              role: role as Role, // The options of the select are roles.
              ...(isNew && { displayName, temporaryPassword: unanswered[email] ?? newTemporaryPassword() }),
              ...(confirms(email) && { confirmAccount: true }),
            },
            {
              onSuccess: () => {
                if (!isNew && uncertain.length === 0) onClose();
              },
            },
          );
        }}
      >
        <UncertainPasswords passwords={uncertain} />
        {canAddExisting && (
          <SelectField
            name="kind"
            label="This person"
            options={kinds}
            value={kind}
            onChange={(event) => {
              setKind(event.currentTarget.value);
            }}
            hint={
              isNew
                ? "Quittance creates an account with a temporary password, which you then pass on."
                : "They keep their password and can switch between their organisations."
            }
          />
        )}
        {isNew && <TextField name="displayName" label="Name" autoComplete="off" required />}
        <TextField
          name="email"
          label="Email address"
          type="email"
          autoComplete="off"
          required
          onChange={(event) => {
            setTypedEmail(event.currentTarget.value);
          }}
        />
        <SelectField name="role" label="Role" options={roleOptions} />
        {closing ? (
          confirmClosing
        ) : (
          <DialogActions>
            {/* Closing while the member is being added would lose the temporary password. */}
            <Button disabled={add.isPending} onClick={requestClose}>
              Cancel
            </Button>
            <Button type="submit" variant="primary" pending={add.isPending}>
              {add.isPending ? "Adding…" : confirms(typedEmail) ? "The account is theirs, add it" : "Add member"}
            </Button>
          </DialogActions>
        )}
      </Form>
    </Dialog>
  );
}

function UncertainPasswords({ passwords }: { passwords: readonly (readonly [email: string, password: string])[] }) {
  return passwords.map(([email, password]) => (
    <div key={email} className="grid gap-2">
      <p className="text-sm text-slate-900">
        It is not known whether {email} was added. If the address is in the list of members, or has an account now, this
        is the temporary password. It is shown only here.
      </p>
      <Secret label={`Temporary password for ${email}`} value={password} />
    </div>
  ));
}

interface ConfirmClosingProps {
  emails: readonly string[];
  onKeepOpen: () => void;
  onClose: () => void;
}

/** Takes the place of the other actions until the user has decided. */
function ConfirmClosing({ emails, onKeepOpen, onClose }: ConfirmClosingProps) {
  return (
    <>
      <Notice tone="error">
        The temporary password for {emails.join(" and ")} cannot be shown again. If the account was created, nobody can
        sign in to it without this password.
      </Notice>
      <DialogActions>
        {/* The button that had the focus is gone. This one is the safe place for it. */}
        <Button autoFocus onClick={onKeepOpen}>
          Keep it open
        </Button>
        <Button variant="danger" onClick={onClose}>
          Close and lose the password
        </Button>
      </DialogActions>
    </>
  );
}
