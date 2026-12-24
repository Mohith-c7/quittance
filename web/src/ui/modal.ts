/** Whether a modal dialog is open. What lies behind it must not react to keys. */
export function isModalOpen(): boolean {
  return document.querySelector("dialog[data-modal][open]") !== null;
}

const focusable =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])';

/** What Tab reaches inside an element, in reading order. */
export function tabStops(container: HTMLElement): HTMLElement[] {
  const shown = [...container.querySelectorAll<HTMLElement>(focusable)].filter(
    (element) => element.closest("[hidden], details:not([open]) > :not(summary)") === null,
  );
  const radios = shown.filter((element) => element instanceof HTMLInputElement && element.type === "radio") as HTMLInputElement[];
  // Of a group of radio buttons it reaches the one that is chosen, or the first if none is.
  const passed = radios.filter((radio) => {
    const group = radios.filter(({ name, form }) => name === radio.name && form === radio.form);
    return radio !== (group.find(({ checked }) => checked) ?? group[0]);
  });
  return shown.filter((element) => !(passed as HTMLElement[]).includes(element));
}

/** Gives the focus back to what had it, or to the page if that is gone. */
export function returnFocus(to: Element | null): void {
  const target = to instanceof HTMLElement && to.isConnected && to !== document.body ? to : document.querySelector("main");
  target?.focus();
}
