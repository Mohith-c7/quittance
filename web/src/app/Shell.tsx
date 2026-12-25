import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useContext, useEffect, useEffectEvent, useRef, useState } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router";

import { switchOrganization, type Organization, type Permission } from "../api/client";
import { describeError } from "../api/errors";
import { useFoundCases } from "../cases/data";
import { views } from "../cases/view";
import { titleOf } from "../cases/words";
import { LedgerFooter } from "../ledger/LedgerFooter";
import { usePreference } from "../preference";
import { roleLabels } from "../session/roles";
import { startSession, useSession } from "../session/session";
import { useSignOut } from "../session/useSignOut";
import { themeOptions, themePreference } from "../theme";
import { IconButton } from "../ui/Button";
import { DownIcon, MenuIcon, PersonIcon, SearchIcon } from "../ui/icons";
import { useEscape, useShortcut } from "../ui/keyboard";
import { Logo } from "../ui/Logo";
import { Menu, MenuChoice, MenuItem, MenuSeparator } from "../ui/Menu";
import { MessagesProvider, useMessages } from "../ui/Messages";
import { isModalOpen } from "../ui/modal";
import { Notice } from "../ui/Notice";
import { CommandPalette, type Command } from "./CommandPalette";
import { commandKey } from "./keys";
import {
  accountPage,
  casesPage,
  destinations,
  domainsPage,
  evidencePages,
  homePage,
  isAt,
  keepsFocus,
  permitted,
  settingsPages,
  vantagesPage,
} from "./navigation";
import { CurrentPageCommands, PageCommands } from "./pageCommands";
import { openForm } from "./requestedForm";
import { ShortcutHelp } from "./ShortcutHelp";

/** The bar and everything that is there on every page of a signed-in person. */
export function Shell() {
  return (
    <MessagesProvider>
      <Frame />
    </MessagesProvider>
  );
}

function Frame() {
  const session = useSession();
  const { pathname, search, state } = useLocation() as { pathname: string; search: string; state: unknown };
  const navigate = useNavigate();
  const [overlay, setOverlay] = useState<"palette" | "shortcuts" | null>(null);
  // On a narrow screen the navigation is open only on the page where the person opened it.
  const [openOn, setOpenOn] = useState<string | null>(null);
  const open = openOn === pathname;
  const menuButton = useRef<HTMLButtonElement>(null);
  const main = useRef<HTMLElement>(null);
  const organization = useSwitchOrganization();
  const signOut = useLeave();

  // Following a link replaces the page without the browser noticing, so put the focus where a new page starts.
  const previous = useRef(pathname);
  useEffect(() => {
    const kept = keepsFocus(state) && document.activeElement instanceof HTMLSelectElement;
    if (previous.current !== pathname && !isModalOpen() && !kept) main.current?.focus();
    previous.current = pathname;
  }, [pathname, state]);

  const showShortcuts = () => {
    setOverlay("shortcuts");
  };
  useShortcut("?", "Show this list", showShortcuts);

  const onKeyDown = useEffectEvent((event: KeyboardEvent) => {
    if (event.key.toLowerCase() !== "k" || !(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return;
    // Browsers use it for a search of their own.
    event.preventDefault();
    // A dialog can hold what somebody has typed, or a secret that is shown only once.
    if (!isModalOpen()) setOverlay("palette");
  });
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      onKeyDown(event);
    };
    document.addEventListener("keydown", listener);
    return () => {
      document.removeEventListener("keydown", listener);
    };
  }, []);

  const { activeOrganization, organizations } = session;
  // Filters and selections in the address name people and events of one organisation. After a switch, here or in
  // another window, no page is shown until they are gone, or it would ask the server for them in the new one.
  const organizationId = activeOrganization?.id;
  const [addressOf, setAddressOf] = useState(organizationId);
  const outdated = addressOf !== organizationId && search !== "";
  if (addressOf !== organizationId && search === "") setAddressOf(organizationId);
  useEffect(() => {
    if (outdated) void navigate({ search: "" }, { replace: true });
  }, [outdated, navigate]);

  const [pageCommands] = useState(() => new PageCommands());
  return (
    <CurrentPageCommands value={pageCommands}>
      <div className="flex min-h-dvh flex-col">
        <a
          href="#main"
          className="sr-only z-40 rounded-control border border-line-strong bg-surface px-3.5 py-2.5 focus:not-sr-only focus:absolute focus:top-2 focus:left-2"
        >
          Skip to content
        </a>
        {/* On a phone the buttons stay as wide as a finger needs, whatever the size of the text: with it they would not fit. */}
        <header className="sticky top-0 z-20 flex h-bar shrink-0 items-center gap-1 border-b border-line bg-surface px-gutter">
          <IconButton
            ref={menuButton}
            label="Menu"
            className="-ml-2 max-md:max-w-[44px] lg:hidden"
            aria-expanded={open}
            aria-controls="navigation"
            onClick={() => {
              setOpenOn(open ? null : pathname);
            }}
          >
            <MenuIcon />
          </IconButton>
          <Link to="/" className="mr-3 flex min-h-control items-center max-[16rem]:mr-0">
            <Logo />
          </Link>
          {open && (
            <OnEscape
              run={() => {
                setOpenOn(null);
                menuButton.current?.focus();
              }}
            />
          )}
          <div
            id="navigation"
            className={`max-lg:absolute max-lg:inset-x-0 max-lg:top-full max-lg:max-h-[calc(100dvh-var(--spacing-bar))] max-lg:overflow-y-auto max-lg:border-b max-lg:border-line-strong max-lg:bg-surface max-lg:p-1.5 max-lg:shadow-float lg:flex lg:items-center lg:gap-3 lg:self-stretch ${open ? "" : "max-lg:hidden"}`}
          >
            <div className="border-line max-lg:mb-1.5 max-lg:border-b max-lg:pb-1.5 max-lg:pl-1.5 lg:border-l lg:pl-3">
              <OrganizationSwitcher {...organization} />
            </div>
            <nav aria-label="Main" className="lg:self-stretch">
              <ul className="flex h-full max-lg:block">
                {destinations(session).map(({ label, to, pages }) => (
                  <li key={label}>
                    <Link
                      to={to}
                      aria-current={pages.some((page) => isAt(page, pathname)) ? "page" : undefined}
                      onClick={() => {
                        setOpenOn(null);
                      }}
                      className="hover-motion flex h-full items-center border-transparent px-3 whitespace-nowrap text-ink-2 hover:bg-sunken hover:text-ink aria-[current]:border-ink aria-[current]:font-bold aria-[current]:text-ink max-lg:min-h-11 max-lg:border-l-3 lg:border-t-3 lg:border-b-3 lg:border-t-transparent!"
                    >
                      {label}
                    </Link>
                  </li>
                ))}
              </ul>
            </nav>
          </div>
          <div className="ml-auto flex items-center gap-2">
            <button
              type="button"
              title={`Go to or do… (${commandKey} K)`}
              onClick={() => {
                setOverlay("palette");
              }}
              className="hover-motion flex min-h-control min-w-control max-md:min-w-[44px] items-center gap-2 rounded-control border border-line-strong bg-surface text-ink-2 hover:bg-sunken max-xl:justify-center xl:w-54 xl:pr-2 xl:pl-2.5"
            >
              <SearchIcon />
              <span className="flex-1 text-left max-xl:sr-only">Go to or do…</span>
              <kbd className="rounded-label border border-line bg-sunken px-1.5 font-mono text-key font-medium max-xl:hidden">
                {commandKey} K
              </kbd>
            </button>
            <AccountMenu onShortcuts={showShortcuts} onSignOut={signOut} />
          </div>
        </header>
        <main id="main" ref={main} tabIndex={-1} className="flex min-w-0 flex-1 flex-col px-gutter pt-3 pb-10 outline-none">
          {activeOrganization === undefined && (
            <div className="mb-4">
              <Notice tone="info">
                {organizations.length === 0
                  ? "You are not a member of any organisation."
                  : "No organisation is chosen. Choose one in the bar at the top."}
              </Notice>
            </div>
          )}
          {/* The key starts every page afresh in another organisation: open dialogs belong to the previous one. */}
          {!outdated && (
            <div key={organizationId} className="min-w-0 flex-1">
              <Outlet />
            </div>
          )}
        </main>
        <LedgerFooter />
        {overlay === "palette" && (
          <Palette
            onClose={() => {
              setOverlay(null);
            }}
            onShortcuts={showShortcuts}
            onSignOut={signOut}
            onSwitch={organization.onSwitch}
          />
        )}
        {overlay === "shortcuts" && (
          <ShortcutHelp
            onClose={() => {
              setOverlay(null);
            }}
          />
        )}
      </div>
    </CurrentPageCommands>
  );
}

/** Listens for Escape only while it is rendered. */
function OnEscape({ run }: { run: () => void }) {
  useEscape(run);
  return null;
}

/** Signs out, and says so if that fails. */
function useLeave(): () => void {
  const signOut = useSignOut();
  const messages = useMessages();
  return () => {
    if (signOut.isPending) return;
    signOut.mutate(undefined, {
      onError: (error) => {
        messages.failure({ title: "You are still signed in", detail: describeError(error) });
      },
    });
  };
}

interface SwitchOrganization {
  pending: boolean;
  onSwitch: (organizationId: string) => void;
}

function useSwitchOrganization(): SwitchOrganization {
  const client = useQueryClient();
  const messages = useMessages();
  const change = useMutation({
    mutationFn: switchOrganization,
    onSuccess: (session) => startSession(client, session),
    onError: (error) => {
      messages.failure({ title: "The organisation was not switched", detail: describeError(error) });
    },
  });
  return { pending: change.isPending, onSwitch: change.mutate };
}

type Named = Pick<Organization, "id" | "name" | "slug">;

/** The name of an organisation, with the short name if another one of the person has the same: only that is unique. */
function nameAmong(all: readonly Named[], { id, name, slug }: Named): string {
  return all.some((other) => other.id !== id && other.name === name) ? `${name} (${slug})` : name;
}

function OrganizationSwitcher({ pending, onSwitch }: SwitchOrganization) {
  const { activeOrganization, organizations } = useSession();
  const name = activeOrganization === undefined ? "No organisation" : nameAmong(organizations, activeOrganization);
  // Without an active organisation even a single one must be offered: that is the way into it.
  if (organizations.length === 0 || (activeOrganization !== undefined && organizations.length < 2)) {
    return <p className="max-w-60 truncate px-2 text-ink-2 max-lg:max-w-full max-lg:py-2">{name}</p>;
  }
  return (
    <Menu
      align="start"
      button={{ variant: "quiet", pending, className: "max-w-60 max-lg:max-w-full" }}
      trigger={
        <>
          {/* The visible text is part of the name, so that it works with speech input. */}
          <span className="min-w-0 truncate">
            <span className="sr-only">Switch organisation. Now:</span>{" "}
            {name}
          </span>
          <DownIcon />
        </>
      }
    >
      <MenuChoice
        label="Organisation"
        value={activeOrganization?.id}
        options={organizations.map((o) => ({ value: o.id, label: nameAmong(organizations, o) }))}
        onChange={onSwitch}
      />
    </Menu>
  );
}

function AccountMenu({ onShortcuts, onSignOut }: { onShortcuts: () => void; onSignOut: () => void }) {
  const { user, activeOrganization } = useSession();
  const navigate = useNavigate();
  const [theme, setTheme] = usePreference(themePreference);
  return (
    <Menu
      button={{ variant: "quiet", className: "max-md:min-w-[44px]" }}
      trigger={
        <>
          <PersonIcon />
          <span className="max-w-40 truncate max-md:sr-only">
            <span className="sr-only">Account of</span>{" "}
            {user.displayName}
          </span>
        </>
      }
    >
      <p className="max-w-64 px-2 pt-1 pb-0.5 text-small text-ink-2 wrap-anywhere">
        {user.email}
        {activeOrganization !== undefined && `, ${roleLabels[activeOrganization.role]} in ${activeOrganization.name}`}
      </p>
      <MenuItem
        text={accountPage.label}
        onSelect={() => {
          void navigate(accountPage.to);
        }}
      />
      <MenuSeparator />
      <MenuChoice label="Theme" value={theme} options={themeOptions} onChange={setTheme} />
      <MenuSeparator />
      <MenuItem text="Keyboard shortcuts" onSelect={onShortcuts} />
      <MenuItem text="Sign out" onSelect={onSignOut} />
    </Menu>
  );
}

/** Pages that begin something new. */
const findingPages = [
  { label: "Import findings", to: "/cases/import" },
  { label: "Add a finding", to: "/cases/new" },
];

/** Actions that open the form of a page. */
const forms: readonly { label: string; to: string; permission: Permission }[] = [
  { label: "Add a domain", to: "/domains", permission: "domain.manage" },
  { label: "Create an evidence pack", to: "/evidence/packs", permission: "pack.export" },
  { label: "Download a checkpoint", to: "/evidence/keys", permission: "ledger.issue_checkpoint" },
  { label: "Enrol a vantage point", to: "/vantage-points", permission: "vantage.manage" },
  { label: "Change the policy", to: "/policy/edit", permission: "policy.manage" },
  { label: "Add a person", to: "/members", permission: "member.manage" },
  { label: "Create an API key", to: "/api-keys", permission: "api_key.manage" },
  { label: "Create an organisation", to: "/organizations", permission: "organization.create" },
];

interface PaletteProps {
  onClose: () => void;
  onShortcuts: () => void;
  onSignOut: () => void;
  onSwitch: (organizationId: string) => void;
}

function Palette({ onClose, onShortcuts, onSignOut, onSwitch }: PaletteProps) {
  const session = useSession();
  const navigate = useNavigate();
  const [theme, setTheme] = usePreference(themePreference);
  const { permissions, organizations, activeOrganization } = session;
  const pageCommands = useContext(CurrentPageCommands);
  // Those of the page from which the palette was opened.
  const [ofPage] = useState(() => pageCommands.list());
  const startPages = permitted([casesPage], session);
  const canAdd = permissions.includes("finding.create");
  const pages = [
    ...(startPages.length > 0 ? startPages : [homePage]),
    ...permitted([domainsPage, ...evidencePages, vantagesPage, ...settingsPages], session),
    accountPage,
  ];
  const commands: Command[] = [
    ...ofPage.map((command): Command => ({ id: `here ${command.label}`, kind: "Action", ...command })),
    ...pages.map(({ label, to }): Command => ({ id: to, kind: "Page", label, run: () => void navigate(to) })),
    ...(startPages.length > 0 ? views.slice(1) : []).map(({ id, label }): Command => {
      const to = `/cases?view=${id}`;
      return { id: to, kind: "Page", label: `Cases: ${label}`, run: () => void navigate(to) };
    }),
    ...(canAdd ? findingPages : []).map(
      ({ label, to }): Command => ({ id: to, kind: "Action", label, run: () => void navigate(to) }),
    ),
    ...forms
      .filter(({ permission }) => permissions.includes(permission))
      .map(({ label, to }): Command => ({ id: `${to} form`, kind: "Action", label, run: () => void navigate(to, { state: openForm }) })),
    ...organizations
      .filter(({ id }) => id !== activeOrganization?.id)
      .map((organization): Command => ({
        id: organization.id,
        kind: "Action",
        label: `Switch to ${nameAmong(organizations, organization)}`,
        run: () => {
          onSwitch(organization.id);
        },
      })),
    ...themeOptions
      .filter(({ value }) => value !== theme)
      .map(({ value, label }): Command => ({
        id: `theme ${value}`,
        kind: "Action",
        label: value === "system" ? "Use the theme of the system" : `Use the ${label.toLowerCase()} theme`,
        run: () => {
          setTheme(value);
        },
      })),
    { id: "shortcuts", kind: "Action", label: "Show the keyboard shortcuts", run: onShortcuts },
    { id: "sign-out", kind: "Action", label: "Sign out", run: onSignOut },
  ];
  const [text, setText] = useState("");
  const cases = useFoundCases(text, startPages.length > 0);
  return (
    <CommandPalette
      commands={commands}
      found={cases.map(
        (c): Command => ({ kind: "Case", id: c.id, label: `${titleOf(c)}, ${c.hostname}`, run: () => void navigate(`/cases/${c.id}`) }),
      )}
      withCases={startPages.length > 0}
      onText={setText}
      onClose={onClose}
    />
  );
}
