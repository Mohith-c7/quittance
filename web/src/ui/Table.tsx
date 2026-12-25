import type { ReactNode } from "react";

import { Skeleton } from "./States";

export interface Column<T> {
  header: string;
  /** Hides the header visually, for a column of buttons. */
  headerHidden?: boolean;
  /**
   * For values that may take several lines: names and sentences are wide, a column of email addresses keeps most of
   * them on one line where the table has the room, codes can break anywhere, and network addresses have one line where the
   * panel stands beside the table. All other values break between words, and only if they must.
   */
  wide?: boolean | "email" | "code" | "address";
  /** Gives way where the panel of the selected row lies beside the table, because the panel shows it. */
  inPanel?: boolean;
  /**
   * Leaves out the column where the table has little room, because another cell or the panel has the value. It goes by the
   * width of the table and not of the window, which the side menu shares.
   */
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

const fromStyle = { lg: "md:@max-[54rem]/frame:hidden", xl: "md:@max-[66rem]/frame:hidden" };

// Most email addresses fit on one line where there is room for it, also in a wide font. Limited in px, so that larger
// text does not need more.
const widthStyle = (wide: Column<unknown>["wide"]) => {
  switch (wide) {
    case true:
      return "wrap-anywhere md:min-w-[100px] md:@min-[66rem]/frame:min-w-[144px]";
    case "email":
      return "wrap-anywhere md:min-w-[128px] md:@min-[43rem]/frame:min-w-[min(24.5ch,208px)]";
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
 * words, which needs more.
 */
const oneLineStyle =
  "md:has-[>div>time:only-child[data-length='12']]:w-[calc(10.5ch+2*var(--cell)+0.25rem)] md:has-[>div>time:only-child[data-length='13']]:w-[calc(11.5ch+2*var(--cell)+0.25rem)] md:has-[>div>time:only-child[data-length='17']]:w-[calc(15.2ch+2*var(--cell)+0.25rem)] md:has-[>div>time:only-child[data-length='18']]:w-[calc(16.2ch+2*var(--cell)+0.25rem)]";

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
    <div className="q-frame">
      <div className="q-tablewrap">
        <table role="table" aria-label={label} className="q-table q-table--sticky max-md:block">
          <thead role="rowgroup" className="max-md:sr-only">
            <tr role="row">
              {columns.map((column) => (
                <th
                  key={column.header}
                  role="columnheader"
                  scope="col"
                  className={`md:@max-[54rem]/frame:whitespace-normal ${hidden(column)}`}
                >
                  <span className={column.headerHidden === true ? "sr-only" : ""}>{column.header}</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody role="rowgroup" className="max-md:block">
            {instead !== undefined && (
              <tr role="row" className="q-table__instead max-md:block">
                <td role="cell" colSpan={columns.length} className="max-md:block max-md:h-auto">
                  {instead}
                </td>
              </tr>
            )}
            {loading &&
              [0, 1, 2, 3, 4].map((row) => (
                <tr key={row} aria-hidden="true" className="border-border max-md:flex max-md:h-row max-md:items-center max-md:px-4 max-md:not-last:border-b">
                  {columns.map((column, index) => (
                    <td
                      key={column.header}
                      className={`max-md:not-first:hidden max-md:h-auto max-md:w-full max-md:border-0 max-md:p-0 ${hidden(column)}`}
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
                  data-selected={selected ? "" : undefined}
                  onClick={
                    selection &&
                    ((event) => {
                      // A link or a button in the row does what it says, and text can be selected to copy it.
                      if (event.target instanceof Element && event.target.closest("a, button, input") !== null) return;
                      if (window.getSelection()?.isCollapsed === false) return;
                      selection.onSelect(row);
                    })
                  }
                  className={`border-border max-md:flex max-md:flex-wrap max-md:items-baseline max-md:gap-x-4 max-md:gap-y-1 max-md:px-4 max-md:py-3 max-md:not-last:border-b ${
                    selection === undefined ? "" : "cursor-pointer"
                  } ${selected ? "max-md:bg-surface-selected" : ""}`}
                >
                  {columns.map((column) => (
                    <td
                      key={column.header}
                      role="cell"
                      className={`max-md:h-auto max-md:min-w-0 max-md:border-0 max-md:bg-transparent max-md:p-0 ${oneLineStyle} ${recordStyle[column.record ?? "row"]} ${hidden(column)}`}
                    >
                      {(column.record === undefined || column.record === "labelled") && (
                        <span aria-hidden="true" className={`text-text-subtle md:hidden ${column.record === undefined ? "q-text-s" : ""}`}>
                          {column.headerHidden === true ? "" : column.header}
                        </span>
                      )}
                      <div className={`min-w-0 ${widthStyle(column.wide)}`}>{column.cell(row)}</div>
                    </td>
                  ))}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}
