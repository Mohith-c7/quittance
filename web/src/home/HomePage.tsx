import type { ReactNode } from "react";
import { Link, useNavigate } from "react-router";

import type { Permission } from "../api/client";
import { accountPage, permitted, settingsPages } from "../app/navigation";
import { openForm } from "../app/requestedForm";
import { roleLabels, roleRights } from "../session/roles";
import { useSession } from "../session/session";
import { ServerStatus } from "../system/ServerStatus";
import { Button, ButtonLink } from "../ui/Button";
import { Email } from "../ui/Email";
import { Fact, Facts, Section } from "../ui/Facts";
import { PageHeader } from "../ui/PageHeader";

interface Task {
  about: string;
  /** The button for someone who may only look. */
  open: string;
  /** The form that starts something. */
  form?: { label: string; permission: Permission };
}

/** What can be done on each page. */
const tasks: Readonly<Record<string, Task>> = {
  "/members": {
    about: "Give somebody access, change what they may do, or take their access away.",
    open: "Open the people",
    form: { label: "Add a person", permission: "member.manage" },
  },
  "/api-keys": {
    about: "Let a program read this organisation without a person's password.",
    open: "Open the API keys",
    form: { label: "Create an API key", permission: "api_key.manage" },
  },
  "/audit-log": {
    about: "See who signed in, and who changed people, keys, organisations and the policy.",
    open: "Open the audit log",
  },
  "/policy": {
    about: "Read the rules by which Quittance decides.",
    open: "Open the policy",
  },
  "/organizations": {
    about: "See every organisation of this installation, or start another.",
    open: "Open the organisations",
    form: { label: "Create an organisation", permission: "organization.create" },
  },
};

export function HomePage() {
  const session = useSession();
  const navigate = useNavigate();
  const { user, activeOrganization: organization } = session;
  const pages = permitted(settingsPages, session);
  return (
    <>
      <PageHeader title={organization?.name ?? "Home"} />
      <div className="grid gap-x-10 gap-y-8 lg:grid-cols-[minmax(0,1fr)_23rem]">
        <Section title="What you can do">
          <ul className="border-b border-line">
            {pages.map(({ to, label }) => {
              const task = tasks[to];
              if (task === undefined) return null;
              const { about, open, form } = task;
              return (
                <Row key={to} to={to} label={label} about={about}>
                  {form !== undefined && session.permissions.includes(form.permission) ? (
                    <Button onClick={() => void navigate(to, { state: openForm })}>{form.label}</Button>
                  ) : (
                    <ButtonLink to={to}>{open}</ButtonLink>
                  )}
                </Row>
              );
            })}
            <Row to={accountPage.to} label={accountPage.label} about="Change your password, the theme or the keyboard shortcuts.">
              <ButtonLink to={accountPage.to}>Open your account</ButtonLink>
            </Row>
          </ul>
          {pages.length === 0 && organization !== undefined && (
            <p className="mt-3 max-w-prose text-ink-2">
              Your role opens no other page in this version. An admin of {organization.name} can change it.
            </p>
          )}
        </Section>
        <div className="grid content-start gap-6">
          <Section title="Signed in">
            <div className="border-t border-line pt-3">
              <Facts>
                <Fact label="Name">{user.displayName}</Fact>
                <Fact label="Email">
                  <Email>{user.email}</Email>
                </Fact>
                {organization !== undefined && (
                  <Fact label="Role">
                    {roleLabels[organization.role]}
                    <span className="block text-small text-ink-2">{roleRights[organization.role]}</span>
                  </Fact>
                )}
                {user.isOperator && (
                  <Fact label="Operator">
                    Yes
                    <span className="block text-small text-ink-2">Looks after this installation and creates organisations.</span>
                  </Fact>
                )}
              </Facts>
            </div>
          </Section>
          {user.isOperator && <ServerStatus />}
        </div>
      </div>
    </>
  );
}

function Row({ to, label, about, children }: { to: string; label: string; about: string; children: ReactNode }) {
  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2 border-t border-line py-2.5 max-md:grid-cols-1">
      <div className="min-w-0">
        <Link to={to} className="font-medium hover:underline">
          {label}
        </Link>
        <p className="text-small text-ink-2">{about}</p>
      </div>
      <div>{children}</div>
    </li>
  );
}
