import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { createMember, type CreateMemberRequest, type Member, type Role } from "../api/client";
import { hasCode, isOutcomeUnknown } from "../api/errors";
import { roleOptions, roleRights } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { CancelButton, Dialog } from "../ui/Dialog";
import { Actions, ChoiceField, Form, SelectField, TextField } from "../ui/Form";
import { OneTimeSecret, SecretValue } from "../ui/OneTimeSecret";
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
  // The passwords are only in the state of this dialog. The request that the cache of mutations keeps has none.
  const [created, setCreated] = useState<{ name: string; email: string; temporaryPassword: string } | null>(null);
  const add = useMutation({
    mutationFn: async (request: Omit<CreateMemberRequest, "temporaryPassword">) => {
      if (request.displayName === undefined) return createMember(request);
      const { email } = request;
      const temporaryPassword = unanswered[email] ?? newTemporaryPassword();
      try {
        const member = await createMember({ ...request, temporaryPassword });
        setCreated({ name: member.displayName, email, temporaryPassword });
        return member;
      } catch (error) {
        // What a request throws is an Error or a DOMException, which not every environment calls an Error.
        if (isOutcomeUnknown(error as Error)) {
          setUnanswered((before) => ({ ...before, [email]: temporaryPassword }));
        }
        throw error;
      }
    },
    onSuccess: async (member) => {
      onAdded(member);
      await client.invalidateQueries({ queryKey: listKey });
    },
    onError: async (error) => {
      if (isOutcomeUnknown(error)) await client.invalidateQueries({ queryKey: listKey });
    },
  });
  // The operator has read where this account comes from, so sending the form again confirms it.
  const unconfirmed = hasCode(add.error, "account_unconfirmed") ? add.variables?.email : undefined;
  const confirming = unconfirmed !== undefined && !isNew;

  if (created !== null) {
    return (
      <OneTimeSecret
        title={`${created.name} has been added`}
        description="Give this temporary password to them in person or by phone, not by email. It is shown only now. They must replace it when they first sign in."
        label="Temporary password"
        value={created.temporaryPassword}
        confirmation="I have stored the password or passed it on"
        onDone={onClose}
      >
        <UnansweredPasswords passwords={unanswered} except={created.email} />
      </OneTimeSecret>
    );
  }

  return (
    <Dialog key="form" title="Add a person" persistent={add.isPending || Object.keys(unanswered).length > 0} onClose={onClose}>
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
              ...(isNew && { displayName }),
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
        <TextField name="email" label="Email" type="email" autoComplete="off" required />
        <ChoiceField name="role" label="Role" options={roleOptions(roleRights)} defaultValue="viewer" />
        <Actions>
          <Button type="submit" variant="primary" pending={add.isPending} pendingLabel="Adding…">
            {confirming ? "The account is theirs, add it" : "Add the person"}
          </Button>
          <CancelButton
            unavailable={add.isPending ? "Wait for the answer. Closing now would lose the temporary password." : undefined}
          />
        </Actions>
      </Form>
    </Dialog>
  );
}

function UnansweredPasswords({ passwords, except }: { passwords: Readonly<Record<string, string>>; except?: string }) {
  return Object.entries(passwords)
    .filter(([email]) => email !== except)
    .map(([email, password]) => (
      <div key={email} className="grid gap-2">
        <p>
          It is not known whether {email} was added. If the address is in the list of people, or has an account now, this
          is the temporary password. It is shown only here.
        </p>
        <SecretValue label={`Temporary password for ${email}`} value={password} />
      </div>
    ));
}
