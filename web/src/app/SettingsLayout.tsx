import { useId } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router";

import { useSession } from "../session/session";
import { isAt, keepFocus, permitted, settingsPages } from "./navigation";

/** The pages of the settings, with a list of them on the left; below 1024 px it is a select above the page. */
export function SettingsLayout() {
  const pages = permitted(settingsPages, useSession());
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const hint = useId();
  const current = pages.find((page) => isAt(page, pathname))?.to;
  // Somebody without any of the pages has followed a link, and the page says why it is closed.
  if (pages.length === 0) return <Outlet />;
  return (
    <div className="lg:grid lg:grid-cols-[11rem_minmax(0,1fr)] lg:gap-8">
      <nav aria-label="Settings" className="max-lg:hidden">
        <ul className="sticky top-[calc(var(--spacing-bar)+0.75rem)] -ml-2.5 grid gap-0.5">
          {pages.map(({ to, label }) => (
            <li key={to}>
              <Link
                to={to}
                aria-current={to === current ? "page" : undefined}
                className="hover-motion flex min-h-8 items-center rounded-control px-2.5 text-ink-2 hover:bg-sunken hover:text-ink aria-[current]:bg-ground aria-[current]:font-bold aria-[current]:text-ink"
              >
                {label}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <div className="mb-3 lg:hidden">
        <select
          aria-label="Settings page"
          aria-describedby={hint}
          value={current ?? ""}
          onChange={(event) => void navigate(event.currentTarget.value, { state: keepFocus })}
          className="min-h-control w-full rounded-control border border-line-strong bg-surface px-2 md:w-72"
        >
          {/* The address of a page that this person may not open. */}
          {current === undefined && (
            <option value="" disabled>
              Choose a page
            </option>
          )}
          {pages.map(({ to, label }) => (
            <option key={to} value={to}>
              {label}
            </option>
          ))}
        </select>
        <p id={hint} className="sr-only">
          A page opens as soon as it is chosen.
        </p>
      </div>
      <div className="min-w-0">
        <Outlet />
      </div>
    </div>
  );
}
