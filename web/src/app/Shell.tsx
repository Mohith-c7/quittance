import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router";

import { switchOrganization, type Permission } from "../api/client";
import { describeError } from "../api/errors";
import { roleLabels } from "../session/roles";
import { startSession, useSession } from "../session/session";
import { useSignOut } from "../session/useSignOut";
import { Button } from "../ui/Button";
import { Menu, MenuChoice } from "../ui/Menu";
import { Notice } from "../ui/Notice";

const pages: { to: string; label: string; permission?: Permission }[] = [
  { to: "/", label: "Home" },
  { to: "/members", label: "Members", permission: "member.read" },
  { to: "/api-keys", label: "API keys", permission: "api_key.read" },
  { to: "/audit-log", label: "Audit log", permission: "audit.read" },
  { to: "/organizations", label: "Organisations", permission: "organization.list" },
];

/** Navigation around every page of a signed-in user. */
export function Shell() {
  const session = useSession();
  const signOut = useSignOut();
  const { pathname } = useLocation();
  // On a narrow screen the navigation is open only on the page where the user opened it.
  const [openOn, setOpenOn] = useState<string | null>(null);
  const open = openOn === pathname;
  const main = useRef<HTMLElement>(null);

  // Following a link replaces the page without the browser noticing, so put the focus where a new page starts.
  const previous = useRef(pathname);
  useEffect(() => {
    if (previous.current !== pathname) main.current?.focus();
    previous.current = pathname;
  }, [pathname]);

  return (
    <div className="min-h-dvh bg-slate-50 text-slate-900 md:grid md:grid-cols-[14rem_minmax(0,1fr)]">
      <a
        href="#main"
        className="sr-only z-50 rounded bg-white px-3 py-2 text-sm focus:not-sr-only focus:absolute focus:top-2 focus:left-2"
      >
        Skip to content
      </a>
      <header className="border-b border-slate-300 bg-white md:sticky md:top-0 md:flex md:h-dvh md:flex-col md:overflow-y-auto md:border-r md:border-b-0">
        <div className="flex items-center justify-between gap-3 px-4 py-3">
          <p className="font-semibold tracking-tight text-accent-700">Quittance</p>
          <Button
            className="md:hidden"
            aria-expanded={open}
            aria-controls="navigation"
            onClick={() => {
              setOpenOn(open ? null : pathname);
            }}
          >
            Menu
          </Button>
        </div>
        <div id="navigation" className={`flex-1 flex-col gap-4 px-3 pb-3 md:flex ${open ? "flex" : "hidden"}`}>
          <OrganizationSwitcher />
          <nav aria-label="Main">
            <ul className="grid gap-0.5">
              {pages
                .filter(({ permission }) => permission === undefined || session.permissions.includes(permission))
                .map(({ to, label }) => (
                  <li key={to}>
                    <NavLink to={to} end={to === "/"} className={linkStyle}>
                      {label}
                    </NavLink>
                  </li>
                ))}
            </ul>
          </nav>
          <div className="mt-auto grid gap-2 border-t border-slate-200 pt-3">
            <NavLink to="/profile" className={linkStyle}>
              <span className="block truncate">{session.user.displayName}</span>
              <span className="block truncate text-xs font-normal">{session.user.email}</span>
            </NavLink>
            <Button
              pending={signOut.isPending}
              onClick={() => {
                signOut.mutate();
              }}
            >
              Sign out
            </Button>
            {signOut.error !== null && <Notice tone="error">{describeError(signOut.error)}</Notice>}
          </div>
        </div>
      </header>
      <main id="main" ref={main} tabIndex={-1} className="min-w-0 px-4 py-5 outline-none sm:px-6">
        {/* The key starts every page afresh in another organisation: open dialogs belong to the previous one. */}
        <div key={session.activeOrganization?.id} className="mx-auto max-w-6xl">
          <Outlet />
        </div>
      </main>
    </div>
  );
}

const linkStyle = ({ isActive }: { isActive: boolean }) =>
  `focus-ring block rounded px-2.5 py-1.5 text-sm ${
    isActive ? "bg-accent-100 font-semibold text-accent-800" : "text-slate-700 hover:bg-slate-100"
  }`;

function OrganizationSwitcher() {
  const { activeOrganization, organizations } = useSession();
  const client = useQueryClient();
  const change = useMutation({
    mutationFn: switchOrganization,
    onSuccess: (session) => startSession(client, session),
  });
  if (organizations.length === 0) {
    return <p className="px-2.5 text-sm text-slate-600">You are not a member of any organisation.</p>;
  }
  const label = (
    <span className="min-w-0 text-left">
      <span className="block truncate font-semibold">{activeOrganization?.name ?? "None"}</span>{" "}
      <span className="block text-xs font-normal text-slate-600">
        {activeOrganization === undefined ? "Choose an organisation" : roleLabels[activeOrganization.role]}
      </span>
    </span>
  );
  // Without an active organisation even a single one must be offered: that is the way into it.
  if (activeOrganization !== undefined && organizations.length < 2) return <div className="px-2.5 text-sm">{label}</div>;
  return (
    <div className="grid gap-2">
      <Menu
        align="start"
        trigger={
          <Button
            className="w-full justify-between"
            pending={change.isPending}
          >
            {/* The visible text is part of the name, so that it works with speech input. */}
            <span className="sr-only">Switch organisation. Now:</span>{" "}
            {label}
            <span aria-hidden="true">▾</span>
          </Button>
        }
      >
        <MenuChoice
          value={activeOrganization?.id ?? ""}
          options={organizations.map(({ id, name }) => ({ value: id, label: name }))}
          onChange={(id) => {
            change.mutate(id);
          }}
        />
      </Menu>
      {change.error !== null && <Notice tone="error">{describeError(change.error)}</Notice>}
    </div>
  );
}
