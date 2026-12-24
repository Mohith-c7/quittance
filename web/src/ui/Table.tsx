import type { ReactNode } from "react";

export interface Column<T> {
  header: string;
  /** Hides the header visually, for a column of buttons. */
  headerHidden?: boolean;
  cell: (row: T) => ReactNode;
}

interface TableProps<T> {
  label: string;
  columns: readonly Column<T>[];
  rows: readonly T[];
  rowKey: (row: T) => string;
}

/**
 * A data table. On a narrow screen every row becomes a block of labelled values, because scrolling sideways
 * would separate values from the row they belong to. The roles are explicit since browsers drop those of
 * table elements that are displayed as blocks.
 */
export function Table<T>({ label, columns, rows, rowKey }: TableProps<T>) {
  return (
    <table
      role="table"
      aria-label={label}
      className="w-full border-collapse rounded border border-slate-300 bg-white text-left text-sm max-lg:block"
    >
      <thead role="rowgroup" className="bg-slate-100 max-lg:sr-only">
        <tr role="row">
          {columns.map((column) => (
            <th
              key={column.header}
              role="columnheader"
              scope="col"
              className="border-b border-slate-300 px-3 py-2 text-xs font-semibold whitespace-nowrap text-slate-700"
            >
              <span className={column.headerHidden === true ? "sr-only" : ""}>{column.header}</span>
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup" className="max-lg:block">
        {rows.map((row) => (
          <tr
            key={rowKey(row)}
            role="row"
            className="border-b border-slate-200 last:border-b-0 hover:bg-slate-50 max-lg:block max-lg:py-2"
          >
            {columns.map((column) => (
              <td
                key={column.header}
                role="cell"
                className="px-3 py-1.5 align-middle max-lg:grid max-lg:grid-cols-[7rem_minmax(0,1fr)] max-lg:gap-2 max-lg:py-1"
              >
                <span aria-hidden="true" className="text-xs leading-5 text-slate-600 lg:hidden">
                  {column.headerHidden === true ? "" : column.header}
                </span>
                <div className="min-w-0 wrap-anywhere">{column.cell(row)}</div>
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
