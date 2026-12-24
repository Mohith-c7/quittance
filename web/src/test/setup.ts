import { cleanup, configure } from "@testing-library/react";
import { afterEach, beforeEach } from "vitest";

import { forgetSession } from "../api/client";
import { installMissingElements, installMedia } from "./browser";

installMissingElements();
// How long findBy… waits for something that does not come. One second is too short on a busy machine.
configure({ asyncUtilTimeout: 5000 });

beforeEach(() => {
  installMedia();
});

afterEach(() => {
  cleanup();
  forgetSession();
  localStorage.clear();
  sessionStorage.clear();
});
