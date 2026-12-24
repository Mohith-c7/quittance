import { cleanup, configure } from "@testing-library/react";
import { afterEach } from "vitest";

import { forgetSession } from "../api/client";

// How long a test waits for something to appear. The default of one second is too short for the first page of a test
// file, whose code is still being loaded, when the machine is busy: scripts/check.sh runs other checks beside these.
configure({ asyncUtilTimeout: 10_000 });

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
