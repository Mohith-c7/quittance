import { useEffect, useRef, useState } from "react";

import { Button } from "./Button";
import { CopyIcon } from "./icons";

type Result = "copied" | "failed" | null;

/** Copies text and tells for a moment whether that worked. */
function useCopy(text: string, onFailure?: () => void): { result: Result; copy: () => void } {
  const [result, setResult] = useState<Result>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(
    () => () => {
      clearTimeout(timer.current);
    },
    [],
  );
  const show = (next: Result) => {
    setResult(next);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => {
      setResult(null);
    }, 4000);
  };
  const copy = async () => {
    try {
      // Browsers offer the clipboard only over HTTPS and on the machine itself; elsewhere this throws.
      await navigator.clipboard.writeText(text);
      show("copied");
    } catch {
      show("failed");
      onFailure?.();
    }
  };
  return { result, copy: () => void copy() };
}

interface CopyButtonProps {
  /** What is copied, in lower case. It completes the name of the button. */
  what: string;
  /** Replaces "Copy" where the button stands alone and has to say more. */
  label?: string;
  value: string;
  /** Where the browser offers no clipboard, for example to select the text instead. */
  onFailure?: () => void;
}

export function CopyButton({ what, label = "Copy", value, onFailure }: CopyButtonProps) {
  const { result, copy } = useCopy(value, onFailure);
  return (
    <>
      <Button onClick={copy}>
        <CopyIcon />
        <span>
          {result === "copied" ? "Copied" : label} <span className="sr-only">{what}</span>
        </span>
      </Button>
      <span role="status" className="sr-only">
        {result === "copied" && "Copied to the clipboard."}
      </span>
      {result === "failed" && (
        <p role="status" className="basis-full text-small text-ink-2">
          The browser did not allow copying. Select the text and copy it with the keyboard.
        </p>
      )}
    </>
  );
}

interface DigestProps {
  /** What it identifies, in lower case, such as "envelope digest". */
  label: string;
  value: string;
}

/** A digest, key or UUID: the first 8 and the last 6 characters, and a button that copies all of it. */
export function Digest({ label, value }: DigestProps) {
  const { result, copy } = useCopy(value);
  return (
    // On a phone the button reaches 12 px over the lines around it, however many lines it has itself.
    <span className="inline-flex flex-wrap items-center">
      <button
        type="button"
        title={value}
        onClick={copy}
        className="hover-motion -mx-1.5 max-md:-my-3 data inline-flex items-center gap-1.5 rounded-control px-1.5 text-left text-ink-2 max-[16rem]:wrap-anywhere max-md:py-3.25 hover:bg-sunken hover:text-ink md:min-h-6"
      >
        {shorten(value)}
        {result === "copied" ? <span className="font-sans">Copied</span> : <CopyIcon className="size-3.5" />}
        {" "}
        <span className="sr-only">Copy {label}</span>
      </button>
      <span role="status" className={result === "failed" ? "text-small text-ink-2" : "sr-only"}>
        {result === "copied" && "Copied to the clipboard."}
        {result === "failed" && "The browser did not allow copying."}
      </span>
    </span>
  );
}

/** Keeps a prefix such as "ed25519:". What is short already stays whole. */
export function shorten(value: string): string {
  const colon = value.indexOf(":") + 1;
  const body = value.slice(colon);
  return body.length <= 16 ? value : `${value.slice(0, colon)}${body.slice(0, 8)}…${body.slice(-6)}`;
}
