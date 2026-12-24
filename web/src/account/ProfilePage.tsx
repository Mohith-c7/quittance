import { useState } from "react";

import { roleLabels } from "../session/roles";
import { useSession } from "../session/session";
import { Fact, Facts, Panel } from "../ui/Facts";
import { Notice } from "../ui/Notice";
import { PageHeader } from "../ui/PageHeader";
import { Time } from "../ui/Time";
import { PasswordForm } from "./PasswordForm";

export function ProfilePage() {
  const { user, organizations, expiresAt } = useSession();
  // Counts the changes, to begin each with an empty form.
  const [changes, setChanges] = useState(0);
  return (
    <>
      <PageHeader title="Profile" />
      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Panel title="Account">
          <Facts>
            <Fact label="Name">{user.displayName}</Fact>
            <Fact label="Email address">{user.email}</Fact>
            <Fact label="Installation operator">{user.isOperator ? "Yes" : "No"}</Fact>
            {organizations.map((o) => (
              <Fact key={o.id} label={`Role in ${o.name}`}>
                {roleLabels[o.role]}
              </Fact>
            ))}
            <Fact label="Session ends at the latest">
              <Time value={expiresAt} />
            </Fact>
          </Facts>
        </Panel>
        <Panel title="Change password">
          <div className="grid gap-4">
            <p className="text-sm text-slate-600">This signs you out on all other devices.</p>
            {changes > 0 && <Notice tone="success">Your password has been changed.</Notice>}
            <PasswordForm
              key={changes}
              currentLabel="Current password"
              onChanged={() => {
                setChanges((n) => n + 1);
              }}
            />
          </div>
        </Panel>
      </div>
    </>
  );
}
