import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

import { forgetSession } from "../api/client";

// jsdom does not implement these, which Radix menus use.
Element.prototype.hasPointerCapture = () => false;
Element.prototype.scrollIntoView = () => undefined;
globalThis.ResizeObserver = class {
  observe = () => undefined;
  unobserve = () => undefined;
  disconnect = () => undefined;
};

afterEach(() => {
  cleanup();
  forgetSession();
});
