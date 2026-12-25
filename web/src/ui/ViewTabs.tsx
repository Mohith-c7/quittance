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
        <ul className="q-tabs">
          {views.map(({ id, label: name, count, to }) => (
            <li key={id} className="flex">
              <Link
                to={to}
                aria-current={id === current ? "page" : undefined}
                className="q-tab"
              >
                {name}
                {count !== undefined && <span className="q-badge">{formatCount(count)}</span>}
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
        className="q-select w-auto min-w-0 max-md:w-full lg:hidden"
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
