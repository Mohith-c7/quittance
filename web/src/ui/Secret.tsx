import { useId, useRef, useState } from "react";

import { Button } from "./Button";

/** Shows a secret with a control that copies it. */
export function Secret({ label, value }: { label: string; value: string }) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [result, setResult] = useState<"copied" | "failed" | null>(null);

  const copy = async () => {
    try {
      // Browsers offer the clipboard only over HTTPS and on the machine itself; elsewhere this throws.
      await navigator.clipboard.writeText(value);
      setResult("copied");
    } catch {
      input.current?.select();
      setResult("failed");
    }
  };

  return (
    <div>
      <label htmlFor={id} className="mb-1 block text-sm font-medium text-slate-900">
        {label}
      </label>
      <div className="flex gap-2">
        <input
          ref={input}
          id={id}
          readOnly
          value={value}
          spellCheck={false}
          autoComplete="off"
          onFocus={(event) => {
            event.currentTarget.select();
          }}
          className="focus-ring min-h-9 min-w-0 flex-1 rounded border border-slate-500 bg-slate-50 px-2.5 py-1.5 font-mono text-sm text-slate-900"
        />
        <Button onClick={() => void copy()}>Copy</Button>
      </div>
      <p role="status" className="mt-1 min-h-5 text-sm text-slate-700">
        {result === "copied" && "Copied to the clipboard."}
        {result === "failed" && "The browser did not allow copying. The text is selected; copy it with the keyboard."}
      </p>
    </div>
  );
}
