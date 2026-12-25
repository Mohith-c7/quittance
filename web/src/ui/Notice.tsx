import type { ReactNode } from "react";

import { AlertIcon, InfoIcon, WarningIcon } from "./icons";

/** The tones of a remark, named by what it is about. The triangle is for errors, and a remark is none. */
const tones = {
  neutral: { style: "", Icon: undefined },
  exposed: { style: "q-tone-danger", Icon: WarningIcon },
  clear: { style: "q-tone-info", Icon: InfoIcon },
  unsure: { style: "q-tone-warning", Icon: WarningIcon },
};

/** A remark that belongs to the page. It is not announced. */
export function Note({ tone = "neutral", children }: { tone?: keyof typeof tones; children: ReactNode }) {
  const { style, Icon } = tones[tone];
  return (
    <div className={`q-message ${style}`}>
      {Icon !== undefined && <Icon />}
      <div className="min-w-0 flex-1 wrap-anywhere">{children}</div>
    </div>
  );
}

/** A message in the page. Screen readers announce it when it appears. */
export function Notice({ tone, children }: { tone: "error" | "info"; children: ReactNode }) {
  return (
    <div role={tone === "error" ? "alert" : "status"} className={`q-message ${tone === "error" ? "q-tone-danger" : "q-tone-info"}`}>
      {tone === "error" ? <AlertIcon /> : <InfoIcon />}
      <div className="min-w-0 flex-1 wrap-anywhere">{children}</div>
    </div>
  );
}
