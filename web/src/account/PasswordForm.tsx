import { useMutation, useQueryClient } from "@tanstack/react-query";

import { changePassword } from "../api/client";
import { startSession } from "../session/session";
import { Button } from "../ui/Button";
import { Actions, Form, TextField } from "../ui/Form";

const fields = ["currentPassword", "newPassword", "repeatedPassword"] as const;

interface PasswordFormProps {
  currentLabel: string;
  onChanged?: () => void;
}

export function PasswordForm({ currentLabel, onChanged }: PasswordFormProps) {
  const client = useQueryClient();
  const change = useMutation({
    mutationFn: changePassword,
    // The server has ended the old session and started another.
    onSuccess: async (session) => {
      await startSession(client, session);
      onChanged?.();
    },
  });
  return (
    <Form
      fields={fields}
      error={change.error}
      errorFields={{ current_password_incorrect: { field: "currentPassword" } }}
      validate={({ newPassword, repeatedPassword }) =>
        newPassword === repeatedPassword ? {} : { repeatedPassword: "The passwords are not the same." }
      }
      onSubmit={({ currentPassword, newPassword }) => {
        change.mutate({ currentPassword, newPassword });
      }}
    >
      <TextField
        name="currentPassword"
        label={currentLabel}
        type="password"
        autoComplete="current-password"
        required
      />
      <TextField
        name="newPassword"
        label="New password"
        hint="At least 12 characters."
        type="password"
        autoComplete="new-password"
        required
      />
      <TextField
        name="repeatedPassword"
        label="Repeat the new password"
        type="password"
        autoComplete="new-password"
        required
      />
      <Actions>
        <Button type="submit" variant="primary" pending={change.isPending} pendingLabel="Changing…">
          Change password
        </Button>
      </Actions>
    </Form>
  );
}
