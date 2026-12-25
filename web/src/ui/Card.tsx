import type { ReactNode } from "react";

interface CardTitleProps {
  title: ReactNode;
  note?: ReactNode;
}

/** The title of a card with a sentence about it. Alone only in the summary of a card that folds. */
export function CardTitle({ title, note }: CardTitleProps) {
  return (
    <div className="q-stack gap-1">
      <h2 className="q-h3 wrap-anywhere">{title}</h2>
      {note !== undefined && <div className="q-text-s q-subtle wrap-anywhere">{note}</div>}
    </div>
  );
}

interface CardProps extends CardTitleProps {
  /** The name of the region, where it is not the title alone. Null for a card whose content is the region, without the title. */
  label?: string | null;
  /** At the right of the title. */
  actions?: ReactNode;
  /** The content reaches the edges, as a table does. */
  flush?: boolean;
  foot?: ReactNode;
  /** Where a link leads that chooses what the card shows. It gets the focus then. */
  anchor?: string;
  className?: string;
  children: ReactNode;
}

/** A titled part of a page. */
export function Card({ title, label, note, actions, flush = false, foot, anchor, className = "", children }: CardProps) {
  return (
    <section
      {...(anchor !== undefined && { id: anchor, tabIndex: -1 })}
      aria-label={label === undefined && typeof title === "string" ? title : (label ?? undefined)}
      className={`q-card ${className}`}
    >
      <div className="q-card__head">
        <CardTitle title={title} note={note} />
        {actions}
      </div>
      {flush ? children : <div className="q-card__body">{children}</div>}
      {foot !== undefined && <div className="q-card__foot">{foot}</div>}
    </section>
  );
}
