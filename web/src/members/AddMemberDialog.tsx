import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useBeforeUnload, useBlocker } from "react-router";

import { createMember, type CreateMemberRequest, type Member, type Role } from "../api/client";
import { hasCode, isOutcomeUnknown } from "../api/errors";
import { roleOptions, roleRights } from "../session/roles";
import { useOrganizationKey, usePermission } from "../session/session";
import { Button } from "../ui/Button";
import { CancelButton, ClosingQuestion, Dialog } from "../ui/Dialog";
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
  const [typedEmail, setTypedEmail] = useState("");
  // Temporary passwords of attempts that the server may have carried out without the answer arriving, by address.
  // Nobody else knows them, so they stay visible, and another attempt for the same address uses the same one.
  const [unanswered, setUnanswered] = useState<Readonly<Record<string, string>>>({});
  // The passwords are only in the state of this dialog. The request that the cache of mutations keeps has none.
  const [created, setCreated] = useState<{ name: string; email: string; temporaryPassword?: string } | null>(null);
  const add = useMutation({
    mutationFn: async (request: Omit<CreateMemberRequest, "temporaryPassword">) => {
      const { email } = request;
      if (request.displayName === undefined) {
        const member = await createMember(request);
        // Passwords of other attempts are still needed, so the dialog does not close.
        if (Object.keys(unanswered).length > 0) setCreated({ name: member.displayName, email });
        return member;
      }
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
    // Neither waits for the list: the dialog has to show the outcome at once, however long the list takes.
    onSuccess: (member) => {
      onAdded(member);
      void client.invalidateQueries({ queryKey: listKey });
    },
    onError: (error) => {
      if (isOutcomeUnknown(error)) void client.invalidateQueries({ queryKey: listKey });
    },
  });
  // The operator has read where this account comes from, so sending the form again for the same address confirms it.
  const unconfirmed = hasCode(add.error, "account_unconfirmed") ? add.variables?.email : undefined;
  const confirms = (email: string) => !isNew && email === unconfirmed;

  // Once a person has been added, the password of that attempt is known to be right and is shown by itself.
  const known = created?.temporaryPassword === undefined ? undefined : created.email;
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
  const sending = add.isPending && add.variables.displayName !== undefined;
  const holdsPassword = sending || known !== undefined || uncertain.length > 0;
  useBlocker(() => {
    if (!add.isPending && uncertain.length > 0) setClosing(true);
    return holdsPassword;
  });
  useBeforeUnload((event) => {
    if (holdsPassword) event.preventDefault();
  });
  // Takes the place of the buttons until the person has decided.
  const question = closing ? (
    <ClosingQuestion
      keep="Keep it open"
      onKeep={() => {
        setClosing(false);
      }}
      lose="Close and lose the password"
      onLose={onClose}
      takesFocus
    >
      The temporary password for {uncertain.map(([email]) => email).join(" and ")} cannot be shown again. If the account
      was created, nobody can sign in to it without this password.
    </ClosingQuestion>
  ) : undefined;

  if (created !== null && created.temporaryPassword === undefined) {
    return (
      <Dialog
        key="created"
        persistent
        title={`${created.name} has been added`}
        description="They keep their password."
        onClose={requestClose}
      >
        <div className="q-stack gap-4">
          <UncertainPasswords passwords={uncertain} />
          {question ?? (
            <Actions>
              <Button onClick={requestClose}>Done</Button>
            </Actions>
          )}
        </div>
      </Dialog>
    );
  }
  if (created?.temporaryPassword !== undefined) {
    return (
      <OneTimeSecret
        title={`${created.name} has been added`}
        description="Give this temporary password to them in person or by phone, not by email. It is shown only now. They must replace it when they first sign in."
        label="Temporary password"
        value={created.temporaryPassword}
        confirmation="I have stored the password or passed it on"
        question={question}
        onDone={requestClose}
      >
        <UncertainPasswords passwords={uncertain} />
      </OneTimeSecret>
    );
  }

  return (
    <Dialog
      key="form"
      title="Add a person"
      persistent={add.isPending}
      asksItself={uncertain.length > 0}
      onClose={requestClose}
    >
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
          label="Email"
          type="email"
          autoComplete="off"
          required
          onChange={(event) => {
            setTypedEmail(event.currentTarget.value);
          }}
        />
        <ChoiceField name="role" label="Role" options={roleOptions(roleRights)} defaultValue="viewer" />
        {question ?? (
          <Actions>
            <Button type="submit" variant="primary" pending={add.isPending} pendingLabel="Adding…">
              {confirms(typedEmail) ? "The account is theirs, add it" : "Add the person"}
            </Button>
            <CancelButton
              unavailable={add.isPending ? "Wait for the answer. Closing now would lose the temporary password." : undefined}
            />
          </Actions>
        )}
      </Form>
    </Dialog>
  );
}

function UncertainPasswords({ passwords }: { passwords: readonly (readonly [email: string, password: string])[] }) {
  return passwords.map(([email, password]) => (
    <div key={email} className="q-stack">
      <p>
        It is not known whether {email} was added. If the address is in the list of people, or has an account now, this is
        the temporary password. It is shown only here.
      </p>
      <SecretValue label={`Temporary password for ${email}`} value={password} />
    </div>
  ));
}
