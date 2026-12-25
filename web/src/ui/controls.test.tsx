import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { ApiError } from "../api/client";
import { setMedia } from "../test/browser";
import { leftBehind } from "../test/server";
import { BulkBar } from "./BulkBar";
import { Button, ButtonLink, IconButton } from "./Button";
import { ConfirmDialog } from "./ConfirmDialog";
import { CancelButton, Dialog } from "./Dialog";
import { FilterBar, type Facet } from "./FilterBar";
import { Actions, ChoiceField, DateField, Form, TextField } from "./Form";
import { KeyboardProvider, singleKeysPreference, useShortcut } from "./keyboard";
import { Menu, MenuChoice, MenuItem } from "./Menu";
import { MessagesProvider, useMessages } from "./Messages";
import { OneTimeSecret } from "./OneTimeSecret";
import { SidePanel } from "./SidePanel";
import { EmptyState, ErrorState, Loading, NoMatch, NoPermission, PartialNote } from "./States";
import { Table } from "./Table";
import { ViewTabs } from "./ViewTabs";

/** A button that opens what it is given. */
function Opener({ children }: { children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <main tabIndex={-1}>
      <Button
        onClick={() => {
          setOpen(true);
        }}
      >
        Open
      </Button>
      {open &&
        children(() => {
          setOpen(false);
        })}
    </main>
  );
}

const open = async () => {
  await userEvent.click(screen.getByRole("button", { name: "Open" }));
};
const opener = () => screen.getByRole("button", { name: "Open" });

describe("buttons", () => {
  test("a button at work keeps the focus, says so, and cannot be pressed again", async () => {
    const press = vi.fn();
    const { rerender } = render(<Button pendingLabel="Approving…" onClick={press}>Approve and send</Button>);
    const button = screen.getByRole("button", { name: "Approve and send" });
    button.focus();
    rerender(<Button pending pendingLabel="Approving…" onClick={press}>Approve and send</Button>);
    expect(screen.getByRole("button", { name: "Approving…" })).toBe(button);
    expect(document.activeElement).toBe(button);
    // Both labels stay in the layout, which keeps the width.
    expect(button.textContent).toBe("Approve and sendApproving…");
    await userEvent.keyboard("{Enter}");
    await userEvent.click(button);
    expect(press).not.toHaveBeenCalled();
  });

  test("a button that is not allowed keeps its label, stays reachable and says why", async () => {
    const press = vi.fn();
    render(<Button unavailable="You cannot approve your own proposal." onClick={press}>Approve and send</Button>);
    await userEvent.tab();
    const button = screen.getByRole("button", { name: "Approve and send", description: "You cannot approve your own proposal." });
    expect(document.activeElement).toBe(button);
    expect(screen.getByText("You cannot approve your own proposal.")).toBeTruthy();
    await userEvent.keyboard("{Enter}");
    expect(press).not.toHaveBeenCalled();
  });

  test("an icon has a name and a tooltip; a link that looks like a button is a link", () => {
    render(
      <MemoryRouter>
        <IconButton label="Next case" shortcut="j">
          <svg />
        </IconButton>
        <ButtonLink to="/x">Open full case</ButtonLink>
      </MemoryRouter>,
    );
    expect(screen.getByRole("button", { name: "Next case" }).title).toBe("Next case (j)");
    expect(screen.getByRole("link", { name: "Open full case" }).getAttribute("href")).toBe("/x");
  });
});

describe("dialogs", () => {
  const form = (close: () => void, submit = vi.fn()) => (
    <Dialog title="Add a team" description="Cases can be routed to it." onClose={close}>
      <Form fields={["name"]} error={null} onSubmit={submit}>
        <TextField name="name" label="Name" />
        <Actions>
          <Button type="submit" variant="primary">
            Add the team
          </Button>
          <CancelButton />
        </Actions>
      </Form>
    </Dialog>
  );

  test("has a name and a description, begins at its first field, and gives the focus back at Escape", async () => {
    render(<Opener>{(close) => form(close)}</Opener>);
    await open();
    const dialog = screen.getByRole("dialog", { name: "Add a team", description: "Cases can be routed to it." });
    expect(document.activeElement).toBe(within(dialog).getByLabelText("Name"));
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(opener());
  });

  test("goes to the page if what opened it is gone", async () => {
    function Vanishing() {
      const [state, setState] = useState("closed");
      return (
        <main tabIndex={-1}>
          {state === "closed" && <Button onClick={() => { setState("open"); }}>Open</Button>}
          {state === "open" && <Dialog title="Add a team" onClose={() => { setState("done"); }}>Text</Dialog>}
        </main>
      );
    }
    render(<Vanishing />);
    await open();
    await userEvent.keyboard("{Escape}");
    expect(document.activeElement).toBe(screen.getByRole("main"));
  });

  test("asks before typed text is lost, however it is closed", async () => {
    render(<Opener>{(close) => form(close)}</Opener>);
    await open();
    await userEvent.type(screen.getByLabelText("Name"), "Platform");
    await userEvent.keyboard("{Escape}");
    expect(screen.getByRole("alert").textContent).toContain("Close without saving?");
    await userEvent.click(screen.getByRole("button", { name: "Keep editing" }));
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("Platform");
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("does not lose text when the browser closes it by itself", async () => {
    render(<Opener>{(close) => form(close)}</Opener>);
    await open();
    await userEvent.type(screen.getByLabelText("Name"), "Platform");
    screen.getByRole<HTMLDialogElement>("dialog").close();
    await screen.findByText("Close without saving?");
    expect(screen.getByRole<HTMLDialogElement>("dialog").open).toBe(true);
  });

  test("a question that is open goes away when the dialog must stay, and the focus is not lost with it", async () => {
    const close = vi.fn();
    const dialog = (persistent: boolean) => (
      <Dialog title="Add a team" persistent={persistent} onClose={close}>
        <TextField name="name" label="Name" />
        <CancelButton />
      </Dialog>
    );
    const { rerender } = render(dialog(false));
    await userEvent.type(screen.getByLabelText("Name"), "Platform");
    await userEvent.keyboard("{Escape}");
    screen.getByRole("button", { name: "Keep editing" }).focus();
    rerender(dialog(true));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("dialog"));
    // Now there is no way out, so nothing asks about one.
    await userEvent.keyboard("{Escape}");
    await userEvent.click(screen.getByRole("dialog"));
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    screen.getByRole<HTMLDialogElement>("dialog").close();
    await waitFor(() => {
      expect(screen.getByRole<HTMLDialogElement>("dialog").open).toBe(true);
    });
    expect(screen.queryByRole("alert")).toBeNull();
    expect(close).not.toHaveBeenCalled();
    // The question belongs to the attempt before. It is asked again only at another attempt to close.
    rerender(dialog(false));
    expect(screen.queryByRole("alert")).toBeNull();
    // A browser puts the focus into a dialog that it opens again; jsdom does not.
    await userEvent.click(screen.getByLabelText("Name"));
    await userEvent.keyboard("{Escape}");
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect(close).toHaveBeenCalledOnce();
  });

  test("Ctrl Enter presses the main button", async () => {
    const submit = vi.fn();
    render(<Opener>{(close) => form(close, submit)}</Opener>);
    await open();
    await userEvent.keyboard("Platform{Control>}{Enter}{/Control}");
    expect(submit).toHaveBeenCalledExactlyOnceWith({ name: "Platform" });
  });

  test("a confirmation does not begin at the button that acts, which has the colour of any other", async () => {
    const confirm = vi.fn();
    render(
      <Opener>
        {(close) => (
          <ConfirmDialog title="Revoke the key?" description="This cannot be undone." action="Revoke the key" pendingAction="Revoking…" pending={false} error={null} onConfirm={confirm} onClose={close} />
        )}
      </Opener>,
    );
    opener().focus();
    await userEvent.keyboard("{Enter}");
    expect(document.activeElement).toBe(screen.getByRole("dialog"));
    await userEvent.keyboard("{Enter}");
    expect(confirm).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Revoke the key" }).className).not.toContain("exposed");
    await userEvent.keyboard("{Control>}{Enter}{/Control}");
    expect(confirm).toHaveBeenCalledOnce();
  });
});

test("Tab goes round in a dialog that begins or ends with a group of choices", async () => {
  const roles = ["viewer", "analyst", "admin"].map((value) => ({ value, label: value, description: value }));
  render(
    <Opener>
      {(close) => (
        <Dialog title="Role" onClose={close}>
          <ChoiceField name="role" label="Role" options={roles} defaultValue="analyst" />
          <Button>Last</Button>
        </Dialog>
      )}
    </Opener>,
  );
  await open();
  const chosen = screen.getByRole("radio", { name: "analyst" });
  expect(document.activeElement).toBe(chosen);
  // The browser reaches only the chosen one of a group, so that is where the dialog begins.
  await userEvent.tab({ shift: true });
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Last" }));
  await userEvent.tab();
  expect(document.activeElement).toBe(chosen);
});

describe("a secret that is shown once", () => {
  const secret = "canary-3f9a1c";
  const show = async () => {
    userEvent.setup();
    render(
      <Opener>
        {(close) => (
          <OneTimeSecret title="Copy this key now" description="It cannot be shown again." label="Key" value={secret} confirmation="I have stored the key" onDone={close} />
        )}
      </Opener>,
    );
    await open();
  };

  test("stays until the person confirms, and then nothing of it is left", async () => {
    await show();
    expect(screen.getByLabelText("Key").textContent).toBe(secret);
    await userEvent.keyboard("{Escape}{Escape}");
    fireEvent.pointerDown(screen.getByRole("dialog"));
    fireEvent.click(screen.getByRole("dialog"));
    const done = screen.getByRole("button", { name: "Done", description: "Confirm that you stored it to close this." });
    await userEvent.click(done);
    expect(leftBehind()).toContain(secret);

    await userEvent.click(screen.getByLabelText("I have stored the key"));
    await userEvent.click(done);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(leftBehind()).not.toContain(secret);
    expect(document.activeElement).toBe(opener());
  });

  test("copies the value, and selects it where that is not allowed", async () => {
    await show();
    await userEvent.click(screen.getByRole("button", { name: "Copy key" }));
    expect(await navigator.clipboard.readText()).toBe(secret);
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new DOMException("no", "NotAllowedError"));
    await userEvent.click(screen.getByRole("button", { name: "Copied key" }));
    await screen.findByText(/copy it with the keyboard/);
    expect(window.getSelection()?.toString()).toBe(secret);
  });
});

describe("forms", () => {
  const submit = vi.fn();
  const refusal = (errors: { field: string; message: string }[]) =>
    new ApiError(new Response(null, { status: 422 }), { code: "validation_failed", title: "Not valid", detail: "Not valid.", errors });
  const view = (error: Error | null = null) => (
    <Form fields={["name", "until"]} error={error} onSubmit={submit}>
      <TextField name="name" label="Name" hint="What it is for." required />
      <DateField name="until" label="Accepted until" optional />
      <Actions>
        <Button type="submit" variant="primary">Save</Button>
      </Actions>
    </Form>
  );
  beforeEach(() => {
    submit.mockReset();
  });

  test("a field is checked when the person leaves it, and the message goes when it is right", async () => {
    render(view());
    const name = screen.getByLabelText("Name");
    name.focus();
    await userEvent.tab();
    expect(name.getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByRole("textbox", { name: "Name", description: "What it is for. Fill in this field." })).toBe(name);
    await userEvent.type(name, "CI");
    await userEvent.tab();
    expect(name.getAttribute("aria-invalid")).toBe("false");
  });

  test("pressing the button shows no message on the way to it, but at the first field that is wrong", async () => {
    render(view());
    screen.getByLabelText("Name").focus();
    const save = screen.getByRole("button", { name: "Save" });
    const user = userEvent.setup();
    await user.pointer({ keys: "[MouseLeft>]", target: save });
    expect(screen.queryByText("Fill in this field.")).toBeNull();
    await user.pointer({ keys: "[/MouseLeft]", target: save });
    expect(screen.getByText("Fill in this field.")).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByLabelText("Name"));
    expect(submit).not.toHaveBeenCalled();
  });

  test("optional fields are marked and others are not; dates are text with a hint", () => {
    render(view());
    expect(screen.getByLabelText("Accepted until (optional)").getAttribute("type")).toBe("text");
    expect(screen.getByText("Year, month, day: YYYY-MM-DD")).toBeTruthy();
    expect(screen.queryByText(/required|\*/)).toBeNull();
  });

  test("an error of the server is at its field until that changes, others are above the buttons", async () => {
    const { rerender } = render(view());
    await userEvent.type(screen.getByLabelText("Name"), "CI");
    rerender(view(refusal([{ field: "name", message: "Is taken." }, { field: "surprise", message: "Is odd." }])));
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("CI");
    expect(document.activeElement).toBe(screen.getByLabelText("Name"));
    expect(screen.getByRole("alert").textContent).toBe("surprise: Is odd.");
    expect(screen.getByRole("alert").compareDocumentPosition(screen.getByRole("button", { name: "Save" }))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    await userEvent.type(screen.getByLabelText("Name"), " import");
    expect(screen.queryByText("Is taken.")).toBeNull();
  });
});

describe("menus", () => {
  const chosen = vi.fn();
  const view = (
    <Menu trigger="Actions">
      <MenuItem text="Change role…" onSelect={() => { chosen("role"); }} />
      <MenuItem text="Disable…" onSelect={() => { chosen("disable"); }} />
      <MenuChoice label="Theme" value="dark" options={[{ value: "light", label: "Light" }, { value: "dark", label: "Dark" }]} onChange={chosen} />
    </Menu>
  );
  beforeEach(() => {
    chosen.mockReset();
    render(view);
  });
  const button = () => screen.getByRole("button", { name: "Actions" });
  const focused = () => document.activeElement?.textContent;

  test("opens at the chosen item, moves with the arrows, and closes with Escape", async () => {
    await userEvent.click(button());
    expect(button().getAttribute("aria-expanded")).toBe("true");
    expect(document.activeElement).toBe(screen.getByRole("menuitemradio", { name: "Dark", checked: true }));
    await userEvent.keyboard("{ArrowDown}");
    expect(focused()).toBe("Change role…");
    await userEvent.keyboard("{ArrowUp}{Home}{End}");
    expect(focused()).toContain("Dark");
    await userEvent.keyboard("d");
    expect(focused()).toBe("Disable…");
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(document.activeElement).toBe(button());
    expect(button().getAttribute("aria-expanded")).toBe("false");
  });

  test("runs what is chosen after the focus is back at its button", async () => {
    await userEvent.click(button());
    let at: Element | null = null;
    chosen.mockImplementation(() => {
      at = document.activeElement;
    });
    await userEvent.click(screen.getByRole("menuitem", { name: "Disable…" }));
    expect(chosen).toHaveBeenCalledExactlyOnceWith("disable");
    expect(at).toBe(button());
  });

  test("choosing what is chosen already changes nothing", async () => {
    await userEvent.click(button());
    await userEvent.click(screen.getByRole("menuitemradio", { name: "Dark" }));
    expect(chosen).not.toHaveBeenCalled();
  });
});

describe("single keys", () => {
  function Page({ run }: { run: () => void }) {
    useShortcut("p", "Propose an action", run);
    return (
      <>
        <input aria-label="Text" />
        <textarea aria-label="Reason" />
        <input type="checkbox" aria-label="Select" />
        <Opener>{(close) => <Dialog title="Form" onClose={close}>Text</Dialog>}</Opener>
      </>
    );
  }
  const run = vi.fn();
  beforeEach(() => {
    run.mockReset();
    render(
      <KeyboardProvider>
        <Page run={run} />
      </KeyboardProvider>,
    );
  });

  test("work outside of fields and also on a checkbox, but not together with Ctrl", async () => {
    await userEvent.keyboard("p");
    await userEvent.click(screen.getByLabelText("Select"));
    await userEvent.keyboard("p");
    expect(run).toHaveBeenCalledTimes(2);
    await userEvent.keyboard("{Control>}p{/Control}{Alt>}p{/Alt}{Meta>}p{/Meta}");
    expect(run).toHaveBeenCalledTimes(2);
  });

  test("are silent while typing, and Escape leaves the field", async () => {
    await userEvent.type(screen.getByLabelText("Text"), "p");
    await userEvent.type(screen.getByLabelText("Reason"), "p");
    expect(run).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(screen.getByLabelText("Reason"));
    await userEvent.keyboard("{Escape}");
    expect(document.activeElement).toBe(document.body);
  });

  test("are silent behind a dialog, and when they are switched off", async () => {
    await open();
    await userEvent.keyboard("p");
    await userEvent.keyboard("{Escape}");
    singleKeysPreference.set("off");
    await userEvent.keyboard("p");
    expect(run).not.toHaveBeenCalled();
    singleKeysPreference.set("on");
    await userEvent.keyboard("p");
    expect(run).toHaveBeenCalledOnce();
    expect(localStorage).toHaveLength(0);
  });
});

describe("filters", () => {
  const onText = vi.fn();
  const onFacet = vi.fn();
  const onClear = vi.fn();
  const facet = (chosen: string[]): Facet => ({
    id: "state",
    label: "State",
    chosen,
    options: [
      { value: "new", label: "New", count: 1204 },
      { value: "confirmed", label: "Confirmed", count: 18 },
    ],
  });
  const bar = (text: string, chosen: string[]) => (
    <KeyboardProvider>
      <FilterBar label="Filter cases" hint="Filter by host" text={text} onText={onText} facets={[facet(chosen)]} onFacet={onFacet} onClear={onClear} />
    </KeyboardProvider>
  );
  beforeEach(() => {
    vi.resetAllMocks();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  test("the text applies 200 ms after the last key", () => {
    vi.useFakeTimers();
    render(bar("", []));
    const field = screen.getByRole("searchbox", { name: "Filter cases" });
    fireEvent.change(field, { target: { value: "g" } });
    act(() => {
      vi.advanceTimersByTime(150);
    });
    fireEvent.change(field, { target: { value: "gi" } });
    act(() => {
      vi.advanceTimersByTime(199);
    });
    expect(onText).not.toHaveBeenCalled();
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(onText).toHaveBeenCalledExactlyOnceWith("gi");
  });

  test("a menu applies at once, shows counts, and its button the number of choices", async () => {
    const { rerender } = render(bar("", ["new"]));
    expect(screen.getByText("State", { selector: "summary" }).textContent).toBe("State1 chosen");
    await userEvent.click(screen.getByText("State", { selector: "summary" }));
    expect(screen.getByRole("group", { name: "State" }).textContent).toContain("1,204");
    await userEvent.click(screen.getByRole("checkbox", { name: /Confirmed/ }));
    expect(onFacet).toHaveBeenLastCalledWith("state", ["new", "confirmed"]);
    await userEvent.click(screen.getByRole("checkbox", { name: /New/ }));
    expect(onFacet).toHaveBeenLastCalledWith("state", []);
    await userEvent.keyboard("{Escape}");
    expect(document.querySelector("details")?.open).toBe(false);
    expect(document.activeElement).toBe(screen.getByText("State", { selector: "summary" }));
    rerender(bar("", []));
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
  });

  test("a press elsewhere closes the menu; clearing keeps the focus in the bar", async () => {
    const { rerender } = render(bar("git", []));
    await userEvent.click(screen.getByText("State", { selector: "summary" }));
    await userEvent.click(document.body);
    expect(document.querySelector("details")?.open).toBe(false);
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(onClear).toHaveBeenCalledOnce();
    rerender(bar("", []));
    expect(screen.getByRole<HTMLInputElement>("searchbox").value).toBe("");
    expect(document.activeElement).toBe(screen.getByRole("searchbox"));
  });

  test("shows the text of an address that has changed, and gets the focus with /", async () => {
    const { rerender } = render(bar("git", []));
    rerender(bar("redis", []));
    expect(screen.getByRole<HTMLInputElement>("searchbox").value).toBe("redis");
    await userEvent.keyboard("/");
    expect(document.activeElement).toBe(screen.getByRole("searchbox"));
  });
});

test("views are links with counts, and a select on narrow screens", async () => {
  const Where = () => <p>{useLocation().search}</p>;
  render(
    <MemoryRouter>
      <ViewTabs label="Views" current="open" views={[{ id: "open", label: "Open", count: 1204, to: "?view=open" }, { id: "all", label: "All", to: "?view=all" }]} />
      <Where />
    </MemoryRouter>,
  );
  const links = within(screen.getByRole("navigation", { name: "Views" })).getAllByRole("link");
  expect(links.map((link) => [link.textContent, link.getAttribute("aria-current")])).toEqual([["Open1,204", "page"], ["All", null]]);
  await userEvent.selectOptions(screen.getByRole("combobox", { name: "Views" }), "All");
  expect(screen.getByText("?view=all")).toBeTruthy();
});

describe("the side panel", () => {
  function Page({ next = true }: { next?: boolean }) {
    const [shown, setShown] = useState(false);
    return (
      <KeyboardProvider>
        <input aria-label="Text" />
        <button id="row" onClick={() => { setShown(true); }}>Row</button>
        {shown && (
          <SidePanel label="Selected case" noun="case" head="Verifying" onNext={next ? vi.fn() : undefined} onClose={() => { setShown(false); }} opener={() => document.getElementById("row")}>
            Content
          </SidePanel>
        )}
      </KeyboardProvider>
    );
  }
  const row = () => screen.getByRole("button", { name: "Row" });

  test("is a named region and no dialog; where it lies over the list it takes the focus", async () => {
    render(<Page />);
    await userEvent.click(row());
    const panel = screen.getByRole("complementary", { name: "Selected case" });
    expect(document.activeElement).toBe(panel);
    expect(screen.queryByRole("dialog")).toBeNull();
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("complementary")).toBeNull();
    expect(document.activeElement).toBe(row());
  });

  test("leaves the focus in the list where it stands beside it, and closes before a field is left", async () => {
    setMedia("(min-width: 90rem)");
    render(<Page />);
    await userEvent.click(row());
    expect(document.activeElement).toBe(row());
    await userEvent.click(screen.getByLabelText("Text"));
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("complementary")).toBeNull();
  });

  test("shuts off the list only while it covers it, and takes the focus out of it first", async () => {
    setMedia("(min-width: 90rem)");
    render(<Page />);
    await userEvent.click(row());
    const list = row();
    const panel = screen.getByRole("complementary", { name: "Selected case" });
    expect(list.hasAttribute("inert")).toBe(false);
    expect(document.activeElement).toBe(list);
    setMedia("(width < 48rem)");
    expect(list.hasAttribute("inert")).toBe(true);
    expect(document.activeElement).toBe(panel);
    setMedia("(min-width: 90rem)");
    expect(list.hasAttribute("inert")).toBe(false);
    // What has the focus in the panel keeps it.
    const next = screen.getByRole("button", { name: "Next case" });
    next.focus();
    setMedia("(width < 48rem)");
    expect(document.activeElement).toBe(next);
    await userEvent.keyboard("{Escape}");
    expect(list.hasAttribute("inert")).toBe(false);
    expect(document.activeElement).toBe(list);
  });

  test("keeps the button at the end of the list, without effect", async () => {
    render(<Page next={false} />);
    await userEvent.click(row());
    expect(screen.getByRole("button", { name: "Next case" }).getAttribute("aria-disabled")).toBe("true");
    await userEvent.click(screen.getByRole("button", { name: "Close panel" }));
    expect(document.activeElement).toBe(row());
  });
});

test("the bulk bar says to how many of the selected each act applies", async () => {
  const assign = vi.fn();
  const clear = vi.fn();
  const actions = [
    { label: "Assign owner", preposition: "to" as const, applies: 5, onSelect: assign },
    { label: "Claim fix", applies: 2, onSelect: vi.fn() },
    { label: "Check again", applies: 0, onSelect: vi.fn() },
  ];
  const { rerender } = render(<BulkBar nouns={["case", "cases"]} count={5} mix="2 Confirmed, 3 New" actions={actions} onClear={clear} />);
  const bar = within(screen.getByRole("region", { name: "Bulk actions" }));
  expect(bar.getByRole("status").textContent).toBe("5 cases selected");
  expect(bar.getAllByRole("button").map((b) => b.textContent)).toEqual(["Assign owner to 5", "Claim fix for 2 of 5", "Clear selection"]);
  await userEvent.click(bar.getByRole("button", { name: "Assign owner to 5" }));
  await userEvent.click(bar.getByRole("button", { name: "Clear selection" }));
  expect(assign).toHaveBeenCalledOnce();
  expect(clear).toHaveBeenCalledOnce();
  rerender(<BulkBar nouns={["case", "cases"]} count={0} mix="" actions={actions} onClear={clear} />);
  expect(screen.queryByRole("region")).toBeNull();
});

describe("conditions of a list", () => {
  test("loading is announced at once and drawn after 300 ms, without movement", () => {
    vi.useFakeTimers();
    try {
      const { container } = render(<Loading label="Loading cases…" rows={2} />);
      expect(screen.getByRole("status").textContent).toBe("Loading cases…");
      expect(container.querySelectorAll("[aria-hidden]")).toHaveLength(0);
      act(() => {
        vi.advanceTimersByTime(300);
      });
      expect(container.querySelectorAll("[aria-hidden]")).toHaveLength(2);
      expect(container.innerHTML).not.toContain("animate");
    } finally {
      vi.useRealTimers();
    }
  });

  test("the others say what is the case and what can be done", async () => {
    const act_ = vi.fn();
    const error = new ApiError(new Response(null, { status: 500 }), { code: "internal_error", title: "Error", detail: "It failed.", requestId: "01a288f0" });
    render(
      <>
        <EmptyState title="No cases yet" actions={<Button>Import findings</Button>}>Each stays a claim.</EmptyState>
        <NoMatch title="No case matches these filters" onClear={act_}>58 cases are hidden.</NoMatch>
        <ErrorState title="Cases could not be loaded" error={error} retrying={false} onRetry={act_} />
        <PartialNote>vp-mumbai has not reported.</PartialNote>
        <NoPermission title="You cannot open packs">Ask an admin.</NoPermission>
      </>,
    );
    expect(screen.getByRole("button", { name: "Import findings" })).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("Request id: 01a288f0");
    expect(alert.textContent).toContain("Nothing was changed.");
    await userEvent.click(within(alert).getByRole("button", { name: "Try again" }));
    expect(act_).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("status").textContent).toBe("vp-mumbai has not reported.");
    expect(screen.getByText("Ask an admin.")).toBeTruthy();
    // Red is for an exposure, an invalid field and an invalid signature.
    expect(document.body.innerHTML).not.toContain("exposed");
  });

  test("a table keeps its head without rows, and its roles where it is no table to the eye", () => {
    render(<Table label="Cases" rows={[]} rowKey={String} columns={[{ header: "Title", cell: String }]} instead={<p>None</p>} />);
    const table = within(screen.getByRole("table", { name: "Cases" }));
    expect(table.getByRole("columnheader", { name: "Title" }).getAttribute("scope")).toBe("col");
    expect(table.getByRole("cell").textContent).toBe("None");
    for (const element of screen.getByRole("table").querySelectorAll("thead, tbody, tr, th, td")) {
      expect(element.getAttribute("role")).not.toBeNull();
    }
  });
});

describe("messages", () => {
  function Buttons() {
    const messages = useMessages();
    const [n, setN] = useState(1);
    return (
      <>
        <button onClick={() => { setN(n + 1); messages.success({ title: `Success ${String(n)}`, detail: "Recorded as entry #2118." }); }}>succeed</button>
        <button onClick={() => { messages.failure({ title: "Failure", detail: "Nothing was recorded." }); }}>fail</button>
      </>
    );
  }
  beforeEach(() => {
    vi.useFakeTimers();
    render(
      <MessagesProvider>
        <Buttons />
      </MessagesProvider>,
    );
  });
  afterEach(() => {
    vi.useRealTimers();
  });
  const press = (name: string) => {
    fireEvent.click(screen.getByText(name));
  };
  const pass = (ms: number) => {
    act(() => {
      vi.advanceTimersByTime(ms);
    });
  };

  test("a success is announced politely and leaves after 6 s, unless it has the pointer or the focus", () => {
    press("succeed");
    const message = screen.getByText("Success 1");
    expect(message.closest("[role=status]")).not.toBeNull();
    pass(5900);
    fireEvent.pointerEnter(message.parentElement?.parentElement ?? message);
    pass(60_000);
    expect(screen.getByText("Success 1")).toBeTruthy();
    act(() => {
      screen.getByRole("button", { name: "Dismiss" }).focus();
    });
    fireEvent.pointerLeave(message.parentElement?.parentElement ?? message);
    pass(60_000);
    expect(screen.getByText("Success 1")).toBeTruthy();
    act(() => {
      screen.getByRole("button", { name: "Dismiss" }).blur();
    });
    pass(6000);
    expect(screen.queryByText("Success 1")).toBeNull();
  });

  test("a failure is an alert and stays until it is dismissed", () => {
    press("fail");
    pass(600_000);
    expect(screen.getByRole("alert").textContent).toBe("FailureNothing was recorded.");
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("there are at most three", () => {
    for (let i = 0; i < 5; i++) press("succeed");
    expect(screen.getAllByText(/^Success/).map((m) => m.textContent)).toEqual(["Success 3", "Success 4", "Success 5"]);
  });
});

test("nothing waits for a dialog that closes in the next task", async () => {
  render(<Opener>{(close) => <Dialog title="Form" onClose={close}>Text</Dialog>}</Opener>);
  await open();
  await userEvent.keyboard("{Escape}");
  // The event "close" of the browser arrives when the dialog is gone already.
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  await open();
  expect(screen.getByRole("dialog")).toBeTruthy();
});
