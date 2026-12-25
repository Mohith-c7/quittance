import { useId, useState } from "react";

import { usePreference } from "../preference";
import { roleLabels } from "../session/roles";
import { useSession } from "../session/session";
import { themeOptions, themePreference } from "../theme";
import { Avatar } from "../ui/Avatar";
import { Card } from "../ui/Card";
import { Email } from "../ui/Email";
import { Fact, Facts } from "../ui/Facts";
import { singleKeysPreference } from "../ui/keyboard";
import { useMessages } from "../ui/Messages";
import { PageHeader } from "../ui/PageHeader";
import { Time } from "../ui/Time";
import { PasswordForm } from "./PasswordForm";

export function AccountPage() {
  const { user, organizations, expiresAt } = useSession();
  const messages = useMessages();
  // Counts the changes, to begin each with an empty form.
  const [changes, setChanges] = useState(0);
  return (
    <div className="q-page">
      <PageHeader title="Your account" />
      <Card className="w-full max-w-190" title="Account" note="An admin gives you your role. Nobody can change your name or your email here.">
        <div className="q-row gap-3">
          <Avatar name={user.displayName} large />
          <div className="q-stack gap-0.5">
            <span className="q-h4">{user.displayName}</span>
            <span className="q-subtle wrap-anywhere">
              <Email>{user.email}</Email>
            </span>
          </div>
        </div>
        <Facts>
          <Fact label="Operator">{user.isOperator ? "Yes, of this installation" : "No"}</Fact>
          {organizations.map((o) => (
            <Fact key={o.id} label={`Role in ${o.name}`}>
              {roleLabels[o.role]}
            </Fact>
          ))}
          <Fact label="Session ends">
            <Time value={expiresAt} /> UTC, or earlier if it is not used
          </Fact>
        </Facts>
      </Card>
      <Card className="w-full max-w-190"
        title="Change password"
        note="Every session of yours ends when you change it, on every device. You stay signed in here, with a new session."
      >
        <div className="max-w-100">
          <PasswordForm
            key={changes}
            currentLabel="Current password"
            onChanged={() => {
              setChanges((n) => n + 1);
              messages.success({ title: "Your password has been changed", detail: "Your other sessions have ended." });
            }}
          />
        </div>
      </Card>
      <Card className="w-full max-w-190" title="This browser" note="Kept in this browser and not on the server, so each device can differ.">
        <BrowserSettings />
      </Card>
    </div>
  );
}

function BrowserSettings() {
  const id = useId();
  const [theme, setTheme] = usePreference(themePreference);
  const [singleKeys, setSingleKeys] = usePreference(singleKeysPreference);
  return (
    <>
      <fieldset>
        <legend className="q-label mb-2">Theme</legend>
        <div className="q-segmented">
          {themeOptions.map(({ value, label }) => (
            <label key={value} className="q-btn">
              <input
                type="radio"
                name="theme"
                className="q-sr"
                checked={theme === value}
                onChange={() => {
                  setTheme(value);
                }}
              />
              {label}
            </label>
          ))}
        </div>
      </fieldset>
      <div className="q-row items-start justify-between gap-4">
        <div className="q-stack gap-1">
          <label className="q-h4" htmlFor={`${id}-keys`}>
            Single-key shortcuts
          </label>
          <p id={`${id}-about`} className="q-hint">
            A key on its own does something, such as ? for the list of shortcuts. Switch this off if you use speech input.
            Esc, and keys pressed together with Ctrl or Cmd, always work.
          </p>
        </div>
        <input
          type="checkbox"
          role="switch"
          id={`${id}-keys`}
          aria-describedby={`${id}-about`}
          className="q-toggle"
          checked={singleKeys === "on"}
          onChange={(event) => {
            setSingleKeys(event.currentTarget.checked ? "on" : "off");
          }}
        />
      </div>
    </>
  );
}
