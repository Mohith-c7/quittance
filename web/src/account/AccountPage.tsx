import { useId, useState, type ReactNode } from "react";

import { usePreference } from "../preference";
import { roleLabels } from "../session/roles";
import { useSession } from "../session/session";
import { themeOptions, themePreference } from "../theme";
import { Email } from "../ui/Email";
import { Fact, Facts } from "../ui/Facts";
import { Checkbox } from "../ui/Form";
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
    <>
      <PageHeader title="Your account" />
      <Part title="Account" about="An admin gives you your role. Nobody can change your name or your email here.">
        <Facts>
          <Fact label="Name">{user.displayName}</Fact>
          <Fact label="Email">
            <Email>{user.email}</Email>
          </Fact>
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
      </Part>
      <Part
        title="Change password"
        about="Every session of yours ends when you change it, on every device. You stay signed in here, with a new session."
      >
        <PasswordForm
          key={changes}
          currentLabel="Current password"
          onChanged={() => {
            setChanges((n) => n + 1);
            messages.success({ title: "Your password has been changed", detail: "Your other sessions have ended." });
          }}
        />
      </Part>
      <Part title="This browser" about="Kept in this browser and not on the server, so each device can differ.">
        <BrowserSettings />
      </Part>
    </>
  );
}

/** What it is about at the left, and the controls at the right; below each other where there is no room. */
function Part({ title, about, children }: { title: string; about: string; children: ReactNode }) {
  return (
    <section
      aria-label={title}
      className="grid max-w-225 gap-x-10 gap-y-4 border-t border-line py-6 lg:grid-cols-[minmax(0,1fr)_25rem]"
    >
      <div>
        <h2>{title}</h2>
        <p className="mt-1 max-w-[52ch] text-ink-2">{about}</p>
      </div>
      <div className="max-w-guest min-w-0">{children}</div>
    </section>
  );
}

function BrowserSettings() {
  const id = useId();
  const [theme, setTheme] = usePreference(themePreference);
  const [singleKeys, setSingleKeys] = usePreference(singleKeysPreference);
  return (
    <div className="grid gap-4">
      <fieldset>
        <legend className="mb-1 font-medium">Theme</legend>
        <div className="flex flex-wrap gap-x-5">
          {themeOptions.map(({ value, label }) => (
            <label key={value} className="flex min-h-8 items-center gap-2 max-md:min-h-11">
              <input
                type="radio"
                name="theme"
                className="size-4"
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
      <div>
        <Checkbox
          role="switch"
          aria-describedby={id}
          checked={singleKeys === "on"}
          onChange={(event) => {
            setSingleKeys(event.currentTarget.checked ? "on" : "off");
          }}
        >
          Single-key shortcuts
        </Checkbox>
        <p id={id} className="pl-6 text-small text-ink-2">
          A key on its own does something, such as ? for the list of shortcuts. Switch this off if you use speech input.
          Esc, and keys pressed together with Ctrl or Cmd, always work.
        </p>
      </div>
    </div>
  );
}
