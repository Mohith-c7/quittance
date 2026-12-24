import { cleanup, configure } from "@testing-library/react";
import { afterEach, beforeEach } from "vitest";

import { forgetSession } from "../api/client";
import { installMissingElements, installMedia } from "./browser";

installMissingElements();
// How long a test waits for something to appear. The default of one second is too short when the machine is busy:
// scripts/check.sh runs other checks beside these.
configure({ asyncUtilTimeout: 10_000 });

beforeEach(() => {
  installMedia();
});

afterEach(() => {
  cleanup();
  forgetSession();
  localStorage.clear();
  sessionStorage.clear();
});
