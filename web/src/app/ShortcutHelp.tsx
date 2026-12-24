import { useState } from "react";

import { usePreference } from "../preference";
import { IconButton } from "../ui/Button";
import { Dialog } from "../ui/Dialog";
import { CloseIcon } from "../ui/icons";
import { singleKeysPreference, useKeyboard } from "../ui/keyboard";
import { Note } from "../ui/Notice";
import { commandKey } from "./keys";

/** The keys that work on the page from which it was opened, and no others. */
export function ShortcutHelp({ onClose }: { onClose: () => void }) {
  const keyboard = useKeyboard();
  const [shortcuts] = useState(() => keyboard.list());
  const [singleKeys] = usePreference(singleKeysPreference);
  const off = singleKeys === "off";
  return (
    <Dialog bare title="Keyboard shortcuts" onClose={onClose}>
      <div className="px-5 pt-3 pb-5">
        <div className="mb-2 flex items-center justify-between gap-3">
          {/* The dialog has its own heading for screen readers. */}
          <p aria-hidden="true" className="text-section font-bold">
            Keyboard shortcuts
          </p>
          <IconButton label="Close" shortcut="Esc" onClick={onClose}>
            <CloseIcon />
          </IconButton>
        </div>
        <dl className="grid grid-cols-[7rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-2">
          <Row keys={`${commandKey} K`} does="Go to a page or start an action" />
          <Row keys={`${commandKey} Enter`} does="Press the main button of the open form" />
          <Row keys="Esc" does="Close what is open, then leave the field" />
          {!off && shortcuts.map(({ key, label }) => <Row key={key} keys={key} does={label} />)}
        </dl>
        {off && (
          <div className="mt-4">
            <Note>Single-key shortcuts are switched off. The switch is on the page “Your account”.</Note>
          </div>
        )}
      </div>
    </Dialog>
  );
}

function Row({ keys, does }: { keys: string; does: string }) {
  return (
    <>
      <dt>
        <kbd className="rounded-label border border-line-strong bg-sunken px-1.5 py-0.5 font-mono text-key font-medium">
          {keys}
        </kbd>
      </dt>
      <dd>{does}</dd>
    </>
  );
}
