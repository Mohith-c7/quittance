import * as Primitive from "@radix-ui/react-dropdown-menu";
import { createContext, useContext, useRef, type ReactNode } from "react";

/** Runs an action once the menu has closed. */
const AfterClose = createContext<(action: () => void) => void>(() => undefined);

interface MenuProps {
  /** A single button. */
  trigger: ReactNode;
  align?: "start" | "end";
  children: ReactNode;
}

/** A dropdown menu. It is not modal: a modal one would add a <style> element, which the server's policy blocks. */
export function Menu({ trigger, align = "end", children }: MenuProps) {
  // The menu gives the focus back to its button when it closes. An action that opens a dialog must wait for
  // that, so that the dialog in turn can give the focus back to the button and not to a deleted menu item.
  const action = useRef<(() => void) | null>(null);
  const runAction = () => {
    const run = action.current;
    action.current = null;
    if (run !== null) queueMicrotask(run);
  };
  const afterClose = (next: () => void) => {
    action.current = next;
  };
  return (
    <Primitive.Root modal={false}>
      <Primitive.Trigger asChild>{trigger}</Primitive.Trigger>
      <Primitive.Portal>
        <Primitive.Content
          align={align}
          sideOffset={4}
          collisionPadding={8}
          onCloseAutoFocus={runAction}
          className="z-30 max-h-80 max-w-[calc(100vw-1rem)] min-w-44 overflow-y-auto rounded border border-slate-300 bg-white p-1 shadow-lg"
        >
          <AfterClose value={afterClose}>{children}</AfterClose>
        </Primitive.Content>
      </Primitive.Portal>
    </Primitive.Root>
  );
}

const itemStyle =
  "flex min-h-8 cursor-default items-center gap-2 rounded-sm px-2 py-1 text-sm text-slate-900 outline-none data-highlighted:bg-accent-700 data-highlighted:text-white";

export function MenuItem({ onSelect, children }: { onSelect: () => void; children: ReactNode }) {
  const afterClose = useContext(AfterClose);
  return (
    <Primitive.Item
      className={itemStyle}
      onSelect={() => {
        afterClose(onSelect);
      }}
    >
      {children}
    </Primitive.Item>
  );
}

interface MenuChoiceProps {
  value: string;
  options: readonly { value: string; label: string }[];
  onChange: (value: string) => void;
}

/** Items of which one is chosen. */
export function MenuChoice({ value, options, onChange }: MenuChoiceProps) {
  const afterClose = useContext(AfterClose);
  return (
    <Primitive.RadioGroup
      value={value}
      onValueChange={(next) => {
        afterClose(() => {
          onChange(next);
        });
      }}
    >
      {options.map((option) => (
        <Primitive.RadioItem key={option.value} value={option.value} className={itemStyle}>
          <span className="w-4 shrink-0">
            <Primitive.ItemIndicator>✓</Primitive.ItemIndicator>
          </span>
          <span className="truncate">{option.label}</span>
        </Primitive.RadioItem>
      ))}
    </Primitive.RadioGroup>
  );
}
