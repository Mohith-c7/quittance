import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { completeSetup } from "../api/client";
import { hasCode } from "../api/errors";
import { GuestLayout } from "../app/GuestLayout";
import { setupKey, type SetupState } from "../app/guards";
import { Button } from "../ui/Button";
import { Form, TextField } from "../ui/Form";
import { slugFrom, slugHint } from "../organizations/slug";

const fields = [
  "setupToken",
  "organizationName",
  "organizationSlug",
  "displayName",
  "email",
  "password",
  "repeatedPassword",
] as const;

export function SetupPage() {
  const client = useQueryClient();
  const [slug, setSlug] = useState({ value: "", edited: false });
  // The guard of this page then goes to the sign-in page.
  const closeSetup = (by?: { email: string }) => {
    client.setQueryData<SetupState>(setupKey, { setupNeeded: false, ...by });
  };
  const setup = useMutation({
    mutationFn: completeSetup,
    onSuccess: (_, { email }) => {
      closeSetup({ email });
    },
    onError: (error) => {
      if (hasCode(error, "setup_already_completed")) closeSetup();
    },
  });

  return (
    <GuestLayout
      title="Set up Quittance"
      description="This creates the first organisation and its admin, who is also the operator of this installation. It works once."
    >
      <Form
        fields={fields}
        error={setup.error}
        errorFields={{ setup_token_invalid: { field: "setupToken" } }}
        validate={({ password, repeatedPassword }) =>
          password === repeatedPassword ? {} : { repeatedPassword: "The passwords are not the same." }
        }
        onSubmit={({ setupToken, organizationName, organizationSlug, displayName, email, password }) => {
          setup.mutate({ setupToken, organizationName, organizationSlug, displayName, email, password });
        }}
      >
        <TextField
          name="setupToken"
          label="Setup token"
          hint="The server writes it to its log when it starts, unless the operator chose one."
          autoComplete="off"
          spellCheck={false}
          required
        />
        <TextField
          name="organizationName"
          label="Organisation name"
          autoComplete="organization"
          required
          onChange={(event) => {
            if (!slug.edited) setSlug({ value: slugFrom(event.currentTarget.value), edited: false });
          }}
        />
        <TextField
          name="organizationSlug"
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
        <TextField name="displayName" label="Your name" autoComplete="name" required />
        <TextField name="email" label="Email address" type="email" autoComplete="username" required />
        <TextField
          name="password"
          label="Password"
          hint="At least 12 characters."
          type="password"
          autoComplete="new-password"
          required
        />
        <TextField
          name="repeatedPassword"
          label="Repeat the password"
          type="password"
          autoComplete="new-password"
          required
        />
        <Button type="submit" variant="primary" pending={setup.isPending}>
          {setup.isPending ? "Setting up…" : "Set up"}
        </Button>
      </Form>
    </GuestLayout>
  );
}
