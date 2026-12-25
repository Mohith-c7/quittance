import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useContext, useEffect, useEffectEvent, useId, useRef, useState } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router";

import { countCases } from "../api/cases";
import { switchOrganization, type Organization, type Permission } from "../api/client";
import { describeError } from "../api/errors";
import { useCasesKey, useFoundCases } from "../cases/data";
import { views } from "../cases/view";
import { titleOf } from "../cases/words";
import { LedgerFooter } from "../ledger/LedgerFooter";
import { usePreference } from "../preference";
import { roleLabels } from "../session/roles";
import { startSession, usePermission, useSession } from "../session/session";
import { useSignOut } from "../session/useSignOut";
import { themeOptions, themePreference } from "../theme";
import { Avatar } from "../ui/Avatar";
import { ButtonLink, IconButton } from "../ui/Button";
import { formatCount } from "../ui/clock";
import { DownIcon, MenuIcon, SearchIcon } from "../ui/icons";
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
  domainsPage,
  evidencePages,
  homePage,
  isAt,
  menuOf,
  overviewPage,
  permitted,
  settingsPages,
  vantagesPage,
} from "./navigation";
import { AddIcon, ChoiceIcon, HelpIcon } from "./navigationIcons";
import { CurrentPageCommands, PageCommands } from "./pageCommands";
import { openForm } from "./requestedForm";
import { ShortcutHelp } from "./ShortcutHelp";

/** The side menu, the top bar and everything else that is there on every page of a signed-in person. */
export function Shell() {
  return (
    <MessagesProvider>
      <Frame />
    </MessagesProvider>
  );
}

function Frame() {
  const session = useSession();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const [overlay, setOverlay] = useState<"palette" | "shortcuts" | null>(null);
  // On a narrow screen the side menu is open only on the page where the person opened it.
  const [openOn, setOpenOn] = useState<string | null>(null);
  const open = openOn === pathname;
  const menuButton = useRef<HTMLButtonElement>(null);
  const side = useRef<HTMLDivElement>(null);
  const main = useRef<HTMLElement>(null);
  const organization = useSwitchOrganization();
  const signOut = useLeave();

  // Following a link replaces the page without the browser noticing, so put the focus where a new page starts.
  const previous = useRef(pathname);
  useEffect(() => {
    if (previous.current !== pathname && !isModalOpen()) main.current?.focus();
    previous.current = pathname;
  }, [pathname]);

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
  const canAdd = usePermission("finding.create");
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
      <div className="flex min-h-dvh">
        <a
          href="#main"
          className="sr-only z-40 rounded-md border border-border-bold bg-surface px-3.5 py-2.5 focus:not-sr-only focus:absolute focus:top-2 focus:left-2"
        >
          Skip to content
        </a>
        {open && (
          <OpenMenu
            onOpen={() => {
              // The menu comes before its button, so Tab would lead away from what has just opened.
              side.current?.querySelector("a")?.focus();
            }}
            onEscape={() => {
              setOpenOn(null);
              menuButton.current?.focus();
            }}
          />
        )}
        {/* Below 1024 px it begins under the bar, so that the button that opened it can close it. */}
        <div
          id="navigation"
          ref={side}
          onClick={(event) => {
            // Also a link to the page that is open already closes the menu, and the focus must not vanish with it.
            if (!open || !(event.target instanceof Element) || event.target.closest("a") === null) return;
            setOpenOn(null);
            main.current?.focus();
          }}
          className={`q-sidenav w-sidenav max-w-full flex-none overflow-y-auto border-r border-border max-lg:fixed max-lg:top-topbar max-lg:bottom-0 max-lg:left-0 max-lg:z-20 max-lg:shadow-overlay lg:sticky lg:top-0 lg:h-dvh ${open ? "" : "max-lg:hidden"}`}
        >
          {/* The landmark for whose application this is: the product and the organisation. */}
          <header className="grid shrink-0 gap-3">
            <Link to="/" className="q-brand max-lg:min-h-11">
              <Logo />
            </Link>
            <OrganizationSwitcher {...organization} />
          </header>
          <Navigation pathname={pathname} />
          <LedgerFooter />
        </div>
        <div className="flex min-w-0 flex-1 flex-col">
          {/* On a phone the buttons stay as wide as a finger needs, whatever the size of the text: with it they would not fit. */}
          <section aria-label="Tools" className="q-topbar sticky top-0 z-20 h-topbar shrink-0 flex-nowrap py-0">
            <IconButton
              ref={menuButton}
              label="Menu"
              className="-ml-2 shrink-0 max-md:w-[44px] lg:hidden"
              aria-expanded={open}
              aria-controls="navigation"
              onClick={() => {
                setOpenOn(open ? null : pathname);
              }}
            >
              <MenuIcon />
            </IconButton>
            <button
              type="button"
              title={`Go to or do… (${commandKey} K)`}
              onClick={() => {
                setOverlay("palette");
              }}
              className="q-searchbtn max-md:w-[44px] max-md:flex-none max-md:justify-center max-md:px-0"
            >
              <SearchIcon />
              <span className="truncate max-md:sr-only">Go to or do…</span>
              <kbd className="q-kbd max-md:hidden">{commandKey} K</kbd>
            </button>
            <div className="q-topbar__actions shrink-0">
              {canAdd && (
                <ButtonLink to={addFindingPage.to} variant="primary" className="max-md:w-[44px] max-md:px-0">
                  <AddIcon />
                  <span className="max-md:sr-only">{addFindingPage.label}</span>
                </ButtonLink>
              )}
              {/* A phone has no keys. The account menu still has the list. */}
              <IconButton label="Keyboard shortcuts" shortcut="?" className="max-md:hidden" onClick={showShortcuts}>
                <HelpIcon />
              </IconButton>
              <AccountMenu onShortcuts={showShortcuts} onSignOut={signOut} />
            </div>
          </section>
          <main id="main" ref={main} tabIndex={-1} className="flex min-w-0 flex-1 flex-col px-gutter pt-6 pb-12 outline-none">
            {activeOrganization === undefined && (
              <div className="mb-4">
                <Notice tone="info">
                  {organizations.length === 0
                    ? "You are not a member of any organisation."
                    : "No organisation is chosen. Choose one in the side menu."}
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
        </div>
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

/** What happens while the side menu lies over the page: it gets the focus once, and Escape closes it. */
function OpenMenu({ onOpen, onEscape }: { onOpen: () => void; onEscape: () => void }) {
  const opened = useEffectEvent(onOpen);
  useEffect(() => {
    opened();
  }, []);
  useEscape(onEscape);
  return null;
}

/** How many cases wait for this person. The question is that of the cases page as it opens, so it is asked once for both. */
function useYourMove(): number | undefined {
  const filter = { view: "open" };
  return useQuery({
    queryKey: useCasesKey("counts", filter),
    queryFn: ({ signal }) => countCases(filter, signal),
    enabled: usePermission("case.read"),
    refetchInterval: 60_000,
  }).data?.views.yours;
}

function Navigation({ pathname }: { pathname: string }) {
  const session = useSession();
  const yours = useYourMove();
  const id = useId();
  return (
    <nav aria-label="Main" className="q-nav">
      {menuOf(session).map(({ heading, pages }) => (
        <div key={heading ?? ""}>
          {/* No heading of the page: those begin with the page itself. */}
          {heading !== undefined && (
            <p id={`${id}-${heading}`} className="q-nav__heading">
              {heading}
            </p>
          )}
          <ul aria-labelledby={heading === undefined ? undefined : `${id}-${heading}`} className="grid gap-0.5">
            {pages.map((page) => {
              const count = page === casesPage ? yours : undefined;
              return (
                <li key={page.to}>
                  <Link
                    to={page.to}
                    aria-current={isAt(page, pathname) ? "page" : undefined}
                    aria-describedby={count === undefined ? undefined : `${id}-count`}
                    className="q-nav__item max-lg:min-h-11 forced-colors:aria-[current=page]:underline"
                  >
                    <page.Icon />
                    <span className="min-w-0 truncate">{page.label}</span>
                    {count !== undefined && (
                      <span aria-hidden="true" className="q-badge">
                        {formatCount(count)}
                      </span>
                    )}
                  </Link>
                  {/* The bare number says nothing to whoever does not see it as a badge. */}
                  {count !== undefined && (
                    <span id={`${id}-count`} hidden>
                      Your move: {formatCount(count)}
                    </span>
                  )}
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );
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
  const role = useId();
  const name = activeOrganization === undefined ? "No organisation" : nameAmong(organizations, activeOrganization);
  const avatar = activeOrganization !== undefined && <Avatar name={activeOrganization.name} square />;
  // Without an active organisation even a single one must be offered: that is the way into it.
  if (organizations.length === 0 || (activeOrganization !== undefined && organizations.length < 2)) {
    return (
      <div className="q-orgswitch cursor-default hover:bg-surface">
        {avatar}
        <div className="q-orgswitch__name">
          <p className="truncate">{name}</p>
          {activeOrganization !== undefined && <small>{roleLabels[activeOrganization.role]}</small>}
        </div>
      </div>
    );
  }
  return (
    <Menu
      align="start"
      button={{
        variant: "quiet",
        pending,
        // It has two lines, so the height and the shape are those of the box and not those of a button.
        className: "q-orgswitch h-auto justify-start rounded-lg border-border bg-surface p-2 text-text hover:bg-surface-hover",
        "aria-describedby": activeOrganization === undefined ? undefined : role,
      }}
      trigger={
        <>
          {avatar}
          <span className="q-orgswitch__name">
            {/* The visible text is part of the name, so that it works with speech input. */}
            <span className="truncate">
              <span className="sr-only">Switch organisation. Now:</span>{" "}
              {name}
            </span>
            {activeOrganization !== undefined && (
              // It describes the button and is no part of its name.
              <small id={role} aria-hidden="true">
                {roleLabels[activeOrganization.role]}
              </small>
            )}
          </span>
          <ChoiceIcon />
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
      button={{ variant: "quiet", className: "max-md:w-[44px] max-md:px-0" }}
      trigger={
        <>
          <Avatar name={user.displayName} />
          <span className="sr-only">Account of {user.displayName}</span>
          <span className="max-md:hidden">
            <DownIcon />
          </span>
        </>
      }
    >
      <p className="q-text-s q-subtle max-w-64 px-3 py-1.5 wrap-anywhere">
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
const addFindingPage = { label: "Add a finding", to: "/cases/new" };
const findingPages = [{ label: "Import findings", to: "/cases/import" }, addFindingPage];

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
  const startPages = permitted([overviewPage, casesPage], session);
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
