import type { ReactNode } from "react";
import { Link, useNavigate } from "react-router";

import { accountPage, organizationsPage, permitted } from "../app/navigation";
import { openForm } from "../app/requestedForm";
import { useSession } from "../session/session";
import { ServerStatus } from "../system/ServerStatus";
import { Button, ButtonLink } from "../ui/Button";
import { Card } from "../ui/Card";
import { Email } from "../ui/Email";
import { Fact, Facts } from "../ui/Facts";
import { PageHeader } from "../ui/PageHeader";

/**
 * The start page of a person who may not read cases, because they are in no organisation at the moment. Everybody else starts
 * with the overview.
 */
export function HomePage() {
  const session = useSession();
  const navigate = useNavigate();
  const { user } = session;
  return (
    <div className="q-page">
      <PageHeader title="Home" />
      <div className="q-cols">
        <div className="q-cols__main">
          <Card
            title="What you can do"
            flush
            {...(session.organizations.length === 0 && {
              foot: <p>Cases, domains and evidence belong to an organisation. An admin of one can add you.</p>,
            })}
          >
            <ul>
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
          </Card>
        </div>
        <div className="q-cols__side">
          <Card title="Signed in">
            <Facts>
              <Fact label="Name">{user.displayName}</Fact>
              <Fact label="Email">
                <Email>{user.email}</Email>
              </Fact>
              {user.isOperator && (
                <Fact label="Operator">
                  Yes
                  <span className="q-text-s q-subtle block">Looks after this installation and creates organisations.</span>
                </Fact>
              )}
            </Facts>
          </Card>
          {user.isOperator && <ServerStatus />}
        </div>
      </div>
    </div>
  );
}

function Row({ to, label, about, children }: { to: string; label: string; about: string; children: ReactNode }) {
  return (
    <li className="q-list__item flex-wrap">
      <div className="q-stack q-grow basis-60 gap-0.5">
        <Link to={to} className="q-link--strong w-fit">
          {label}
        </Link>
        <p className="q-text-s q-subtle">{about}</p>
      </div>
      <div>{children}</div>
    </li>
  );
}
