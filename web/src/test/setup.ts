import { cleanup, configure } from "@testing-library/react";
import { afterEach, beforeEach, expect } from "vitest";

import { forgetSession } from "../api/client";
import { brokenAnswers } from "./broken";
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
  // An invented answer that the real server could not give proves nothing about the screen that shows it.
  expect(brokenAnswers.splice(0), "answers that break docs/api/openapi.yaml").toEqual([]);
});
