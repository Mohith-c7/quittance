import { Link, useNavigate } from "react-router";

import { formatCount } from "./clock";

export interface View {
  id: string;
  label: string;
  /** How many entries it shows. Absent while that is not known. */
  count?: number;
  /** The address of the view: it is a stored filter and not another screen. */
  to: string;
}

interface ViewTabsProps {
  label: string;
  views: readonly View[];
  current: string;
}

/** The views of a list with their counts. Below 1024 px they are a select. */
export function ViewTabs({ label, views, current }: ViewTabsProps) {
  const navigate = useNavigate();
  return (
    <>
      <nav aria-label={label} className="max-lg:hidden">
        <ul className="flex flex-wrap gap-0.5">
          {views.map(({ id, label: name, count, to }) => (
            <li key={id}>
              <Link
                to={to}
                aria-current={id === current ? "page" : undefined}
                className="hover-motion flex min-h-7.5 items-center gap-1.5 rounded-control px-2.5 whitespace-nowrap text-ink-2 hover:bg-sunken hover:text-ink aria-[current]:bg-ground aria-[current]:font-bold aria-[current]:text-ink"
              >
                {name}
                {count !== undefined && <span className="font-medium text-ink-2">{formatCount(count)}</span>}
              </Link>
            </li>
          ))}
        </ul>
      </nav>
      <select
        aria-label={label}
        value={current}
        onChange={(event) => {
          const view = views.find(({ id }) => id === event.currentTarget.value);
          if (view !== undefined) void navigate(view.to);
        }}
        className="min-h-control min-w-0 rounded-control border border-line-strong bg-surface px-2 max-md:flex-1 lg:hidden"
      >
        {views.map(({ id, label: name, count }) => (
          <option key={id} value={id}>
            {count === undefined ? name : `${name} (${formatCount(count)})`}
          </option>
        ))}
      </select>
    </>
  );
}
