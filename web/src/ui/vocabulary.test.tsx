import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { CaseStateMark, caseStates, type CaseState } from "./CaseState";
import { ChainBand, ChainRow, type Chain } from "./Chain";
import { formatCount, formatDay, formatDuration, formatHours } from "./clock";
import { ClosureProgress } from "./ClosureProgress";
import { Digest, shorten } from "./Copy";
import { Due } from "./Due";
import { Fact, Facts } from "./Facts";
import { ClosureIcon, KeyIcon, NewIcon } from "./icons";
import { Note, Notice } from "./Notice";
import css from "./components.css?raw";
import { OutcomeMark, reasonText, undecidedText, Verdict } from "./Outcome";
import { SeverityMark } from "./Severity";
import { Time } from "./Time";
import { WitnessTable, type Witness, type WitnessRun } from "./WitnessTable";

const now = new Date("2026-12-24T07:40:00Z");
const hour = 3_600_000;
const at = (hours: number) => new Date(now.getTime() + hours * hour).toISOString();

const html = (element: ReactNode) => {
  const { container } = render(element);
  return container.innerHTML;
};

describe("case states", () => {
  const states = Object.entries(caseStates) as [CaseState, (typeof caseStates)[CaseState]][];

  test("there are nine, each with its own word and its own drawing", () => {
    expect(states.map(([state, { label }]) => [state, label])).toEqual([
      ["new", "New"],
      ["confirmed", "Confirmed"],
      ["remediating", "Remediating"],
      ["verifying", "Verifying"],
      ["closed_verified", "Closed, verified"],
      ["not_reproduced", "Not reproduced"],
      ["unverifiable", "Unverifiable"],
      ["closed_attested", "Closed, attested"],
      ["risk_accepted", "Risk accepted"],
    ]);
    expect(new Set(states.map(([, { Icon }]) => html(<Icon />))).size).toBe(9);
  });

  test("the word is visible, and a drawing is hidden from screen readers", () => {
    render(<CaseStateMark state="closed_verified" />);
    expect(screen.getByText("Closed, verified").textContent).toBe("Closed, verified");
    for (const [, { Icon }] of states) {
      expect(render(<Icon />).container.querySelector("svg")?.getAttribute("aria-hidden")).toBe("true");
    }
  });

  test("each label has its tone, and only the verified closure is solid", () => {
    const styles = states.map(([state]) => {
      render(<CaseStateMark state={state} />);
      return [state, screen.getByText(caseStates[state].label).className];
    });
    expect(Object.fromEntries(styles)).toEqual({
      new: "q-lozenge q-tone-brand",
      confirmed: "q-lozenge q-tone-danger",
      remediating: "q-lozenge q-tone-high",
      verifying: "q-lozenge q-tone-info",
      closed_verified: "q-lozenge q-tone-success q-lozenge--bold",
      not_reproduced: "q-lozenge q-tone-neutral",
      unverifiable: "q-lozenge q-tone-neutral q-lozenge--outline",
      closed_attested: "q-lozenge q-tone-discovery",
      risk_accepted: "q-lozenge q-tone-warning",
    });
  });
});

describe("outcomes", () => {
  test.each([
    ["exposed", "Exposed", "q-outcome--exposed", "q-tone-danger"],
    ["not_exposed", "Not exposed", null, "q-tone-info"],
    ["inconclusive", "Could not tell", "q-outcome--unsure", "q-tone-warning"],
  ] as const)("%s is %s, with a shape and a tone of its own", (outcome, label, shape, tone) => {
    const { container } = render(<OutcomeMark outcome={outcome} />);
    expect(container.textContent).toBe(label);
    const mark = container.querySelector(".q-outcome");
    expect(mark?.getAttribute("aria-hidden")).toBe("true");
    expect(mark?.classList).toContain(tone);
    expect([...(mark?.classList ?? [])].filter((name) => name.startsWith("q-outcome--"))).toEqual(shape === null ? [] : [shape]);
  });

  test("a proof of ownership has its own words and no colour for its answers", () => {
    for (const [outcome, label] of [["exposed", "Published"], ["not_exposed", "Not published"]] as const) {
      const { container } = render(<OutcomeMark outcome={outcome} proof />);
      expect(container.textContent).toBe(label);
      expect(container.innerHTML).not.toMatch(/(danger|info|success|warning)/);
    }
  });

  test("a verdict carries its count, and says when there was a single vantage point", () => {
    render(<Verdict outcome="exposed" agreeing={2} total={3} policyTotal={3} />);
    expect(screen.getByText("Exposed, 2 of 3 vantage points")).toBeTruthy();
    expect(screen.queryByText("Single vantage point")).toBeNull();
    render(<Verdict outcome="not_exposed" agreeing={1} total={1} policyTotal={1} />);
    expect(screen.getByText("Not exposed, 1 of 1 vantage point")).toBeTruthy();
    expect(screen.getByText("Single vantage point")).toBeTruthy();
  });

  test("reasons are explained, and an unknown one is not hidden", () => {
    expect(reasonText("filtered")).toBe("No answer, path works");
    expect(reasonText("something_new")).toBe("something_new");
    const count = { count: 1, total: 3, needed: 2 };
    expect(undecidedText("split", count)).toBe("The vantage points disagree. 1 of 3 still saw it");
    expect(undecidedText("insufficient_results", count)).toBe("Only 1 of 3 could decide, and 2 must agree");
    expect(undecidedText("insufficient_vantages", count)).toBe("Only 1 vantage point was available, and 2 are needed");
    expect(undecidedText("something_new", count)).toBe("something_new");
  });
});

test("severity is a word, and its bars and their tone go by the level", () => {
  for (const [severity, label, bars] of [["critical", "Critical", 4], ["high", "High", 3], ["medium", "Medium", 2], ["low", "Low", 1]] as const) {
    const { container } = render(<SeverityMark severity={severity} />);
    expect(container.textContent).toBe(label);
    expect(container.firstElementChild?.className).toBe(`q-sev q-sev--${severity}`);
    // The bars are a drawing of the style sheet: --b1 to --b4, of which a level sets as many as it has.
    const rule = new RegExp(`\\n\\.q-sev--${severity} \\{([^}]*)\\}`).exec(css)?.[1] ?? "";
    expect(rule.match(/--b\d: var\(--on\)/g)).toHaveLength(bars);
  }
  const { container } = render(<SeverityMark severity="info" />);
  expect(container.innerHTML).toBe('<span class="q-sev">Info</span>');
});

describe("times and numbers", () => {
  test("durations use hours and minutes below a day, and whole days from there on", () => {
    expect(formatDuration(22 * hour + 8 * 60_000)).toBe("22 h 8 m");
    expect(formatDuration(24 * hour - 1)).toBe("23 h 59 m");
    expect(formatDuration(24 * hour)).toBe("1 d");
    expect(formatDuration(95 * hour)).toBe("3 d");
    expect(formatDuration(45 * 60_000)).toBe("45 m");
    expect(formatDuration(0)).toBe("0 m");
    expect(formatHours(48 * hour)).toBe("48 h");
  });

  test("days are UTC, and have a year when it is another one", () => {
    expect(formatDay(new Date("2026-09-05T23:59:59Z"), now)).toBe("5 Sep");
    expect(formatDay(new Date("2027-03-24T00:00:00Z"), now)).toBe("24 Mar 2027");
    expect(formatCount(1204)).toBe("1,204");
  });

  describe("with a clock", () => {
    beforeEach(() => {
      vi.useFakeTimers({ now });
    });
    afterEach(() => {
      vi.useRealTimers();
    });

    test("a time shows no seconds except in evidence, and has the full value", () => {
      render(<Time value="2026-12-24T05:31:07Z" />);
      const time = screen.getByText("24 Dec, 05:31");
      expect(time.getAttribute("datetime")).toBe("2026-12-24T05:31:07Z");
      expect(time.title).toBe("2026-12-24T05:31:07Z");
      render(<Time value="2026-12-24T05:31:07Z" seconds />);
      expect(screen.getByText("24 Dec, 05:31:07")).toBeTruthy();
      render(<Time value="nonsense" />);
      expect(screen.getByText("nonsense")).toBeTruthy();
    });

    test("a due date is renewed every minute and turns into a solid label", () => {
      const { container } = render(<Due value={at(1 / 60)} />);
      expect(container.textContent).toBe("in 1 m");
      act(() => {
        vi.advanceTimersByTime(2 * 60_000);
      });
      expect(container.textContent).toBe("1 m overdue");
      const label = screen.getByText("1 m overdue");
      expect(label.className).toContain("q-lozenge q-lozenge--bold");
      expect(label.className).toContain("q-tone-danger");
      expect(container.querySelector("[role=status], [aria-live]")).toBeNull();
    });

    test("less than a minute is not told as nothing", () => {
      expect(render(<Due value={at(0.5 / 60)} />).container.textContent).toBe("in under a minute");
      expect(render(<Due value={at(-0.5 / 60)} />).container.textContent).toBe("under a minute overdue");
      render(
        <ClosureProgress needed={3} clean={[{ time: at(-0.5 / 60), entry: "#5" }]} next={undefined} minimumMs={hour} attempt={{ start: at(-1), end: at(0.5 / 60) }} />,
      );
      expect(screen.getByText("30 s of 1 h")).toBeTruthy();
      expect(screen.getByText("under a minute left")).toBeTruthy();
    });

    test("progress to closure leaves out the time between the runs if the policy asks for none", () => {
      const progress = (minimumMs: number) => (
        <ClosureProgress needed={3} clean={[{ time: at(-1), entry: "#5" }]} next={undefined} minimumMs={minimumMs} attempt={{ start: at(-1), end: at(100) }} />
      );
      const { rerender } = render(progress(0));
      expect(screen.queryByText("Since the first clean run")).toBeNull();
      expect(screen.getByText("4 d left")).toBeTruthy();
      rerender(progress(30_000));
      expect(screen.getByText("1 h of 30 s")).toBeTruthy();
    });

    test("a missing due date says so", () => {
      render(<Due value={undefined} />);
      expect(screen.getByText("None yet")).toBeTruthy();
    });

    test("progress to closure says how many runs are clean, how long, and what comes next", () => {
      render(
        <ClosureProgress
          needed={3}
          clean={[
            { time: at(-46 - 40 / 60), entry: <a href="#1994">#1994</a> },
            { time: at(-22), entry: <a href="#2063">#2063</a> },
          ]}
          next={at(1.4)}
          minimumMs={48 * hour}
          attempt={{ start: at(-47), end: at(121) }}
        />,
      );
      expect(screen.getByText("2 of 3 clean runs")).toBeTruthy();
      const slots = within(screen.getByRole("list")).getAllByRole("listitem");
      expect(slots.map((slot) => slot.textContent)).toEqual([
        "22 Dec, 09:00#1994",
        "23 Dec, 09:40#2063",
        "24 Dec, 09:04planned",
      ]);
      expect(screen.getByText("46 h 40 m of 48 h")).toBeTruthy();
      expect(screen.getByText("5 d left")).toBeTruthy();
      expect(screen.queryByText("Single vantage point")).toBeNull();
    });

    test("progress to closure explains a new start, and lists many runs instead of drawing them", () => {
      render(
        <ClosureProgress
          needed={7}
          clean={[]}
          next={undefined}
          minimumMs={48 * hour}
          attempt={{ start: at(-47), end: at(-1) }}
          reset="The count is back at 0: vp-mumbai still saw it."
          single
        />,
      );
      expect(screen.getByText("0 of 7 clean runs")).toBeTruthy();
      expect(screen.getByText("The count is back at 0: vp-mumbai still saw it.")).toBeTruthy();
      expect(screen.getByText("None yet")).toBeTruthy();
      expect(screen.getByText("No time left")).toBeTruthy();
      expect(screen.getByText("Single vantage point")).toBeTruthy();
      expect(document.querySelector(".slots")).toBeNull();
    });
  });
});

describe("the chain", () => {
  /** How many of the six segments are filled. */
  const filled = (chain: Chain, holding?: boolean[]) => {
    const { container } = render(<ChainRow chain={chain} {...(holding !== undefined && { holding })} />);
    return Number(container.querySelector<HTMLElement>(".q-steps")?.style.getPropertyValue("--n"));
  };

  test("a row is one drawing with one name", () => {
    render(<ChainRow chain={["recorded", "recorded", "exposed", "in_progress", { clean: 2, needed: 3 }, "todo"]} />);
    expect(screen.getByRole("img").getAttribute("aria-label")).toBe(
      "Claim: recorded; Ownership: recorded; Reproduction: exposed at quorum; Action: in progress; Verification: 2 of 3 clean runs; Closure: not yet",
    );
    expect(screen.getByRole("img").children).toHaveLength(0);
  });

  test("a row is filled up to the first link that does not hold", () => {
    expect(filled(["recorded", "recorded", "exposed", "recorded", "recorded", "proven"])).toBe(6);
    expect(filled(["recorded", "recorded", "unsure", "todo", "todo", "todo"])).toBe(2);
    expect(filled(["recorded", "blocked", "todo", "todo", "todo", "todo"])).toBe(1);
    // The word of a person closes the case, but nothing connects it with the evidence.
    expect(filled(["recorded", "recorded", "todo", "todo", "todo", "recorded"])).toBe(2);
    // What the server says about a link goes before what its state suggests.
    expect(filled(["recorded", "recorded", "exposed", "recorded", { clean: 2, needed: 3 }, "todo"])).toBe(5);
    expect(filled(["recorded", "recorded", "exposed", "recorded", { clean: 2, needed: 3 }, "todo"], [true, true, true, true, false, false])).toBe(4);
  });

  test("the tone of a row says how far the case has come", () => {
    const tone = (chain: Chain) => /q-tone-(\w+)/.exec(html(<ChainRow chain={chain} />))?.[1];
    expect(tone(["recorded", "recorded", "exposed", "recorded", "recorded", "proven"])).toBe("success");
    expect(tone(["recorded", "recorded", "exposed", "recorded", { clean: 4, needed: 7 }, "todo"])).toBe("info");
    expect(tone(["recorded", "recorded", "exposed", "in_progress", "todo", "todo"])).toBe("high");
    expect(tone(["recorded", "recorded", "exposed", "todo", "todo", "todo"])).toBe("danger");
    expect(tone(["recorded", "blocked", "todo", "todo", "todo", "todo"])).toBe("warning");
    expect(tone(["recorded", "recorded", "todo", "todo", "todo", "recorded"])).toBe("discovery");
  });

  test("the band of a page names each link with its entry, its fact and its state", () => {
    render(
      <ChainBand
        label="From claim to verified closure"
        links={[
          { title: "Claim", state: "recorded", Icon: NewIcon, entry: <a href="#1841">#1841</a>, fact: "nuclei import", detail: "18 Dec, 09:12" },
          { title: "Ownership", state: "blocked", Icon: KeyIcon, fact: "Not proven" },
          { title: "Verification", state: { clean: 4, needed: 7 }, Icon: KeyIcon, fact: "Runs" },
          { title: "Closure", state: "todo", Icon: ClosureIcon, fact: "Not closed" },
        ]}
      />,
    );
    const items = within(screen.getByRole("list", { name: "From claim to verified closure" })).getAllByRole("listitem");
    expect(items).toHaveLength(4);
    expect(items[0]?.textContent).toContain("recorded.");
    expect(items[1]?.textContent).toContain("blocked.");
    expect(items[2]?.textContent).toContain("4/7");
    expect(screen.getAllByRole("heading", { level: 3 })).toHaveLength(4);
    const drawings = items.map((item) => item.querySelector(".link-drawing"));
    expect(drawings.map((drawing) => drawing?.getAttribute("data-ring"))).toEqual(["ink", "unsure", "ink", "todo"]);
    expect(drawings.map((drawing) => drawing?.hasAttribute("data-joined"))).toEqual([false, false, false, false]);
    expect(drawings.at(-1)?.hasAttribute("data-open")).toBe(false);
  });
});

describe("the witness table", () => {
  const run = (i: number, attempt: string, verdict?: WitnessRun["verdict"]): WitnessRun => ({
    id: `r${String(i)}`,
    time: at(i - 40),
    attempt,
    ...(verdict !== undefined && { verdict }),
  });

  test("marks who disagrees with the verdict, but not who could not tell", () => {
    const witnesses: Witness[] = [
      { id: "core", name: "core", operatorClass: "built in", results: { r1: { outcome: "exposed", reason: "content_matched" } } },
      { id: "vp-a", name: "vp-a", operatorClass: "operator", results: { r1: { outcome: "not_exposed", reason: "access_denied" } } },
      { id: "vp-b", name: "vp-b", operatorClass: "operator", results: { r1: { outcome: "inconclusive", reason: "rate_limited" } } },
    ];
    render(
      <WitnessTable runs={[run(1, "Reproduction", "exposed"), run(2, "Reproduction")]} witnesses={witnesses} chosen="r1" onChoose={vi.fn()} />,
    );
    const cells = (name: RegExp) => within(screen.getByRole("row", { name })).getAllByRole("cell").map((c) => c.textContent);
    expect(cells(/^core/)).toEqual(["Exposed: Content found", "Planned"]);
    expect(cells(/^vp-a/)).toEqual(["Not exposed: Access denieddisagrees", "Planned"]);
    expect(cells(/^vp-b/)).toEqual(["Could not tell: Rate limited", "Planned"]);
    expect(cells(/^Verdict/)[0]).toBe("Exposed");
    expect(document.querySelectorAll("[data-disagrees]")).toHaveLength(1);
  });

  test("a run is chosen by the button at the head of its column", async () => {
    const choose = vi.fn();
    render(<WitnessTable runs={[run(1, "Reproduction", "exposed"), run(2, "First fix", "not_exposed")]} witnesses={[]} chosen="r1" onChoose={choose} />);
    const [first, second] = screen.getAllByRole("button");
    if (first === undefined || second === undefined) throw new Error("two runs have two buttons");
    expect([first, second].map((b) => b.getAttribute("aria-pressed"))).toEqual(["true", "false"]);
    second.focus();
    await userEvent.keyboard("{Enter}");
    expect(choose).toHaveBeenCalledWith("r2");
  });

  test("shows the last seven runs and goes back by attempt", async () => {
    const runs = [
      ...[1, 2, 3].map((i) => run(i, "Reproduction", "exposed")),
      ...[4, 5, 6, 7].map((i) => run(i, "First fix", "not_exposed")),
      ...[8, 9, 10, 11, 12].map((i) => run(i, "Second fix", "not_exposed")),
    ];
    const choose = vi.fn();
    render(<WitnessTable runs={runs} witnesses={[]} chosen={undefined} onChoose={choose} />);
    const groups = () => screen.getAllByRole("columnheader").map((h) => h.textContent).filter((t) => /Repro|fix/.test(t));
    const shown = () => screen.getAllByRole("button").filter((b) => b.hasAttribute("aria-pressed"));
    expect(shown()).toHaveLength(7);
    expect(groups()).toEqual(["First fix", "Second fix"]);
    expect(screen.queryByRole("button", { name: /Later/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Earlier runs (5)" }));
    expect(groups()).toEqual(["Reproduction", "First fix"]);
    expect(shown()).toHaveLength(7);
    expect(screen.queryByRole("button", { name: /Earlier/ })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Later runs (5)" }));
    expect(groups()).toEqual(["First fix", "Second fix"]);
  });
});

describe("digests and facts", () => {
  const digest = `6f29f7cd${"0".repeat(50)}543977`;

  test("a digest is short, keeps its prefix, and copies the whole value", async () => {
    expect(shorten(`ed25519:${digest}`)).toBe("ed25519:6f29f7cd…543977");
    expect(shorten("short")).toBe("short");
    userEvent.setup();
    render(<Digest label="intent digest" value={digest} />);
    const button = screen.getByRole("button", { name: "6f29f7cd…543977 Copy intent digest" });
    expect(button.title).toBe(digest);
    await userEvent.click(button);
    expect(await navigator.clipboard.readText()).toBe(digest);
    expect(screen.getByRole("status").textContent).toBe("Copied to the clipboard.");
  });

  test("says when the browser does not allow copying", async () => {
    userEvent.setup();
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new DOMException("no", "NotAllowedError"));
    render(<Digest label="intent digest" value={digest} />);
    await userEvent.click(screen.getByRole("button"));
    expect(screen.getByRole("status").textContent).toBe("The browser did not allow copying.");
  });

  test("facts are a list of terms with their descriptions", () => {
    render(
      <Facts>
        <Fact label="Owner">Web platform</Fact>
      </Facts>,
    );
    expect(screen.getByRole("term").textContent).toBe("Owner");
    expect(screen.getByRole("definition").textContent).toBe("Web platform");
  });
});

test("a message has an icon of its tone that is hidden from screen readers, and the triangle is for an error only", () => {
  const icon = (element: ReactNode) => {
    const svg = render(element).container.querySelector(".q-message > svg");
    expect(svg?.getAttribute("aria-hidden") ?? "true").toBe("true");
    return svg?.innerHTML;
  };
  const triangle = icon(<Notice tone="error">Failed</Notice>);
  const info = icon(<Notice tone="info">Told</Notice>);
  const warning = icon(<Note tone="unsure">Stopped</Note>);
  expect(new Set([triangle, info, warning, undefined]).size).toBe(4);
  expect(icon(<Note tone="clear">Clean</Note>)).toBe(info);
  expect(icon(<Note tone="exposed">Seen</Note>)).toBe(warning);
  expect(icon(<Note>What will be recorded</Note>)).toBeUndefined();
});
