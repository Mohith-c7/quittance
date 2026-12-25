import type { ReactNode } from "react";

import { Skeleton } from "./States";

export interface Column<T> {
  header: string;
  /** Hides the header visually, for a column of buttons. */
  headerHidden?: boolean;
  /**
   * For values that may take several lines: names and sentences are wide, a column of email addresses keeps most of
   * them on one line from 1024 px, codes can break anywhere, and network addresses have one line where the panel stands
   * beside the table. All other values break between words, and only if they must.
   */
  wide?: boolean | "email" | "code" | "address";
  /** Gives way where the panel of the selected row lies beside the table, because the panel shows it. */
  inPanel?: boolean;
  /** Leaves out the column where there is little room, because another cell or the panel has the value. */
  from?: "lg" | "xl";
  /**
   * Its place in the record that a row becomes on a phone. The title comes first, with `end` at its right and `line`
   * below it. The facts follow each other, and `labelled` ones with their header. `none` leaves it out, because the
   * panel has it. Without this it is a label and a value on a line of their own.
   */
  record?: "title" | "end" | "line" | "fact" | "labelled" | "none";
  cell: (row: T) => ReactNode;
}

/** Rows that open a panel. Each also needs a link or a button in one of its cells, for the keyboard. */
export interface Selection<T> {
  /** The key of the selected row, or null. */
  selected: string | null;
  onSelect: (row: T) => void;
}

export interface TableProps<T> {
  label: string;
  columns: readonly Column<T>[];
  rows: readonly T[];
  rowKey: (row: T) => string;
  selection?: Selection<T> | undefined;
  /** Takes the place of the rows. The head stays. */
  instead?: ReactNode;
  /** Shows still rows until the real ones arrive. */
  loading?: boolean;
}

/** At the left of the selected row. A row itself cannot have it: what is not a cell would become one. */
const selectedBar =
  "first:relative md:first:before:absolute md:first:before:inset-y-0 md:first:before:left-0 md:first:before:w-0.75 md:first:before:bg-accent";

const fromStyle = { lg: "md:max-lg:hidden", xl: "md:max-xl:hidden" };

// Most email addresses fit on one line where there is room for it, also in a wide font. Limited in px, so that larger
// text does not need more.
const widthStyle = (wide: Column<unknown>["wide"]) => {
  switch (wide) {
    case true:
      return "wrap-anywhere md:min-w-[128px] xl:min-w-[160px]";
    case "email":
      return "wrap-anywhere md:min-w-[128px] lg:min-w-[min(24.5ch,208px)] xl:min-w-[208px]";
    case "code":
      return "wrap-anywhere md:min-w-[112px]";
    case "address":
      return "max-md:wrap-anywhere md:min-w-[112px] 2xl:whitespace-nowrap 2xl:[&_wbr]:hidden";
    default:
      return "max-md:wrap-anywhere";
  }
};

/**
 * What stays on one line for as long as the table fits: a column with a width of its own gets it before the others get
 * more than they need, and gives way only after them. The widths are in `ch`, so they follow the font of the system, and
 * the four of a time are those of its four lengths, from "2 May, 05:31" to "24 May 2025, 05:31": what a column has too
 * much, the names beside it lack. Neither a day alone has one, because it never breaks, nor a time among other
 * words, which needs more. The longest label of a state takes 15 beside its icon.
 */
const oneLineStyle =
  "md:has-[>div>time:only-child[data-length='12']]:w-[calc(10.5ch+16px)] md:has-[>div>time:only-child[data-length='13']]:w-[calc(11.5ch+16px)] md:has-[>div>time:only-child[data-length='17']]:w-[calc(15.2ch+16px)] md:has-[>div>time:only-child[data-length='18']]:w-[calc(16.2ch+16px)] md:has-[[data-state]]:w-[calc(15ch+1.5rem+16px)]";

const recordStyle = {
  title: "max-md:block max-md:flex-1 max-md:basis-[60%]",
  end: "max-md:order-1 max-md:block max-md:shrink-0",
  line: "max-md:order-2 max-md:block max-md:basis-full",
  fact: "max-md:order-3 max-md:block",
  labelled: "max-md:order-3 max-md:flex max-md:gap-1.5",
  none: "max-md:hidden",
  row: "max-md:order-2 max-md:grid max-md:basis-full max-md:grid-cols-[6.5rem_minmax(0,1fr)] max-md:items-baseline max-md:gap-3",
};

/**
 * A data table. On a phone every row becomes a record, because scrolling sideways would separate values from the row
 * they belong to. The roles are explicit since browsers drop those of table elements that are displayed as blocks.
 */
export function Table<T>(props: TableProps<T>) {
  const { label, columns, rows, rowKey, selection, instead, loading = false } = props;
  const besidePanel = selection !== undefined && selection.selected !== null;
  const hidden = ({ inPanel, from }: Column<T>) =>
    `${from === undefined ? "" : fromStyle[from]} ${inPanel === true && besidePanel ? "2xl:hidden" : ""}`;
  return (
    // The tint of a row begins a little before its text, which stays in line with the heading of the page. The space
    // between the columns is in px: larger text needs the room for itself.
    <table
      role="table"
      aria-label={label}
      className="border-collapse text-left max-md:block md:-ml-[8px] md:w-[calc(100%+8px)]"
    >
      <thead role="rowgroup" className="max-md:sr-only">
        <tr role="row">
          {columns.map((column) => (
            <th
              key={column.header}
              role="columnheader"
              scope="col"
              className={`sticky top-bar z-5 h-8 border-b border-line bg-surface px-[8px] text-small font-medium text-ink-2 lg:whitespace-nowrap ${hidden(column)}`}
            >
              <span className={column.headerHidden === true ? "sr-only" : ""}>{column.header}</span>
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup" className="max-md:block max-md:border-t max-md:border-line">
        {instead !== undefined && (
          <tr role="row" className="max-md:block">
            <td role="cell" colSpan={columns.length} className="max-md:block">
              {instead}
            </td>
          </tr>
        )}
        {loading &&
          [0, 1, 2, 3, 4].map((row) => (
            <tr key={row} aria-hidden="true" className="border-b border-line max-md:flex max-md:h-row max-md:items-center">
              {columns.map((column, index) => (
                <td
                  key={column.header}
                  className={`h-row px-[8px] max-md:not-first:hidden max-md:h-auto max-md:w-full max-md:px-0 ${hidden(column)}`}
                >
                  <Skeleton index={row + index} />
                </td>
              ))}
            </tr>
          ))}
        {rows.map((row) => {
          const key = rowKey(row);
          const selected = selection?.selected === key;
          return (
            <tr
              key={key}
              role="row"
              onClick={
                selection &&
                ((event) => {
                  // A link or a button in the row does what it says, and text can be selected to copy it.
                  if (event.target instanceof Element && event.target.closest("a, button, input") !== null) return;
                  if (window.getSelection()?.isCollapsed === false) return;
                  selection.onSelect(row);
                })
              }
              className={`border-b border-line max-md:flex max-md:flex-wrap max-md:items-baseline max-md:gap-x-4 max-md:gap-y-0.5 max-md:py-3 ${
                selection === undefined ? "" : "cursor-pointer"
              } ${selected ? "bg-accent-soft forced-colors:outline" : "md:hover:bg-sunken"}`}
            >
              {columns.map((column) => (
                <td
                  key={column.header}
                  role="cell"
                  className={`h-row px-[8px] py-0.5 align-middle max-md:h-auto max-md:min-w-0 max-md:p-0 md:max-lg:h-12.5 ${oneLineStyle} ${recordStyle[column.record ?? "row"]} ${selected ? selectedBar : ""} ${hidden(column)}`}
                >
                  {(column.record === undefined || column.record === "labelled") && (
                    <span aria-hidden="true" className={`text-ink-2 md:hidden ${column.record === undefined ? "text-small" : ""}`}>
                      {column.headerHidden === true ? "" : column.header}
                    </span>
                  )}
                  <div className={`min-w-0 ${widthStyle(column.wide)}`}>
                    {column.cell(row)}
                  </div>
                </td>
              ))}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
