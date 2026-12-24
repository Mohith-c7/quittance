import type { ReactNode } from "react";

import { AlertIcon } from "./icons";

/** Tints belong to observations. Everything else, an error of the server included, is neutral. */
const tones = {
  neutral: "bg-ground",
  exposed: "bg-exposed-soft",
  clear: "bg-clear-soft",
  unsure: "bg-unsure-soft",
};

/** A remark that belongs to the page. It is not announced. */
export function Note({ tone = "neutral", children }: { tone?: keyof typeof tones; children: ReactNode }) {
  return <div className={`rounded-control px-3 py-2 text-small wrap-anywhere ${tones[tone]}`}>{children}</div>;
}

/** A message in the page. Screen readers announce it when it appears. */
export function Notice({ tone, children }: { tone: "error" | "info"; children: ReactNode }) {
  return (
    <div
      role={tone === "error" ? "alert" : "status"}
      className="flex items-start gap-2 rounded-control bg-ground px-3 py-2 text-small"
    >
      {tone === "error" && <AlertIcon className="mt-px size-4" />}
      <div className="min-w-0 wrap-anywhere">{children}</div>
    </div>
  );
}
