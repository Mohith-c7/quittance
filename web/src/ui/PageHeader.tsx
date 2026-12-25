import { useLayoutEffect, type ReactNode } from "react";

interface PageHeaderProps {
  title: string;
  /** Beside the title, for example the state of a case. */
  labels?: ReactNode;
  description?: ReactNode;
  /** A few short facts in a row below the title. */
  facts?: ReactNode;
  actions?: ReactNode;
}

/** The heading of a page, which is also the title of the browser tab. */
export function PageHeader({ title, labels, description, facts, actions }: PageHeaderProps) {
  // Together with the heading: a page must not be there under the title of the previous one.
  useLayoutEffect(() => {
    document.title = `${title} · Quittance`;
  }, [title]);
  return (
    <div className="q-pagehead">
      <div className="q-pagehead__main">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h1 className="q-h1 min-w-0 wrap-anywhere">{title}</h1>
          {labels}
        </div>
        {description !== undefined && <p className="q-subtle q-prose">{description}</p>}
        {facts !== undefined && <div className="q-subtle flex flex-wrap items-center gap-x-4 gap-y-1.5">{facts}</div>}
      </div>
      {actions !== undefined && <div className="q-pagehead__actions">{actions}</div>}
    </div>
  );
}
