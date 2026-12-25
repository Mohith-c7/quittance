import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent } from "react";

import { getLedgerHead, listLedgerKeys } from "../api/ledger";
import { useOrganizationKey, usePermission } from "../session/session";

const minute = 60_000;

function useHeadQuery() {
  return {
    queryKey: useOrganizationKey("ledger", "head"),
    queryFn: ({ signal }: { signal: AbortSignal }) => getLedgerHead(signal),
  };
}

/** The last entry of the ledger. */
export const useLedgerHead = (enabled = true) => useQuery({ ...useHeadQuery(), enabled, refetchInterval: minute });

/**
 * For a page that shows this entry: the footer below it must not name an older one as the last. So the last entry is read again
 * as soon as the page has a newer one.
 */
export function useEntryShown(entry: number): void {
  const client = useQueryClient();
  const head = useHeadQuery();
  // It only listens. The footer asks.
  const last = useQuery({ ...head, enabled: usePermission("ledger.read"), staleTime: Infinity }).data;
  const behind = last !== undefined && (last?.seq ?? 0) < entry;
  const readAgain = useEffectEvent(() => void client.invalidateQueries({ queryKey: head.queryKey }));
  useEffect(() => {
    if (behind) readAgain();
  }, [behind, entry]);
}

/** The key that signs the ledger now. */
export const useCurrentKey = (enabled = true) =>
  useQuery({
    queryKey: useOrganizationKey("ledger", "current-key"),
    queryFn: async ({ signal }) => {
      const { items } = await listLedgerKeys(undefined, signal);
      return items.find(({ retiredAtSeq }) => retiredAtSeq === undefined) ?? null;
    },
    enabled,
    // It changes when an admin replaces it, about once in years. Then everything about the ledger is asked for again.
    staleTime: 10 * minute,
  });
