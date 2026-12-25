import {
  keepPreviousData,
  useInfiniteQuery,
  type InfiniteData,
  type QueryKey,
  type UseInfiniteQueryResult,
} from "@tanstack/react-query";
import { useEffect, useMemo, type ReactNode } from "react";
import { useLocation, useSearchParams } from "react-router";

import type { Cursor, Page } from "../api/client";
import { describeError } from "../api/errors";
import { Button } from "./Button";
import { formatCount } from "./clock";
import { AlertIcon } from "./icons";
import { ErrorState, useDelay } from "./States";
import { Table, type TableProps } from "./Table";

/** The name in the address of how many pages of the list are shown. */
export const pagesParam = "pages";

/**
 * How many pages are loaded without a press, 100 entries each, whatever the address says. The browser asks for them
 * one after another and again when the person comes back to the window, so a link must not make it load a whole log.
 */
const mostPages = 10;

/** What one entry is called and what several are, in lower case, such as ["person", "people"]. */
export type Nouns = readonly [one: string, several: string];

export interface ListQuery<T> {
  rows: readonly T[];
  query: UseInfiniteQueryResult<InfiniteData<Page<T>>>;
  /** Whether pages are still being loaded to find the entry that the address names. */
  seeking: boolean;
  showMore: () => void;
}

interface ListOptions<T> {
  /** The rows of the last question stay until those of the next one are there. */
  keepPrevious?: boolean;
  /**
   * Tells the entry that the address names. Newer ones push it off the first page, so further pages are loaded until it
   * is there.
   */
  sought?: ((row: T) => boolean) | undefined;
  /** How long to wait before the rows are read again, in milliseconds. Without it they are read when somebody comes back to the window. */
  readAgainAfter?: (rows: readonly T[]) => number;
}

/**
 * Loads a list of the server page by page. How many pages are shown is in the address, so that a reload, Back and a
 * shared link show as many.
 */
export function useList<T>(
  queryKey: QueryKey,
  load: (cursor: Cursor, signal: AbortSignal) => Promise<Page<T>>,
  { keepPrevious = false, sought, readAgainAfter }: ListOptions<T> = {},
): ListQuery<T> {
  const [params, setParams] = useSearchParams();
  const { state } = useLocation() as { state: unknown };
  const asked = Number(params.get(pagesParam) ?? 1);
  const wanted = Number.isInteger(asked) ? Math.min(asked, mostPages) : 1;
  const query = useInfiniteQuery({
    queryKey,
    queryFn: ({ pageParam, signal }) => load(pageParam, signal),
    initialPageParam: undefined as Cursor,
    getNextPageParam: (page) => page.nextCursor,
    ...(keepPrevious && { placeholderData: keepPreviousData }),
    ...(readAgainAfter !== undefined && {
      // Not after a failure of the first question: that one is told, and the person asks again.
      refetchInterval: ({ state: { data } }: { state: { data: InfiniteData<Page<T>> | undefined } }) =>
        data !== undefined && readAgainAfter(data.pages.flatMap((page) => page.items)),
    }),
  });
  const { data, hasNextPage, isFetching, isError, fetchNextPage, isPlaceholderData } = query;
  const loaded = data?.pages.length ?? 0;
  // The same array while nothing was loaded, so that a table that remembers its rows does not draw them again.
  const rows = useMemo(() => data?.pages.flatMap((page) => page.items) ?? [], [data]);
  const goesOn = !isPlaceholderData && loaded > 0 && hasNextPage && !isError;
  const seeking = goesOn && loaded < mostPages && sought !== undefined && !rows.some(sought);
  const missing = !isFetching && (seeking || (goesOn && loaded < wanted));
  useEffect(() => {
    if (missing) void fetchNextPage({ cancelRefetch: false });
    // `loaded` too: a fast answer can arrive before React has shown that one was on its way.
  }, [missing, loaded, fetchNextPage]);
  return {
    rows,
    query,
    seeking,
    showMore: () => {
      // Not left to the effect, which stops at any failure so that it does not ask again and again. A press may.
      void fetchNextPage();
      setParams(
        (before) => {
          before.set(pagesParam, String(loaded + 1));
          return before;
        },
        { replace: true, state },
      );
    },
  };
}

interface ListProps<T> extends Pick<TableProps<T>, "columns" | "rowKey" | "selection"> {
  nouns: Nouns;
  list: ListQuery<T>;
  /** Takes the place of the rows when there are none. */
  empty: ReactNode;
  /** Takes the place of the rows when the server refuses the question, for example because of a filter. */
  refused?: ReactNode;
}

/** A table of everything loaded so far. Its head stays when there are no rows, and the reason takes their place. */
export function List<T>({ nouns, list, empty, refused, ...rest }: ListProps<T>) {
  const { rows, query, showMore } = list;
  const [one, several] = nouns;
  const retry = () => void (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch());
  const table = { label: capitalize(several), rows, ...rest };
  if (refused !== undefined) return <Table {...table} rows={[]} instead={refused} />;
  if (query.isPending) {
    return (
      <div className="q-frame">
        <LoadingTable {...table} />
        <p role="status" className="sr-only">
          Loading {several}…
        </p>
      </div>
    );
  }
  if (query.data === undefined) {
    return (
      <Table
        {...table}
        instead={
          <ErrorState
            title={`The ${several} could not be loaded`}
            error={query.error}
            retrying={query.isFetching}
            onRetry={retry}
          />
        }
      />
    );
  }
  return (
    <div className="q-frame">
      {query.error !== null && (
        <div role="alert" className="q-message q-tone-danger m-4 flex-wrap items-start">
          <AlertIcon />
          <p className="min-w-0 flex-1 basis-60 wrap-anywhere">
            <b>
              {query.isFetchNextPageError
                ? `More ${several} could not be loaded.`
                : `The ${several} below may be out of date.`}
            </b>{" "}
            {describeError(query.error)}
          </p>
          <Button size="small" pending={query.isFetching} pendingLabel="Trying…" onClick={retry}>
            Try again
          </Button>
        </div>
      )}
      <Table {...table} instead={rows.length === 0 ? empty : undefined} />
      {/* There before its content, because screen readers announce only what changes in it. */}
      <div className={rows.length > 0 || query.hasNextPage ? "q-card__foot q-pagination" : ""}>
        <p role="status">
          {rows.length > 0 && (
            <>
              {query.hasNextPage && "The first "}
              {formatCount(rows.length)} {rows.length === 1 ? one : several}.
            </>
          )}
        </p>
        {query.hasNextPage && !query.isFetchNextPageError && (
          <Button size="small" pending={query.isFetchingNextPage} pendingLabel="Loading…" onClick={showMore}>
            Show more {several}
          </Button>
        )}
      </div>
    </div>
  );
}

/** The head, and still rows after a moment. Rendered only while a list loads, so that every load has its own moment. */
function LoadingTable<T>(props: TableProps<T>) {
  return <Table {...props} loading={useDelay()} />;
}

const capitalize = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
