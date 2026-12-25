import { Link } from "react-router";

/** The way back to the list that a page belongs to. */
export function Breadcrumb({ to, label, here }: { to: string; label: string; here?: string | undefined }) {
  return (
    <nav aria-label="Breadcrumb" className="q-crumbs">
      <ol className="q-breadcrumbs">
        <li>
          <Link to={to}>{label}</Link>
        </li>
        {here !== undefined && (
          <li aria-current="page" className="min-w-0 wrap-anywhere">
            {here}
          </li>
        )}
      </ol>
    </nav>
  );
}
