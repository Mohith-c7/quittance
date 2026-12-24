import * as Primitive from "@radix-ui/react-dialog";
import { useRef, type ReactNode } from "react";

interface DialogProps {
  title: string;
  description?: ReactNode;
  onClose: () => void;
  /** Escape and a click outside do not close it, because the content cannot be shown again. */
  persistent?: boolean;
  children: ReactNode;
}

/**
 * A modal dialog that is open as long as it is rendered. Radix keeps the focus inside.
 *
 * It does not use Primitive.Overlay: that locks scrolling with a <style> element, which the server's
 * Content-Security-Policy blocks. index.css locks it instead.
 */
export function Dialog({ title, description, onClose, persistent = false, children }: DialogProps) {
  // A dialog is opened by a button or from a menu that is gone by then, so remember where the focus was.
  const opener = useRef<Element | null>(null);
  const keepOpen = (event: Event) => {
    if (persistent) event.preventDefault();
  };
  return (
    <Primitive.Root
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <Primitive.Portal>
        <div className="fixed inset-0 z-40 bg-slate-900/50" />
        <Primitive.Content
          data-modal=""
          {...(description === undefined && { "aria-describedby": undefined })}
          onOpenAutoFocus={() => {
            opener.current = document.activeElement;
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            // The button can be gone too, for example after its row has changed.
            const target = opener.current?.isConnected === true ? opener.current : document.querySelector("main");
            if (target instanceof HTMLElement) target.focus();
          }}
          onEscapeKeyDown={keepOpen}
          onInteractOutside={keepOpen}
          className="fixed top-1/2 left-1/2 z-50 max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] max-w-lg -translate-1/2 overflow-y-auto rounded-md border border-slate-300 bg-white p-5 shadow-xl focus:outline-none"
        >
          <Primitive.Title className="text-base font-semibold text-slate-900">{title}</Primitive.Title>
          {description !== undefined && (
            <Primitive.Description className="mt-1 text-sm text-slate-700">{description}</Primitive.Description>
          )}
          <div className="mt-4">{children}</div>
        </Primitive.Content>
      </Primitive.Portal>
    </Primitive.Root>
  );
}

export function DialogActions({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap justify-end gap-2 pt-2">{children}</div>;
}
