import { useMutation, useQueryClient } from "@tanstack/react-query";

import { signIn } from "../api/client";
import { GuestLayout } from "../app/GuestLayout";
import { setupKey, useSetupState, type SetupState } from "../app/guards";
import { Button } from "../ui/Button";
import { Actions, Form, TextField } from "../ui/Form";
import { Notice } from "../ui/Notice";
import { startSession, useSessionState } from "./session";

export function SignInPage() {
  const client = useQueryClient();
  const email = useSetupState().data?.email;
  const { data } = useSessionState();
  const expired = data?.status === "signed-out" && data.reason === "expired";
  // The guard of this page leaves it as soon as there is a session.
  const attempt = useMutation({
    mutationFn: signIn,
    onSuccess: async (session) => {
      await startSession(client, session);
      // The setup is no news to whoever signs in here next.
      if (email !== undefined) client.setQueryData<SetupState>(setupKey, { setupNeeded: false });
    },
  });

  return (
    <GuestLayout title="Sign in">
      <div className="q-stack gap-5">
        {email !== undefined && <Notice tone="info">Quittance is set up. Sign in to continue.</Notice>}
        {expired && attempt.isIdle && (
          <Notice tone="info">
            <b>Your session ended.</b> Sign in to return to the page you were on.
          </Notice>
        )}
        <Form
          fields={["email", "password"]}
          error={attempt.error}
          // One sentence for every reason, so that it does not tell a stranger which addresses have an account.
          errorFields={{ invalid_credentials: { message: "The email or password is not right." } }}
          onSubmit={(values) => {
            attempt.mutate(values);
          }}
        >
          <TextField name="email" className="q-input--lg" label="Email" type="email" autoComplete="username" defaultValue={email} required />
          <TextField name="password" className="q-input--lg" label="Password" type="password" autoComplete="current-password" required />
          <Actions>
            <Button type="submit" variant="primary" size="large" className="q-btn--block" pending={attempt.isPending} pendingLabel="Signing in…">
              Sign in
            </Button>
          </Actions>
        </Form>
      </div>
    </GuestLayout>
  );
}
