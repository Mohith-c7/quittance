import { roleLabels } from "../session/roles";
import { useSession } from "../session/session";
import { ServerStatus } from "../system/ServerStatus";
import { Fact, Facts, Panel } from "../ui/Facts";
import { PageHeader } from "../ui/PageHeader";

export function HomePage() {
  const { user, activeOrganization, organizations } = useSession();
  return (
    <>
      <PageHeader title="Home" />
      <div className="grid gap-4">
        <div className="grid items-start gap-4 lg:grid-cols-2">
          <Panel title="Signed in">
            <Facts>
              <Fact label="Name">{user.displayName}</Fact>
              <Fact label="Email address">{user.email}</Fact>
              {user.isOperator && <Fact label="Installation operator">Yes</Fact>}
            </Facts>
          </Panel>
          <Panel title="Organisation">
            {activeOrganization === undefined ? (
              <p className="text-sm text-slate-600">
                {organizations.length === 0
                  ? "You are not a member of any organisation."
                  : "No organisation is chosen. Choose one in the navigation."}
              </p>
            ) : (
              <Facts>
                <Fact label="Name">{activeOrganization.name}</Fact>
                <Fact label="Short name">{activeOrganization.slug}</Fact>
                <Fact label="Your role">{roleLabels[activeOrganization.role]}</Fact>
              </Facts>
            )}
          </Panel>
        </div>
        <ServerStatus />
      </div>
    </>
  );
}
