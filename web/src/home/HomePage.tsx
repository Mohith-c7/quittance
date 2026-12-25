import type { ReactNode } from "react";
import { Link, useNavigate } from "react-router";

import { accountPage, organizationsPage, permitted } from "../app/navigation";
import { openForm } from "../app/requestedForm";
import { useSession } from "../session/session";
import { ServerStatus } from "../system/ServerStatus";
import { Button, ButtonLink } from "../ui/Button";
import { Email } from "../ui/Email";
import { Fact, Facts, Section } from "../ui/Facts";
import { PageHeader } from "../ui/PageHeader";

/**
 * The start page of a person who may not read cases, because they are in no organisation at the moment. Everybody else starts
 * with the cases.
 */
export function HomePage() {
  const session = useSession();
  const navigate = useNavigate();
  const { user } = session;
  return (
    <>
      <PageHeader title="Home" />
      <div className="grid gap-x-10 gap-y-8 lg:grid-cols-[minmax(0,1fr)_23rem]">
        <Section title="What you can do">
          <ul className="border-b border-line">
            {permitted([organizationsPage], session).map(({ to, label }) => (
              <Row key={to} to={to} label={label} about="See every organisation of this installation, or start another.">
                {session.permissions.includes("organization.create") ? (
                  <Button onClick={() => void navigate(to, { state: openForm })}>Create an organisation</Button>
                ) : (
                  <ButtonLink to={to}>Open the organisations</ButtonLink>
                )}
              </Row>
            ))}
            <Row to={accountPage.to} label={accountPage.label} about="Change your password, the theme or the keyboard shortcuts.">
              <ButtonLink to={accountPage.to}>Open your account</ButtonLink>
            </Row>
          </ul>
          {session.organizations.length === 0 && (
            <p className="mt-3 max-w-prose text-ink-2">Cases, domains and evidence belong to an organisation. An admin of one can add you.</p>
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
