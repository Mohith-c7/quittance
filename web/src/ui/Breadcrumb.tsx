import { Link } from "react-router";

/** The way back to the list that a page belongs to. */
export function Breadcrumb({ to, label, here }: { to: string; label: string; here?: string | undefined }) {
  return (
    <nav aria-label="Breadcrumb" className="mb-1 flex items-center gap-1.5 text-small text-ink-2">
      <Link to={to} className="link max-md:inline-flex max-md:min-h-11 max-md:items-center">
        {label}
      </Link>
      {here !== undefined && (
        <>
          <span aria-hidden="true">/</span>
          <span className="min-w-0 wrap-anywhere">{here}</span>
        </>
      )}
    </nav>
  );
}
