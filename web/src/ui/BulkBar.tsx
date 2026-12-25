import { Button } from "./Button";
import { formatCount } from "./clock";

export interface BulkAction {
  /** Such as "Claim fix". */
  label: string;
  /** "Assign owner to 5", but "Claim fix for 2 of 5". */
  preposition?: "for" | "to" | "on";
  /** To how many of the selected entries it applies. */
  applies: number;
  onSelect: () => void;
}

interface BulkBarProps {
  /** One entry and several, such as ["case", "cases"]. */
  nouns: readonly [string, string];
  count: number;
  /** The mix of what is selected, such as "2 Confirmed, 1 New". */
  mix: string;
  /** Each opens a preview and never writes by itself. */
  actions: readonly BulkAction[];
  onClear: () => void;
}

/** What can be done with the selected rows. It lies above the end of the page while rows are selected. */
export function BulkBar({ nouns, count, mix, actions, onClear }: BulkBarProps) {
  if (count === 0) return null;
  return (
    <div
      role="region"
      aria-label="Bulk actions"
      className="q-bulkbar sticky bottom-3 z-10"
    >
      <p role="status" className="q-strong">
        {formatCount(count)} {nouns[count === 1 ? 0 : 1]} selected
      </p>
      <p className="q-text-s">{mix}</p>
      <div className="q-row q-row--wrap q-push">
        {actions
          .filter(({ applies }) => applies > 0)
          .map(({ label, preposition = "for", applies, onSelect }) => (
            <Button key={label} onClick={onSelect}>
              {label} {preposition} {formatCount(applies)}
              {applies < count && ` of ${formatCount(count)}`}
            </Button>
          ))}
        <Button variant="quiet" onClick={onClear}>
          Clear selection
        </Button>
      </div>
    </div>
  );
}
