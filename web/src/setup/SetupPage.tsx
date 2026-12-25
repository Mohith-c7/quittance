import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";

import { completeSetup, signIn, type Session, type SetupRequest } from "../api/client";
import { hasCode } from "../api/errors";
import { GuestLayout } from "../app/GuestLayout";
import { setupKey, useSetupState, type SetupState } from "../app/guards";
import { slugFrom, slugHint } from "../organizations/slug";
import { startSession } from "../session/session";
import { Button, ButtonLink } from "../ui/Button";
import { Actions, Form, TextField } from "../ui/Form";

const fields = [
  "setupToken",
  "organizationName",
  "organizationSlug",
  "displayName",
  "email",
  "password",
  "repeatedPassword",
] as const;

export default function SetupPage() {
  const { data } = useSetupState();
  return data?.setupNeeded === false ? <SetupClosed /> : <SetupForm />;
}

function SetupClosed() {
  return (
    <GuestLayout title="Quittance is set up" description="Setup works once, so this page is closed for good.">
      <ButtonLink to="/sign-in" variant="primary" size="large" className="q-btn--block">
        Go to sign-in
      </ButtonLink>
    </GuestLayout>
  );
}

/** Sets up the installation and signs its first admin in, or returns null if only the second did not work. */
async function setUp(request: SetupRequest): Promise<Session | null> {
  await completeSetup(request);
  const { email, password } = request;
  // The installation is there whatever happens now, and the person can still sign in by hand.
  return signIn({ email, password }).catch(() => null);
}

function SetupForm() {
  const client = useQueryClient();
  const navigate = useNavigate();
  const [slug, setSlug] = useState({ value: "", edited: false });
  const setup = useMutation({
    mutationFn: setUp,
    onSuccess: async (session, { email }) => {
      // The guard of this page then goes to the start page.
      if (session !== null) await startSession(client, session);
      // The sign-in page takes the address as a sign that setup has just happened and signing in did not work.
      client.setQueryData<SetupState>(setupKey, { setupNeeded: false, ...(session === null && { email }) });
      if (session === null) await navigate("/sign-in", { replace: true });
    },
    onError: (error) => {
      if (hasCode(error, "setup_already_completed")) client.setQueryData<SetupState>(setupKey, { setupNeeded: false });
    },
  });

  return (
    <GuestLayout
      title="Set up Quittance"
      description="This creates your organisation and its first admin, who also operates this installation. This page closes for good after setup."
    >
      <Form
        fields={fields}
        error={setup.error}
        errorFields={{
          setup_token_invalid: { field: "setupToken", message: "The setup token is not right. Copy it from the output of the server when it starts." },
        }}
        validate={({ password, repeatedPassword }) =>
          password === repeatedPassword ? {} : { repeatedPassword: "The passwords are not the same." }
        }
        onSubmit={({ setupToken, organizationName, organizationSlug, displayName, email, password }) => {
          setup.mutate({ setupToken, organizationName, organizationSlug, displayName, email, password });
        }}
      >
        <TextField
          name="setupToken"
          className="q-input--lg q-mono"
          label="Setup token"
          hint="It is in the output of the server when it starts, unless the operator has chosen one."
          autoComplete="off"
          spellCheck={false}
          required
        />
        <TextField
          name="organizationName"
          className="q-input--lg"
          label="Organisation name"
          autoComplete="organization"
          required
          onChange={(event) => {
            if (!slug.edited) setSlug({ value: slugFrom(event.currentTarget.value), edited: false });
          }}
        />
        <TextField
          name="organizationSlug"
          className="q-input--lg"
          label="Organisation short name"
          hint={slugHint}
          autoComplete="off"
          spellCheck={false}
          required
          value={slug.value}
          onChange={(event) => {
            setSlug({ value: event.currentTarget.value, edited: true });
          }}
        />
        <TextField name="displayName" className="q-input--lg" label="Your name" autoComplete="name" required />
        <TextField name="email" className="q-input--lg" label="Email" type="email" autoComplete="username" required />
        <TextField
          name="password"
          className="q-input--lg"
          label="Password"
          hint="At least 12 characters."
          type="password"
          autoComplete="new-password"
          required
        />
        <TextField
          name="repeatedPassword"
          className="q-input--lg"
          label="Repeat the password"
          type="password"
          autoComplete="new-password"
          required
        />
        <Actions>
          <Button type="submit" variant="primary" size="large" className="q-btn--block" pending={setup.isPending} pendingLabel="Setting up…">
            Set up and sign in
          </Button>
        </Actions>
      </Form>
    </GuestLayout>
  );
}
