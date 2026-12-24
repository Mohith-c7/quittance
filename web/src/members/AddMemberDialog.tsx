import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { createMember, type CreateMemberRequest, type Member, type Role } from "../api/client";
import { hasCode, isOutcomeUnknown } from "../api/errors";
import { roleOptions } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { Dialog, DialogActions } from "../ui/Dialog";
import { Form, SelectField, TextField } from "../ui/Form";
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
  // The operator has read where this account comes from, so sending the form again confirms it.
  const unconfirmed = hasCode(add.error, "account_unconfirmed") ? add.variables?.email : undefined;
  const confirming = unconfirmed !== undefined && !isNew;

  if (add.data?.temporaryPassword !== undefined) {
    const { member, email, temporaryPassword } = add.data;
    return (
      <Dialog
        key="created"
        persistent
        title={`${member.displayName} has been added`}
        description="Give this temporary password to them in a safe way. It is shown only now. They must replace it when they first sign in."
        onClose={onClose}
      >
        <Secret label="Temporary password" value={temporaryPassword} />
        <UnansweredPasswords passwords={unanswered} except={email} />
        <DialogActions>
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        </DialogActions>
      </Dialog>
    );
  }

  return (
    <Dialog key="form" title="Add a member" persistent={add.isPending || Object.keys(unanswered).length > 0} onClose={onClose}>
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
              ...(!isNew && email === unconfirmed && { confirmAccount: true }),
            },
            {
              onSuccess: () => {
                if (!isNew) onClose();
              },
            },
          );
        }}
      >
        <UnansweredPasswords passwords={unanswered} />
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
        <TextField name="email" label="Email address" type="email" autoComplete="off" required />
        <SelectField name="role" label="Role" options={roleOptions} />
        <DialogActions>
          {/* Closing while the member is being added would lose the temporary password. */}
          <Button disabled={add.isPending} onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" pending={add.isPending}>
            {add.isPending ? "Adding…" : confirming ? "The account is theirs, add it" : "Add member"}
          </Button>
        </DialogActions>
      </Form>
    </Dialog>
  );
}

function UnansweredPasswords({ passwords, except }: { passwords: Readonly<Record<string, string>>; except?: string }) {
  return Object.entries(passwords)
    .filter(([email]) => email !== except)
    .map(([email, password]) => (
      <div key={email} className="grid gap-2">
        <p className="text-sm text-slate-900">
          It is not known whether {email} was added. If the address is in the list of members, or has an account now, this
          is the temporary password. It is shown only here.
        </p>
        <Secret label={`Temporary password for ${email}`} value={password} />
      </div>
    ));
}
