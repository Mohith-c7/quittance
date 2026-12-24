import { useSyncExternalStore } from "react";

/** A setting that is kept in this browser and not on the server. */
export interface Preference<T extends string> {
  get: () => T;
  set: (value: T) => void;
  subscribe: (listener: () => void) => () => void;
}

/** The fallback is not stored, so that nothing is kept for a person who has chosen nothing. */
export function preference<T extends string>(key: string, values: readonly T[], fallback: T): Preference<T> {
  const listeners = new Set<() => void>();
  // Used when the browser refuses to store anything. The choice then lasts as long as the page.
  let unstored: T | null = null;
  const read = (): T => {
    if (unstored !== null) return unstored;
    try {
      const stored = localStorage.getItem(key);
      return values.find((value) => value === stored) ?? fallback;
    } catch {
      return fallback;
    }
  };
  return {
    get: read,
    set: (value) => {
      try {
        if (value === fallback) localStorage.removeItem(key);
        else localStorage.setItem(key, value);
        unstored = null;
      } catch {
        unstored = value;
      }
      for (const listener of listeners) listener();
    },
    subscribe: (listener) => {
      // Another tab or window has changed it.
      const onStorage = (event: StorageEvent) => {
        if (event.key === key || event.key === null) listener();
      };
      listeners.add(listener);
      window.addEventListener("storage", onStorage);
      return () => {
        listeners.delete(listener);
        window.removeEventListener("storage", onStorage);
      };
    },
  };
}

export function usePreference<T extends string>({ get, set, subscribe }: Preference<T>): [T, (value: T) => void] {
  return [useSyncExternalStore(subscribe, get), set];
}
