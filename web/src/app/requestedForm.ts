import { useEffect, useEffectEvent } from "react";
import { useLocation, useNavigate } from "react-router";

/** The state of a navigation that asks the page it leads to for its form. */
export const openForm = { openForm: true } as const;

/** Opens the form of a page when a command has asked for it, and only once. */
export function useRequestedForm(open: () => void): void {
  const { state, search } = useLocation() as { state: unknown; search: string };
  const navigate = useNavigate();
  const requested = typeof state === "object" && state !== null && "openForm" in state;
  const onRequest = useEffectEvent(() => {
    // Without this a reload would open the form again.
    void navigate({ search }, { replace: true, state: null });
    open();
  });
  useEffect(() => {
    if (requested) onRequest();
  }, [requested]);
}
