import { useQuery } from "@tanstack/react-query";

import { listAllVantages } from "../api/assets";
import { everyPage, listAllMembers, listApiKeys } from "../api/client";
import type { LedgerActor } from "../api/ledger";
import { actorName } from "../cases/words";
import { useOrganizationKey, usePermission, useSession } from "../session/session";
import { isolated } from "../ui/bidi";

/**
 * The ledger has ids, because only admins may see who the members are. This gives names to those that the person may know;
 * the others stay ids, which can still be compared.
 */
export function useActorNames(): (actor: Pick<LedgerActor, "type" | "id">) => string {
  const { user } = useSession();
  const members = useQuery({
    queryKey: useOrganizationKey("all-members"),
    queryFn: ({ signal }) => listAllMembers(signal),
    enabled: usePermission("member.read"),
  });
  const keys = useQuery({
    queryKey: useOrganizationKey("all-api-keys"),
    queryFn: ({ signal }) => everyPage((cursor) => listApiKeys(cursor, signal)),
    enabled: usePermission("api_key.read"),
  });
  const vantages = useVantageNames();
  return ({ type, id }) => {
    if (type === "user" && id === user.id) return "You";
    const name = {
      system: undefined,
      user: members.data?.find(({ userId }) => userId === id)?.displayName,
      api_key: keys.data?.find((key) => key.id === id)?.name,
      vantage: vantages(id),
    }[type];
    return actorName({ type, id, ...(name !== undefined && { name }) });
  };
}

/** The name of a vantage point by its id, if it is known here. */
export function useVantageNames(): (id: string) => string | undefined {
  const { data } = useQuery({
    queryKey: useOrganizationKey("all-vantages"),
    queryFn: ({ signal }) => listAllVantages(signal),
    enabled: usePermission("vantage.read"),
  });
  return (id) => {
    const name = data?.find((vantage) => vantage.id === id)?.name;
    return name === undefined ? undefined : isolated(name);
  };
}
