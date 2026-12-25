import { keepPreviousData, useMutation, useQuery, useQueryClient, type InfiniteData } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { actOnCase, findCases, getCase, type Case, type CaseActionName, type CaseDetail, type NextStep } from "../api/cases";
import type { Page } from "../api/client";
import { useOrganizationKey } from "../session/session";

/** Everything that depends on the state of cases: the lists, the numbers and what the palette finds. */
export const useCasesKey = (...rest: unknown[]) => useOrganizationKey("cases", ...rest);

const useCaseKey = (id: string | undefined) => useOrganizationKey("case", id);

const second = 1000;

/** A case with everything on its page. While it is shown, it follows what the checks find. */
export function useCaseDetail(id: string | undefined) {
  return useQuery({
    queryKey: useCaseKey(id),
    queryFn: ({ signal }) => getCase(id ?? "", signal),
    enabled: id !== undefined,
    refetchInterval: ({ state }) => untilNextLook(state.data?.case.nextStep, Date.now()),
  });
}

/** How long the page of a case waits before it reads the case again: until its check is due, and at most a minute. */
export function untilNextLook(step: NextStep | undefined, now: number): number {
  if (step?.actor !== "check") return 60 * second;
  const left = step.running ? 0 : step.at === undefined ? Infinity : new Date(step.at).getTime() - now;
  return Math.min(Math.max(left, 5 * second), 60 * second);
}

/**
 * How long an open list waits before it reads its rows and numbers again: until the first check of a row is due. A case that is
 * not in the list says nothing about itself, so it never waits long. Each page of the list is a question of its own, and a long
 * list asks less often.
 */
export function untilNextLookAtList(rows: readonly Pick<Case, "nextStep">[], now: number): number {
  const pages = Math.max(1, Math.ceil(rows.length / 100));
  const first = Math.min(30 * second, ...rows.map(({ nextStep }) => untilNextLook(nextStep, now)));
  return Math.max(first, pages * 5 * second);
}

/** Stores what the server answered, so that every view shows the case as it is now. */
export function useStoreCase() {
  const client = useQueryClient();
  const casesKey = useCasesKey();
  const caseKey = useCaseKey(undefined).slice(0, -1);
  return (detail: CaseDetail) => {
    const { case: changed } = detail;
    client.setQueryData([...caseKey, changed.id], detail);
    client.setQueriesData<InfiniteData<Page<Case>>>({ queryKey: [...casesKey, "list"] }, (list) =>
      list && {
        ...list,
        pages: list.pages.map((page) => ({ ...page, items: page.items.map((c) => (c.id === changed.id ? changed : c)) })),
      },
    );
    // Its group, its place and the numbers can be others now.
    void client.invalidateQueries({ queryKey: casesKey });
    void client.invalidateQueries({ queryKey: [...caseKey, changed.id, "more"] });
  };
}

/** Reads every view of the cases again, after acts whose outcome does not tell what the cases are now. */
export function useRefreshCases() {
  const client = useQueryClient();
  const casesKey = useCasesKey();
  const caseKey = useCaseKey(undefined).slice(0, -1);
  return () => {
    void client.invalidateQueries({ queryKey: casesKey });
    void client.invalidateQueries({ queryKey: caseKey });
  };
}

/** Reads a case again after the server has said that it changed, or has not said what happened. */
export function useRefreshCase() {
  const client = useQueryClient();
  const store = useStoreCase();
  const caseKey = useCaseKey(undefined).slice(0, -1);
  return async (id: string): Promise<CaseDetail> => {
    const detail = await client.query({
      queryKey: [...caseKey, id],
      queryFn: ({ signal }) => getCase(id, signal),
      staleTime: 0,
    });
    store(detail);
    return detail;
  };
}

export function useCaseAction(action: CaseActionName) {
  const store = useStoreCase();
  return useMutation({
    mutationFn: (about: Pick<Case, "id" | "version">) => actOnCase(action, about),
    onSuccess: store,
  });
}

/** Fewer characters match almost everything. */
const shortestSearch = 2;

/** A few cases for the text in the palette, once it has not changed for a moment. */
export function useFoundCases(text: string, allowed: boolean): readonly Case[] {
  const [settled, setSettled] = useState("");
  useEffect(() => {
    const timer = setTimeout(() => {
      setSettled(text.trim());
    }, 200);
    return () => {
      clearTimeout(timer);
    };
  }, [text]);
  const enabled = allowed && settled.length >= shortestSearch;
  const { data } = useQuery({
    queryKey: useCasesKey("found", settled),
    queryFn: ({ signal }) => findCases(settled, 8, signal),
    enabled,
    placeholderData: keepPreviousData,
    gcTime: 0,
  });
  return enabled && text.trim().length >= shortestSearch ? (data ?? []) : [];
}
