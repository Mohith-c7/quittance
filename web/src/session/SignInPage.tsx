import { useMutation, useQueryClient } from "@tanstack/react-query";

import { signIn } from "../api/client";
import { GuestLayout } from "../app/GuestLayout";
import { setupKey, type SetupState } from "../app/guards";
import { Button } from "../ui/Button";
import { Form, TextField } from "../ui/Form";
import { Notice } from "../ui/Notice";
import { startSession, useSessionState } from "./session";

export function SignInPage() {
  const client = useQueryClient();
  const email = client.getQueryData<SetupState>(setupKey)?.email;
  const { data } = useSessionState();
  const expired = data?.status === "signed-out" && data.reason === "expired";
  // The guard of this page leaves it as soon as there is a session.
  const attempt = useMutation({ mutationFn: signIn, onSuccess: (session) => startSession(client, session) });

  return (
    <GuestLayout title="Sign in">
      <div className="grid gap-4">
        {email !== undefined && <Notice tone="success">Quittance is set up. Sign in to continue.</Notice>}
        {expired && attempt.isIdle && <Notice tone="info">Your session has ended. Sign in again.</Notice>}
        <Form
          fields={["email", "password"]}
          error={attempt.error}
          onSubmit={(values) => {
            attempt.mutate(values);
          }}
        >
          <TextField
            name="email"
            label="Email address"
            type="email"
            autoComplete="username"
            defaultValue={email}
            required
          />
          <TextField name="password" label="Password" type="password" autoComplete="current-password" required />
          <Button type="submit" variant="primary" pending={attempt.isPending}>
            {attempt.isPending ? "Signing in…" : "Sign in"}
          </Button>
        </Form>
      </div>
    </GuestLayout>
  );
}
