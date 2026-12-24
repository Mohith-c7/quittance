import { act } from "@testing-library/react";

/*
 * What the application needs of a browser and jsdom does not have. It is only as true as the text of the HTML
 * standard that it repeats, so gallery/gallery.spec.ts tests focus, Escape and light dismissal in a real browser too.
 */

export function installMissingElements(): void {
  Element.prototype.scrollIntoView = () => undefined;

  const dialog = HTMLDialogElement.prototype;
  dialog.showModal = function () {
    if (this.open) throw new DOMException("It is open already.", "InvalidStateError");
    this.open = true;
  };
  dialog.close = function () {
    if (!this.open) return;
    this.open = false;
    setTimeout(() => this.dispatchEvent(new Event("close")), 0);
  };

  // jsdom knows from the style sheet of the standard that a popover is hidden, but not how it opens.
  const shown = new WeakSet<Element>();
  const toggle = (element: HTMLElement, open: boolean) => {
    if (shown.has(element) === open) return;
    const states = { newState: open ? "open" : "closed", oldState: open ? "closed" : "open" };
    element.dispatchEvent(Object.assign(new Event("beforetoggle"), states));
    if (open) shown.add(element);
    else shown.delete(element);
    element.style.display = open ? "block" : "";
    act(() => {
      element.dispatchEvent(Object.assign(new Event("toggle"), states));
    });
  };
  HTMLElement.prototype.showPopover = function () {
    toggle(this, true);
  };
  HTMLElement.prototype.hidePopover = function () {
    toggle(this, false);
  };
  document.addEventListener("click", (event) => {
    if (!(event.target instanceof Element) || event.defaultPrevented) return;
    const id = event.target.closest("[popovertarget]")?.getAttribute("popovertarget") ?? null;
    for (const element of document.querySelectorAll<HTMLElement>("[popover=auto]")) {
      if (element.id === id) toggle(element, !shown.has(element));
      else if (!element.contains(event.target)) toggle(element, false);
    }
  });
}

const listeners = new Set<() => void>();
let matching: readonly string[] = [];

/** Every media query is false until a test says otherwise. */
export function installMedia(): void {
  listeners.clear();
  matching = [];
  window.matchMedia = (query) =>
    ({
      media: query,
      get matches() {
        return matching.includes(query);
      },
      addEventListener: (_: string, listener: () => void) => listeners.add(listener),
      removeEventListener: (_: string, listener: () => void) => listeners.delete(listener),
    }) as unknown as MediaQueryList;
}

export function setMedia(...queries: string[]): void {
  matching = queries;
  act(() => {
    for (const listener of listeners) listener();
  });
}
