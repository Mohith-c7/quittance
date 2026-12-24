import { useLayoutEffect, type ReactNode } from "react";

interface PageHeaderProps {
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
}

/** The heading of a page, which is also the title of the browser tab. */
export function PageHeader({ title, description, actions }: PageHeaderProps) {
  // Together with the heading: a page must not be there under the title of the previous one.
  useLayoutEffect(() => {
    document.title = `${title} · Quittance`;
  }, [title]);
  return (
    <div className="mb-4 flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
      <div className="min-w-0 flex-1 basis-72">
        <h1 className="wrap-anywhere">{title}</h1>
        {description !== undefined && <p className="mt-1 max-w-prose text-ink-2">{description}</p>}
      </div>
      {actions !== undefined && <div className="flex flex-wrap gap-2">{actions}</div>}
    </div>
  );
}
