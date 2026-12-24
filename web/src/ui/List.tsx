import {
  useInfiniteQuery,
  type InfiniteData,
  type QueryKey,
  type UseInfiniteQueryResult,
} from "@tanstack/react-query";
import type { ReactNode } from "react";

import type { Cursor, Page } from "../api/client";
import { Button } from "./Button";
import { ErrorState, Loading } from "./States";
import { Table, type Column } from "./Table";

/** Loads a list of the server page by page. */
export function useList<T>(queryKey: QueryKey, load: (cursor: Cursor, signal: AbortSignal) => Promise<Page<T>>) {
  return useInfiniteQuery({
    queryKey,
    queryFn: ({ pageParam, signal }) => load(pageParam, signal),
    initialPageParam: undefined as Cursor,
    getNextPageParam: (page) => page.nextCursor,
  });
}

interface ListProps<T> {
  /** What the list contains, in the plural and in lower case. */
  noun: string;
  query: UseInfiniteQueryResult<InfiniteData<Page<T>>>;
  columns: readonly Column<T>[];
  rowKey: (row: T) => string;
  /** Shown when there is nothing. */
  empty: ReactNode;
}

/** A table of everything loaded so far, or the reason why there is none. */
export function List<T>({ noun, query, columns, rowKey, empty }: ListProps<T>) {
  if (query.isPending) return <Loading label={`Loading ${noun}…`} />;
  const error = query.error !== null && (
    <ErrorState
      title={query.data === undefined ? `The ${noun} could not be loaded.` : `The ${noun} below may be out of date.`}
      error={query.error}
      retrying={query.isFetching}
      onRetry={() => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())}
    />
  );
  if (query.data === undefined) return error;
  const rows = query.data.pages.flatMap((page) => page.items);
  return (
    <div className="grid gap-3">
      {error}
      {rows.length === 0 ? empty : <Table label={capitalize(noun)} columns={columns} rows={rows} rowKey={rowKey} />}
      {query.hasNextPage && !query.isFetchNextPageError && (
        <Button
          className="justify-self-center"
          pending={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {query.isFetchingNextPage ? "Loading…" : `Load more ${noun}`}
        </Button>
      )}
    </div>
  );
}

const capitalize = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
