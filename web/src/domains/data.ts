import { useQuery, useQueryClient } from "@tanstack/react-query";

import { getDomain, listDomains, type DomainDetail } from "../api/assets";
import { useOrganizationKey } from "../session/session";

/** The lists of domains, and everything that is derived from them. */
export const useDomainsKey = (...rest: unknown[]) => useOrganizationKey("domains", ...rest);
export const useDomainKey = (id: string | undefined, ...rest: unknown[]) => useOrganizationKey("domain", id, ...rest);

const second = 1000;

/** A domain with its record and its last check. While it is shown, it follows a check that is under way. */
export function useDomainDetail(id: string | undefined) {
  return useQuery({
    queryKey: useDomainKey(id),
    queryFn: ({ signal }) => getDomain(id ?? "", signal),
    enabled: id !== undefined,
    refetchInterval: ({ state }) => {
      const detail = state.data;
      if (detail === undefined) return false;
      const due = detail.nextCheckAt !== undefined && new Date(detail.nextCheckAt).getTime() <= Date.now();
      return detail.runningCheck !== undefined || due ? 3 * second : 60 * second;
    },
  });
}

/** Stores what the server answered. The lists, and the cases that wait for the proof, may be others now. */
export function useStoreDomain() {
  const client = useQueryClient();
  const domainKey = useDomainKey(undefined).slice(0, -1);
  const domainsKey = useDomainsKey();
  return (detail: DomainDetail) => {
    client.setQueryData([...domainKey, detail.domain.id], detail);
    void client.invalidateQueries({ queryKey: domainsKey });
  };
}

/** The first page of the domains: enough to know whether there is one, and whether one is proven. */
export function useFirstDomains(enabled: boolean) {
  return useQuery({
    queryKey: useDomainsKey("first"),
    queryFn: ({ signal }) => listDomains({}, undefined, signal),
    enabled,
  });
}
