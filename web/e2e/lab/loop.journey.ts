import { expect, test, type Locator, type Page } from "@playwright/test";
import { execFile, spawn, type ChildProcess } from "node:child_process";
import { once } from "node:events";
import { appendFile, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { createInterface } from "node:readline";

import { inspect, watch } from "../inspect";

/*
 * The whole closure loop as docs/development/try-the-loop.md tells it to a person: the real server with its lab, the real test
 * target, the real clock and the real `quittance verify`. Nothing here answers in the place of the server.
 *
 * What the lab cannot show: it has one vantage point, the one inside the server. `quittance vantage` refuses the addresses of
 * this machine, and several of them on one machine would not be independent anyway. So nothing here says that vantage points
 * agree or disagree. TestTheClosureLoopBetweenProcesses has several real ones, and the journey in e2e/closure shows several on the screen.
 */

function required(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") throw new Error(`${name} is not set; run scripts/e2e.sh --lab`);
  return value;
}

const setupToken = required("QUITTANCE_E2E_SETUP_TOKEN");
const program = required("QUITTANCE_E2E_PROGRAM");
const zone = required("QUITTANCE_E2E_ZONE");

const lab = join(import.meta.dirname, "../../../scripts/lab");
const findings = join(lab, "findings.jsonl");
const admin = { name: "Ada Admin", email: "ada@example.com", password: "ada has a long password" };

/** Longer than any check takes in the lab: the time between two checks of a host name, a round of the scheduler and the check. */
const aCheck = { timeout: 90_000 };

/** The program that the person starts, driven through its keys. */
class Target {
  readonly #process: ChildProcess;
  readonly #said: string[] = [];

  constructor() {
    this.#process = spawn(process.execPath, [join(lab, "test-target.mjs")], { stdio: ["pipe", "pipe", "inherit"] });
    if (this.#process.stdout === null) throw new Error("the target has no output");
    createInterface({ input: this.#process.stdout }).on("line", (line) => this.#said.push(line));
  }

  async is(state: "OPEN" | "FIXED"): Promise<void> {
    await expect.poll(() => this.#said.findLast((line) => /^(OPEN|FIXED) /.test(line)) ?? "", "what the target says").toContain(state);
    const answer = await fetch("http://127.0.0.1:8099/.git/config");
    expect(answer.status).toBe(state === "OPEN" ? 200 : 404);
  }

  pressEnter(): void {
    this.#process.stdin?.write("\n");
  }

  async stop(): Promise<void> {
    if (this.#process.exitCode !== null) return;
    const ended = once(this.#process, "exit");
    this.#process.kill();
    await ended;
  }
}

/** Runs the command that the screen shows, as somebody without access to the server does. */
function verify(command: string, file: string): Promise<{ code: number; output: string }> {
  const [name, verb, , ...options] = command.split(" ");
  expect([name, verb]).toEqual(["quittance", "verify"]);
  return new Promise((done) => {
    execFile(program, ["verify", file, ...options], (error, stdout, stderr) => {
      done({ code: error === null ? 0 : Number(error.code), output: stdout + stderr });
    });
  });
}

/** Presses Tab until something has the focus, as a person without a mouse does. */
async function tabTo(page: Page, target: Locator): Promise<void> {
  await expect(target).toBeVisible();
  for (let i = 0; i < 60; i++) {
    if (await target.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press("Tab");
  }
  throw new Error(`Tab does not reach ${String(target)}`);
}

async function typeInto(page: Page, field: Locator, text: string): Promise<void> {
  await tabTo(page, field);
  await page.keyboard.type(text);
}

let target: Target | undefined;
test.afterEach(async () => {
  await target?.stop();
});

test("from an empty installation to a verified closure, a regression and a pack", async ({ browser }, testInfo) => {
  const context = await browser.newContext();
  const problems: string[] = [];
  await watch(context, problems);
  const page = await context.newPage();
  // A page can hide an answer that it did not expect. Only 401 belongs to this journey, before the sign-in and at the sign-out.
  const refused: string[] = [];
  page.on("response", (response) => {
    const { pathname } = new URL(response.url());
    if (response.status() >= 400 && response.status() !== 401) refused.push(`${String(response.status())} ${response.request().method()} ${pathname}`);
  });
  const look = async (view: string) => {
    // A button under the mouse fades when the theme changes, and would be judged by a colour between the two.
    await page.mouse.move(0, 0);
    await inspect(page, view);
  };
  const heading = (name: string | RegExp) => page.getByRole("heading", { level: 1, name });
  const nextStep = page.getByRole("region", { name: "Next step" });
  const evidence = page.getByRole("region", { name: "Evidence of the run" });
  const chain = page.getByRole("list", { name: "From claim to verified closure" });

  await test.step("install", async () => {
    await page.goto("/");
    await expect(heading("Set up Quittance")).toBeVisible();
    await typeInto(page, page.getByLabel("Setup token"), setupToken);
    await typeInto(page, page.getByLabel("Organisation name"), "Lab");
    await typeInto(page, page.getByLabel("Your name"), admin.name);
    await typeInto(page, page.getByLabel("Email"), admin.email);
    await typeInto(page, page.getByLabel("Password", { exact: true }), admin.password);
    await typeInto(page, page.getByLabel("Repeat the password"), admin.password);
    await page.keyboard.press("Enter");
    await expect(heading("Overview")).toBeVisible();
  });

  await test.step("sign in with the keyboard", async () => {
    await page.getByRole("button", { name: `Account of ${admin.name}` }).click();
    await page.getByRole("menuitem", { name: "Sign out" }).click();
    await expect(heading("Sign in")).toBeVisible();
    await typeInto(page, page.getByLabel("Email"), admin.email);
    await typeInto(page, page.getByLabel("Password"), admin.password);
    await page.keyboard.press("Enter");
    await expect(heading("Overview")).toBeVisible();
  });

  const firstSteps = page.getByRole("list", { name: "First steps" }).getByRole("link");
  await test.step("the empty organisation offers what is missing: a domain, and vantage points for the default policy", async () => {
    await expect(firstSteps).toHaveText(["Add a domain", "Add a vantage point"]);
    await expect(page.getByRole("contentinfo")).toContainText("Ledger head #");
    await look("first steps");
  });

  await test.step("the policy lets one vantage point decide and needs three clean runs without a pause between them", async () => {
    await page.goto("/policy/edit");
    await expect(heading("Change the policy")).toBeVisible();
    await page.getByLabel("Must agree").fill("1");
    await page.getByLabel("Take part in a run at most").fill("1");
    await page.getByLabel("The clean runs span at least", { exact: true }).fill("0");
    await page.getByLabel("Time between two checks of a host name", { exact: true }).fill("10");
    await page.getByLabel("Unit of: Time between two checks of a host name").selectOption("seconds");
    await look("change the policy");
    await page.getByRole("button", { name: "Review the change" }).click();
    const review = page.getByRole("dialog");
    await expect(review).toContainText("Every result will be marked Single vantage point.");
    await look("review the policy");
    await review.getByLabel("I want one vantage point to decide alone").check();
    await review.getByRole("button", { name: "Change the policy" }).click();
    await expect(heading("Policy")).toBeVisible();
    await expect(page.getByText("One vantage point decides alone.")).toBeVisible();
    await expect(page.getByText("after 3 clean runs.")).toBeVisible();
    await look("policy");
  });

  await test.step("the vantage point inside the server reports", async () => {
    await page.goto("/vantage-points");
    await expect(heading("Vantage points")).toBeVisible();
    await look("vantage points");
  });

  await test.step("add the domain with the keyboard", async () => {
    await page.goto("/cases");
    await expect(firstSteps).toHaveText(["Add a domain"]); // One vantage point is enough now.
    await tabTo(page, page.getByRole("link", { name: "Add a domain" }));
    await page.keyboard.press("Enter");
    await expect(page.getByLabel("Domain", { exact: true })).toBeFocused();
    await look("add a domain");
    await page.keyboard.type("lab.test");
    await page.keyboard.press("Control+Enter");
    await expect(heading("Prove that you control lab.test")).toBeVisible();
    await look("domain added");
  });

  await test.step("without the record nothing is proven, and the page says why", async () => {
    await page.getByRole("button", { name: "Check now" }).click();
    await expect(page.getByText("No name server has the record.")).toBeVisible(aCheck);
    await expect(heading("Prove that you control lab.test")).toBeVisible();
    await look("domain without the record");
  });

  await test.step("with the record in the zone the domain is proven", async () => {
    const part = (label: string) => page.locator("dl > div").filter({ has: page.getByText(label, { exact: true }) }).locator("code");
    const value = await part("Value").textContent();
    expect(await part("Name").textContent()).toBe("_quittance-challenge.lab.test");
    await appendFile(zone, `_quittance-challenge TXT "${value ?? ""}"\n`);
    // The server refuses a second check for some seconds, and the page says so. A person presses again.
    await expect(async () => {
      await page.getByRole("button", { name: "Check again" }).click();
      await expect(page.getByText(/^A check is under way since/)).toBeVisible({ timeout: 3000 });
    }).toPass(aCheck);
    expect(refused.splice(0).filter((request) => !/^429 POST .*\/checks$/.test(request))).toEqual([]);
    await expect(heading(/^lab\.test is proven until /)).toBeVisible(aCheck);
    await look("domain proven");
  });

  await test.step("add the host name", async () => {
    await page.getByRole("button", { name: "Add a host name" }).click();
    await look("add a host name");
    await page.getByRole("dialog").getByLabel("Host name").fill("shop.lab.test");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("table", { name: "Host names" })).toContainText("shop.lab.test");
    await look("domain with a host name");
  });

  const importFindings = async () => {
    await page.goto("/cases/import");
    await page.getByLabel("Results of nuclei").setInputFiles(findings);
    await page.getByRole("button", { name: "Upload the file" }).click();
    await expect(page.getByText("1 of 1 line was accepted")).toBeVisible();
  };

  await test.step("start the target, upload what a scanner found, and see it confirmed", async () => {
    target = new Target();
    await target.is("OPEN");
    await page.goto("/cases/import");
    await look("import");
    await importFindings();
    await look("result of the import");
    await page.getByRole("link", { name: "Show the open cases" }).click();
    await page.getByRole("table", { name: "Cases" }).getByRole("link", { name: "Git Configuration - Detect" }).click();
    await look("case in the list");
    await page.getByRole("link", { name: "Open full case" }).click();
    await expect(heading("Git Configuration - Detect")).toBeVisible();
    await expect(nextStep).toContainText("Your move: claim the fix", aCheck);
    await expect(evidence).toContainText("Exposed");
    await expect(evidence.getByText("Signature valid")).toHaveCount(1);
    await expect(page.getByText("Single vantage point").first()).toBeVisible();
    await expect(page.getByText("Relaxed network rules").first()).toBeVisible();
    await look("case confirmed");
  });

  const claim = async () => {
    await page.keyboard.press("f");
    const form = page.getByRole("dialog", { name: "Claim that Git Configuration - Detect is fixed?" });
    await expect(form).toContainText("The claim does not close the case.");
    return form;
  };

  await test.step("a fix that is none is refused, with the reason", async () => {
    await claim();
    await look("claim");
    await page.keyboard.press("Control+Enter");
    await expect(page.getByText(/^Fix claimed as entry #/)).toBeVisible();
    await expect(page.getByRole("region", { name: "Progress to closure" })).toBeVisible();
    await expect(nextStep).toContainText("The last fix did not work.", aCheck);
    await expect(nextStep).toContainText("Your move: claim the next fix");
    await look("fix refused");
  });

  await test.step("a real fix is seen three times, and only then the case is closed", async () => {
    target?.pressEnter();
    await target?.is("FIXED");
    await claim();
    await page.keyboard.press("Control+Enter");
    await expect(chain).toContainText(/[12] of 3 clean runs/, aCheck);
    await expect(page.locator("main").getByText("Closed, verified")).toHaveCount(0);
    await look("case verifying");
    await expect(page.locator("main").getByText("Closed, verified").first()).toBeVisible(aCheck);
    await expect(chain).toContainText("3 clean runs");
    await look("case closed");
  });

  const address = page.url();
  await test.step("the closure is on the ledger, with the runs that it rests on", async () => {
    await page.getByRole("region", { name: "Signed record" }).getByRole("link", { name: /^#\d+$/ }).first().click();
    const panel = page.getByRole("complementary", { name: "Selected entry" });
    await expect(panel).toBeVisible();
    await look("ledger");
  });

  await test.step("the exposure comes back, and the case with it", async () => {
    target?.pressEnter();
    await target?.is("OPEN");
    await importFindings();
    const joined = page.locator("dl > div").filter({ has: page.getByText("Joined to cases", { exact: true }) });
    await expect(joined.getByRole("definition")).toHaveText(["1", "A case reports the same already"]);
    await page.goto(address);
    await expect(nextStep).toContainText("Reopened.", aCheck);
    await look("case reopened");
  });

  const pack = testInfo.outputPath("pack.json");
  const command = await test.step("make the pack and download it", async () => {
    await page.getByRole("link", { name: /^Export a pack from/ }).click();
    const dialog = page.getByRole("dialog");
    await look("create a pack");
    await dialog.getByRole("button", { name: "Create the pack" }).click();
    await expect(dialog.getByRole("heading", { name: "The pack is ready" })).toBeVisible({ timeout: 60_000 });
    await look("pack");
    const download = page.waitForEvent("download");
    await dialog.getByRole("button", { name: "Download the pack" }).click();
    await (await download).saveAs(pack);
    return (await dialog.locator("pre").textContent()) ?? "";
  });

  await test.step("the pack is verified offline, and not once a byte is another one", async () => {
    const good = await verify(command, pack);
    expect(good.output).toContain("VERIFIED\n");
    expect(good.output).toContain("<- your trusted key");
    expect(good.output).toContain("Verified closures in the range: 1\n");
    expect(good.output).toContain("REOPENED by the regression at entry");
    expect(good.output).toContain("made with relaxed address checks");
    expect(good.code).toBe(0);

    const original = await readFile(pack);
    // A digit in the digest of the first entry, and a character in the first signed observation.
    for (const [part, distance, reason] of [
      ['"chain":["', 0, "ledger entry 1: entry-digest (step 3): the envelope is not the one that the chain commits to"],
      ['"observations":["', 400, /^observation [0-9a-f]{64}: /m],
    ] as const) {
      const start = original.indexOf(part);
      expect(start, part).toBeGreaterThan(0);
      const bytes = Buffer.from(original);
      const at = start + part.length + distance;
      bytes.write(bytes.toString("latin1", at, at + 1) === "1" ? "2" : "1", at, "latin1");
      const changed = testInfo.outputPath("changed.json");
      await writeFile(changed, bytes);
      const bad = await verify(command, changed);
      expect(bad.output).toContain("VERIFICATION FAILED\n");
      expect(bad.output).toMatch(reason);
      expect(bad.code).toBe(1);
    }
  });

  expect(problems, "errors and violations of the policy").toEqual([]);
  expect(refused, "requests that the server refused").toEqual([]);
  await context.close();
});
