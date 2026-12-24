import { useRef, useState, type ReactNode } from "react";

import { usePreference } from "../src/preference";
import { themeOptions, themePreference } from "../src/theme";
import { Badge } from "../src/ui/Badge";
import { BulkBar } from "../src/ui/BulkBar";
import { Button, IconButton, Key } from "../src/ui/Button";
import { CaseStateMark, caseStates, type CaseState } from "../src/ui/CaseState";
import { ChainBand, ChainRow } from "../src/ui/Chain";
import { ClosureProgress } from "../src/ui/ClosureProgress";
import { ConfirmDialog } from "../src/ui/ConfirmDialog";
import { Digest } from "../src/ui/Copy";
import { CancelButton, Dialog } from "../src/ui/Dialog";
import { Due } from "../src/ui/Due";
import { Fact, Facts, Section } from "../src/ui/Facts";
import { FilterBar, type Facet } from "../src/ui/FilterBar";
import { Actions, Checkbox, ChoiceField, DateField, Form, SelectField, TextField } from "../src/ui/Form";
import * as icons from "../src/ui/icons";
import { Menu, MenuChoice, MenuItem } from "../src/ui/Menu";
import { useMessages } from "../src/ui/Messages";
import { Note, Notice } from "../src/ui/Notice";
import { OneTimeSecret } from "../src/ui/OneTimeSecret";
import { OutcomeMark, SingleVantagePoint, undecidedText, Verdict } from "../src/ui/Outcome";
import { PageHeader } from "../src/ui/PageHeader";
import { SeverityMark, type Severity } from "../src/ui/Severity";
import { SidePanel } from "../src/ui/SidePanel";
import { EmptyState, ErrorState, Loading, NoMatch, NoPermission, PartialNote } from "../src/ui/States";
import { Table } from "../src/ui/Table";
import { Time } from "../src/ui/Time";
import { ViewTabs } from "../src/ui/ViewTabs";
import { WitnessTable } from "../src/ui/WitnessTable";
import { ago, ahead, chains, digest, fingerprint, marker, runs, witnesses } from "./sample";

const severities: Severity[] = ["critical", "high", "medium", "low"];
const states = Object.keys(caseStates) as CaseState[];
const entry = (seq: number) => (
  <a href={`#entry-${String(seq)}`} className="link data">
    #{seq}
  </a>
);

function Frame({ caption, children }: { caption: string; children: ReactNode }) {
  return (
    <div className="min-w-0 rounded-frame border border-line-strong">
      <p className="rounded-t-frame border-b border-line bg-sunken px-3.5 py-1.5 text-small text-ink-2">{caption}</p>
      <div className="p-4">{children}</div>
    </div>
  );
}

const Two = ({ children }: { children: ReactNode }) => <div className="grid gap-5 lg:grid-cols-2">{children}</div>;

/** Every component of src/ui in its states. Tests drive it and reviewers look at it. */
export function Gallery() {
  const [theme, setTheme] = usePreference(themePreference);
  return (
    <main id="main" tabIndex={-1} data-marker={marker} className="px-gutter py-4 outline-none">
      <PageHeader
        title="Component gallery"
        description="Every part that the screens share. Invented data throughout; not a part of the product."
        actions={
          <Menu trigger="Theme">
            <MenuChoice label="Theme" value={theme} options={themeOptions} onChange={setTheme} />
          </Menu>
        }
      />
      <div className="grid gap-10">
        <States />
        <Marks />
        <Section title="The chain of a page">
          <div className="-mx-gutter">
            <ChainBand
              label="From claim to verified closure"
              links={[
                { title: "Claim", state: "recorded", Icon: icons.NewIcon, entry: entry(1841), fact: "nuclei import", detail: <Time value={ago(151)} /> },
                { title: "Ownership", state: "recorded", Icon: icons.KeyIcon, entry: entry(2109), fact: "example.com proven by DNS", detail: "Renewed today" },
                { title: "Reproduction", state: "exposed", Icon: icons.ExposedIcon, entry: entry(1846), fact: "Exposed, 2 of 3 agreed", detail: <Time value={ago(149.7)} /> },
                { title: "Action", state: "recorded", Icon: icons.ActionIcon, entry: entry(1990), fact: "Fix claimed by Asha Rao", detail: "Second attempt" },
                { title: "Verification", state: { clean: 2, needed: 3 }, Icon: icons.VerifyingIcon, fact: "2 of 3 clean runs", detail: "Next check in 1 h 24 m" },
                { title: "Closure", state: "todo", Icon: icons.ClosureIcon, fact: "Not closed", detail: "Stays on watch after closing" },
              ]}
            />
            <ChainBand
              label="From a domain to a proof"
              links={[
                { title: "Domain added", state: "recorded", Icon: icons.KeyIcon, entry: entry(2104), fact: "example.org" },
                { title: "Record published", state: "in_progress", Icon: icons.RecordIcon, fact: "Seen on one name server of two" },
                { title: "Quorum agrees", state: "unsure", Icon: icons.CouldNotTellIcon, fact: "1 of 3, two needed" },
                { title: "Control proven", state: { clean: 4, needed: 7 }, Icon: icons.KeyIcon, fact: "Not yet" },
              ]}
            />
          </div>
        </Section>
        <Witnesses />
        <Lists />
        <Forms />
        <Conditions />
        <Section title="Messages, notes and small parts">
          <Messages />
        </Section>
        <Section title="Icons">
          <ul className="flex flex-wrap gap-x-5 gap-y-2">
            {Object.entries(icons).map(([name, Icon]) => (
              <li key={name} className="flex items-center gap-1.5 text-small">
                <Icon />
                {name.replace("Icon", "")}
              </li>
            ))}
          </ul>
        </Section>
      </div>
    </main>
  );
}

function States() {
  return (
    <Section title="Case states">
      <Table
        label="Case states"
        rows={states}
        rowKey={(state) => state}
        columns={[
          { header: "Label", cell: (state) => <CaseStateMark state={state} /> },
          { header: "API value", wide: "code", cell: (state) => <code>{state}</code> },
          { header: "Meaning", wide: true, cell: (state) => caseStates[state].meaning },
          { header: "Chain", cell: (state) => <ChainRow chain={chains[state]} /> },
        ]}
      />
      <p className="mt-3 flex flex-wrap items-center gap-4">
        More links
        <ChainRow chain={["recorded", "blocked", "todo", "todo", "todo", "todo"]} />
        <ChainRow chain={["recorded", "recorded", "unsure", "todo", "todo", "todo"]} />
        <ChainRow chain={["recorded", "recorded", "exposed", "recorded", { clean: 4, needed: 5 }, "todo"]} />
        <ChainRow chain={["recorded", "recorded", "exposed", "recorded", { clean: 4, needed: 7 }, "todo"]} />
        <ChainRow chain={chains.verifying} large />
      </p>
    </Section>
  );
}

function Marks() {
  return (
    <Section title="Outcomes, severity, due dates, digests">
      <Two>
        <Frame caption="Outcome of a check, and of a proof of ownership">
          <div className="grid grid-cols-2 gap-2">
            {(["exposed", "not_exposed", "inconclusive"] as const).flatMap((outcome) => [
              <OutcomeMark key={outcome} outcome={outcome} />,
              <OutcomeMark key={`${outcome} proof`} outcome={outcome} proof />,
            ])}
          </div>
        </Frame>
        <Frame caption="Verdict of a run">
          <div className="grid gap-2">
            <Verdict outcome="exposed" agreeing={2} total={3} policyTotal={3} />
            <Verdict outcome="not_exposed" agreeing={3} total={3} policyTotal={3} />
            <Verdict outcome="inconclusive" agreeing={1} total={3} policyTotal={3} />
            <Verdict outcome="exposed" agreeing={1} total={1} policyTotal={1} />
            <p>{undecidedText("split", { count: 1, total: 3, needed: 2 })}</p>
            <p>{undecidedText("insufficient_results", { count: 1, total: 3, needed: 2 })}</p>
            <p>{undecidedText("insufficient_vantages", { count: 1, total: 3, needed: 2 })}</p>
          </div>
        </Frame>
        <Frame caption="Severity">
          <div className="grid justify-items-start gap-2">
            {severities.map((severity) => (
              <SeverityMark key={severity} severity={severity} />
            ))}
          </div>
        </Frame>
        <Frame caption="Facts">
          <Facts>
            <Fact label="In time">
              <Due value={ahead(75)} />
            </Fact>
            <Fact label="Today">
              <Due value={ahead(22.2)} />
            </Fact>
            <Fact label="Past due">
              <Due value={ago(50)} />
            </Fact>
            <Fact label="No date yet">
              <Due value={undefined} />
            </Fact>
            <Fact label="Policy N = 1">
              <SingleVantagePoint />
            </Fact>
            <Fact label="Intent digest">
              <Digest label="intent digest" value={digest} />
            </Fact>
            <Fact label="Ledger key">
              <Digest label="ledger key fingerprint" value={fingerprint} />
            </Fact>
            <Fact label="Observed">
              <Time value={ago(0.1)} seconds />
            </Fact>
          </Facts>
        </Frame>
      </Two>
    </Section>
  );
}

function Witnesses() {
  const [chosen, setChosen] = useState("r6");
  return (
    <Section title="What each vantage point saw" note="Choose a run to read its evidence.">
      <div className="grid gap-8 xl:grid-cols-[minmax(0,1fr)_21.75rem]">
        <WitnessTable runs={runs} witnesses={witnesses} chosen={chosen} onChoose={setChosen} />
        <div className="grid content-start gap-8">
          <ClosureProgress
            needed={3}
            clean={[
              { time: ago(47), entry: entry(1994) },
              { time: ago(23), entry: entry(2063) },
            ]}
            next={ahead(1.4)}
            minimumMs={48 * 3_600_000}
            attempt={{ start: ago(47.5), end: ahead(120) }}
          />
          <ClosureProgress
            needed={7}
            clean={[]}
            next={ahead(1.4)}
            minimumMs={48 * 3_600_000}
            attempt={{ start: ago(47.5), end: ahead(12) }}
            reset="The count is back at 0: vp-mumbai still saw it."
            single
          />
        </div>
      </div>
    </Section>
  );
}

interface Row {
  id: string;
  title: string;
  host: string;
  state: CaseState;
  severity: Severity;
}

const rows: Row[] = [
  { id: "pg", title: "PostgreSQL port 5432 open", host: "db-legacy.example.com", state: "confirmed", severity: "critical" },
  { id: "env", title: "Environment file readable", host: "staging.example.com", state: "remediating", severity: "critical" },
  { id: "git", title: "Git configuration readable", host: "shop.example.com", state: "verifying", severity: "high" },
];

function Lists() {
  const [text, setText] = useState("");
  const [chosen, setChosen] = useState<Record<string, string[]>>({ state: [], severity: [] });
  const [selected, setSelected] = useState<string[]>([]);
  const [open, setOpen] = useState<string | null>(null);
  const list = useRef<HTMLDivElement>(null);
  const facets: Facet[] = [
    {
      id: "state",
      label: "State",
      chosen: chosen["state"] ?? [],
      options: (["confirmed", "remediating", "verifying"] as const).map((state) => ({
        value: state,
        label: <CaseStateMark state={state} />,
        count: rows.filter((row) => row.state === state).length,
      })),
    },
    {
      id: "severity",
      label: "Severity",
      chosen: chosen["severity"] ?? [],
      options: severities.map((severity) => ({
        value: severity,
        label: <SeverityMark severity={severity} />,
        count: rows.filter((row) => row.severity === severity).length,
      })),
    },
  ];
  const clear = () => {
    setText("");
    setChosen({ state: [], severity: [] });
  };
  const match = (id: string, value: string) => (chosen[id] ?? []).length === 0 || chosen[id]?.includes(value) === true;
  const shown = rows.filter(
    (row) => `${row.title} ${row.host}`.toLowerCase().includes(text.toLowerCase()) && match("state", row.state) && match("severity", row.severity),
  );
  const at = shown.findIndex(({ id }) => id === open);
  const row = shown[at];
  const step = (by: number) => {
    const next = shown[at + by];
    return next === undefined
      ? undefined
      : () => {
          setOpen(next.id);
        };
  };
  return (
    <Section title="Views, filters, panel and bulk actions">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <ViewTabs
          label="Views"
          current="open"
          views={[
            { id: "open", label: "Open", count: 1204, to: "?view=open" },
            { id: "overdue", label: "Overdue", count: 3, to: "?view=overdue" },
            { id: "all", label: "All", to: "?view=all" },
          ]}
        />
      </div>
      <FilterBar
        label="Filter cases"
        hint="Filter by host or title"
        text={text}
        onText={setText}
        facets={facets}
        onFacet={(id, values) => {
          setChosen({ ...chosen, [id]: values });
        }}
        onClear={clear}
      >
        Sorted by due date
      </FilterBar>
      <div ref={list} className="mt-3 flex border-t border-line">
        <div className={`min-w-0 flex-1 border-line ${row === undefined ? "" : "2xl:border-r"}`}>
          <Table
            label="Cases"
            rows={shown}
            rowKey={({ id }) => id}
            instead={
              shown.length === 0 ? (
                <NoMatch title="No case matches these filters" onClear={clear}>
                  3 cases are hidden.
                </NoMatch>
              ) : undefined
            }
            columns={[
              {
                header: "Select",
                headerHidden: true,
                cell: ({ id, title }) => (
                  <input
                    type="checkbox"
                    aria-label={`Select ${title}`}
                    className="block size-4 max-md:size-6"
                    checked={selected.includes(id)}
                    onChange={(event) => {
                      setSelected(event.currentTarget.checked ? [...selected, id] : selected.filter((other) => other !== id));
                    }}
                  />
                ),
              },
              { header: "Severity", cell: ({ severity }) => <SeverityMark severity={severity} /> },
              {
                header: "Exposure",
                wide: true,
                cell: ({ id, title }) => (
                  <button
                    type="button"
                    id={`open-${id}`}
                    className="min-h-6 text-left font-medium max-md:min-h-11"
                    onClick={() => {
                      setOpen(id);
                    }}
                  >
                    {title}
                  </button>
                ),
              },
              { header: "State", cell: ({ state }) => <CaseStateMark state={state} /> },
            ]}
          />
          <div className="mt-3">
            <BulkBar
              nouns={["case", "cases"]}
              count={selected.length}
              mix={`${String(selected.length)} selected of ${String(rows.length)}`}
              actions={[
                { label: "Assign owner", preposition: "to", applies: selected.length, onSelect: () => undefined },
                { label: "Claim fix", applies: Math.min(1, selected.length), onSelect: () => undefined },
              ]}
              onClear={() => {
                setSelected([]);
              }}
            />
          </div>
        </div>
        {row !== undefined && (
          <SidePanel
            label="Selected case"
            noun="case"
            slide
            head={
              <>
                <CaseStateMark state={row.state} />
                <SeverityMark severity={row.severity} />
              </>
            }
            onPrevious={step(-1)}
            onNext={step(1)}
            onClose={() => {
              setOpen(null);
            }}
            opener={() => list.current?.querySelector<HTMLElement>(`#open-${row.id}`) ?? null}
          >
            <h2>{row.title}</h2>
            <p className="data text-ink-2">{row.host}</p>
            <div className="mt-3">
              <ChainRow chain={chains[row.state]} large />
            </div>
          </SidePanel>
        )}
      </div>
    </Section>
  );
}

function Forms() {
  const [open, setOpen] = useState<"form" | "confirm" | "secret" | null>(null);
  const [saved, setSaved] = useState(0);
  const [pending, setPending] = useState(false);
  const close = () => {
    setOpen(null);
  };
  return (
    <Section title="Buttons, menus, forms and dialogs">
      <div className="mb-5 flex flex-wrap items-center gap-2">
        <Button variant="primary">
          Propose action
          <Key>p</Key>
        </Button>
        <Button>Claim fix</Button>
        <Button variant="quiet">Compact</Button>
        <Button
          pending={pending}
          pendingLabel="Approving…"
          onClick={() => {
            setPending(true);
          }}
        >
          Approve and send
        </Button>
        <IconButton label="Next case" shortcut="j">
          <icons.DownIcon />
        </IconButton>
        <Badge>Revoked</Badge>
        <Menu align="start" trigger="Actions">
          <MenuItem
            text="Change role…"
            onSelect={() => {
              setOpen("form");
            }}
          />
          <MenuItem
            text="Disable…"
            onSelect={() => {
              setOpen("confirm");
            }}
          />
        </Menu>
      </div>
      <div className="mb-5 flex flex-wrap items-center gap-2">
        <Button unavailable="You cannot approve your own proposal. Another approver can.">Approve and send</Button>
        <Button>Withdraw my proposal</Button>
      </div>
      <div className="mb-5 flex flex-wrap gap-2">
        <Button
          onClick={() => {
            setOpen("form");
          }}
        >
          Open a form
        </Button>
        <Button
          onClick={() => {
            setOpen("confirm");
          }}
        >
          Open a confirmation
        </Button>
        <Button
          onClick={() => {
            setOpen("secret");
          }}
        >
          Open a secret
        </Button>
        <span data-testid="saved">Saved {saved} times</span>
      </div>
      <Form fields={["reason", "until", "role"]} error={null} label="Accept the risk" className="grid max-w-form gap-4" onSubmit={() => undefined}>
        <TextField name="reason" label="Why is this acceptable?" hint="It becomes part of the signed record." required />
        <DateField name="until" label="Accepted until" optional />
        <SelectField name="role" label="Role" options={[{ value: "viewer", label: "Viewer" }]} />
        <ChoiceField
          name="scope"
          label="Applies to"
          defaultValue="case"
          options={[
            { value: "case", label: "This case", description: "Other cases of the host stay as they are." },
            { value: "host", label: "The host", description: "Every open case of the host." },
          ]}
        />
        <Checkbox>I checked this myself</Checkbox>
        <Actions>
          <Button type="submit" variant="primary">
            Accept the risk
          </Button>
        </Actions>
      </Form>
      {open === "form" && (
        <Dialog title="Add a team" description="Cases can be routed to it." onClose={close}>
          <Form
            fields={["name"]}
            error={null}
            onSubmit={() => {
              setSaved((n) => n + 1);
              close();
            }}
          >
            <TextField name="name" label="Name" required />
            <Actions>
              <Button type="submit" variant="primary">
                Add the team
              </Button>
              <CancelButton />
            </Actions>
          </Form>
        </Dialog>
      )}
      {open === "confirm" && (
        <ConfirmDialog
          title="Revoke the key CI import?"
          description="Programs that use it lose access at once. This cannot be undone."
          action="Revoke the key"
          pendingAction="Revoking…"
          pending={false}
          error={null}
          onConfirm={() => {
            setSaved((n) => n + 1);
            close();
          }}
          onClose={close}
        />
      )}
      {open === "secret" && (
        <OneTimeSecret
          title="Copy this API key now"
          description="It is stored as a hash and cannot be shown again. If you lose it, revoke it and create another."
          label="API key"
          value="sample-key-that-is-not-a-real-secret"
          confirmation="I have stored the key"
          onDone={close}
        />
      )}
    </Section>
  );
}

function Conditions() {
  return (
    <Section title="Conditions of a list">
      <Two>
        <Frame caption="Loading, after 300 ms">
          <Loading label="Loading cases…" />
        </Frame>
        <Frame caption="Nothing here yet">
          <EmptyState Icon={icons.NewIcon} title="No cases yet" actions={<Button variant="primary">Import findings</Button>}>
            Import findings from a scanner. Each stays a claim until our checks reproduce it.
          </EmptyState>
        </Frame>
        <Frame caption="Filters match nothing">
          <NoMatch title="No case matches these filters" onClear={() => undefined}>
            Severity is Critical and owner is Network. 58 open cases are hidden.
          </NoMatch>
        </Frame>
        <Frame caption="The server failed">
          <ErrorState title="Cases could not be loaded" error={new Error("sample")} retrying={false} onRetry={() => undefined} />
        </Frame>
        <Frame caption="No permission">
          <NoPermission title="You cannot open evidence packs">
            Your role is Analyst. Approvers and admins can export packs. Ask an admin of Example Corp if you need this.
          </NoPermission>
        </Frame>
        <Frame caption="Partly available">
          <PartialNote action={<Button>Try again</Button>}>
            <b>vp-mumbai has not reported since 06:12 UTC.</b> Some runs may end as Could not tell.
          </PartialNote>
        </Frame>
      </Two>
    </Section>
  );
}

function Messages() {
  const messages = useMessages();
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap gap-2">
        <Button
          onClick={() => {
            messages.success({
              title: "Approval recorded as entry #2118",
              detail: "The request to platform-tickets is being sent.",
              action: entry(2118),
            });
          }}
        >
          Show a success
        </Button>
        <Button
          onClick={() => {
            messages.failure({ title: "The approval was not recorded", detail: "The case is now Verifying." });
          }}
        >
          Show a failure
        </Button>
      </div>
      <Note tone="unsure">Only one vantage point could decide, and two must agree.</Note>
      <Note tone="exposed">Two vantage points read the file.</Note>
      <Note tone="clear">Three vantage points did not see it.</Note>
      <Note>
        <b>What will be recorded.</b> Your name, this digest and the time.
      </Note>
      <Notice tone="error">The server could not be reached.</Notice>
    </div>
  );
}
