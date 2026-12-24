import { useQuery } from "@tanstack/react-query";

import { getLedgerHead, listLedgerKeys } from "../api/ledger";
import { useOrganizationKey } from "../session/session";

const minute = 60_000;

/** The last entry of the ledger. */
export const useLedgerHead = (enabled = true) =>
  useQuery({
    queryKey: useOrganizationKey("ledger", "head"),
    queryFn: ({ signal }) => getLedgerHead(signal),
    enabled,
    refetchInterval: minute,
  });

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
