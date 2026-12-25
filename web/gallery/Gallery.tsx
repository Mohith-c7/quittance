import { useRef, useState, type ReactNode } from "react";

import { usePreference } from "../src/preference";
import { themeOptions, themePreference } from "../src/theme";
import { Badge } from "../src/ui/Badge";
import { BulkBar } from "../src/ui/BulkBar";
import { Button, IconButton, Key } from "../src/ui/Button";
import { CaseStateMark, caseStates, type CaseState } from "../src/ui/CaseState";
import { Card } from "../src/ui/Card";
import { ChainBand, ChainRow } from "../src/ui/Chain";
import { ClosureProgress } from "../src/ui/ClosureProgress";
import { ConfirmDialog } from "../src/ui/ConfirmDialog";
import { Digest } from "../src/ui/Copy";
import { CancelButton, Dialog } from "../src/ui/Dialog";
import { Due } from "../src/ui/Due";
import { Fact, Facts } from "../src/ui/Facts";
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

const severities: Severity[] = ["critical", "high", "medium", "low", "info"];
const states = Object.keys(caseStates) as CaseState[];
const entry = (seq: number) => (
  <a href={`#entry-${String(seq)}`} className="q-mono">
    #{seq}
  </a>
);

/** One condition or one group of marks, as a card. */
function Frame({ caption, children }: { caption: string; children: ReactNode }) {
  return (
    <div className="q-card">
      <p className="q-card__head q-text-s q-subtle">{caption}</p>
      <div className="q-card__body">{children}</div>
    </div>
  );
}

const Two = ({ children }: { children: ReactNode }) => <div className="grid items-start gap-6 lg:grid-cols-2">{children}</div>;

/** A part of the gallery whose content brings its own cards. */
function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="q-stack q-gap-4">
      <h2 className="q-h2">{title}</h2>
      {children}
    </section>
  );
}

/** Every component of src/ui in its states. Tests drive it and reviewers look at it. */
export function Gallery() {
  const [theme, setTheme] = usePreference(themePreference);
  return (
    <main id="main" tabIndex={-1} data-marker={marker} className="px-gutter py-6 outline-none">
      <div className="q-page">
        <PageHeader
          title="Component gallery"
          description="Every part that the screens share. Invented data throughout; not a part of the product."
          actions={
            <Menu trigger="Theme">
              <MenuChoice label="Theme" value={theme} options={themeOptions} onChange={setTheme} />
            </Menu>
          }
        />
        <Tones />
        <States />
        <Marks />
        <Group title="The chain of a page">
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
        </Group>
        <Witnesses />
        <Lists />
        <Forms />
        <Conditions />
        <Parts />
        <Card title="Messages, notes and small parts">
          <Messages />
        </Card>
        <Card title="Icons">
          <ul className="flex flex-wrap gap-x-5 gap-y-2">
            {Object.entries(icons).map(([name, Icon]) => (
              <li key={name} className="q-row q-text-s">
                <Icon />
                {name.replace("Icon", "")}
              </li>
            ))}
          </ul>
        </Card>
      </div>
    </main>
  );
}

function States() {
  return (
    <Card title="Case states">
      <Table
        label="Case states"
        rows={states}
        rowKey={(state) => state}
        columns={[
          { header: "Label", cell: (state) => <CaseStateMark state={state} /> },
          { header: "API value", wide: "code", from: "lg", cell: (state) => <code>{state}</code> },
          { header: "Meaning", wide: true, cell: (state) => caseStates[state].meaning },
          { header: "Chain", cell: (state) => <ChainRow chain={chains[state]} /> },
        ]}
      />
      <p className="q-row q-row--wrap q-gap-4">
        More links
        <ChainRow chain={["recorded", "blocked", "todo", "todo", "todo", "todo"]} />
        <ChainRow chain={["recorded", "recorded", "unsure", "todo", "todo", "todo"]} />
        <ChainRow chain={["recorded", "recorded", "exposed", "recorded", { clean: 4, needed: 5 }, "todo"]} />
        <ChainRow chain={["recorded", "recorded", "exposed", "recorded", { clean: 4, needed: 7 }, "todo"]} />
        <ChainRow chain={chains.verifying} large />
      </p>
    </Card>
  );
}

const tones = {
  neutral: "Not reproduced, revoked, nothing to say",
  brand: "New, your move, a selection",
  info: "Not exposed, a clean run, Verifying",
  success: "Closed, verified; proven; valid",
  warning: "Could not tell, stopped, Risk accepted",
  high: "Remediating, High severity",
  danger: "Exposed, Confirmed, overdue, invalid",
  discovery: "Closed, attested",
};
// Written out, so that Tailwind and a search find them.
const toneStyles: Record<keyof typeof tones, string> = {
  neutral: "q-tone-neutral",
  brand: "q-tone-brand",
  info: "q-tone-info",
  success: "q-tone-success",
  warning: "q-tone-warning",
  high: "q-tone-high",
  danger: "q-tone-danger",
  discovery: "q-tone-discovery",
};

function Tones() {
  return (
    <Card title="Tones" note="A component takes its colour from one of these.">
      <ul className="grid gap-3 lg:grid-cols-2">
        {Object.entries(tones).map(([name, use]) => (
          <li key={name} className={`q-message q-row--wrap ${toneStyles[name as keyof typeof tones]}`}>
            <span className="q-lozenge">{name}</span>
            <span className="q-lozenge q-lozenge--bold">{name}</span>
            <span className="q-lozenge q-lozenge--outline">{name}</span>
            <span className="q-text-s q-subtle">{use}</span>
          </li>
        ))}
      </ul>
    </Card>
  );
}

function Marks() {
  return (
    <Group title="Outcomes, severity, due dates, digests">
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
    </Group>
  );
}

function Witnesses() {
  const [chosen, setChosen] = useState("r6");
  return (
    <Card title="What each vantage point saw" note="Choose a run to read its evidence.">
      <div className="grid gap-8 xl:grid-cols-[minmax(0,1fr)_20rem]">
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
    </Card>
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
    <Group title="Views, filters, panel and bulk actions">
      <ViewTabs
        label="Views"
        current="open"
        views={[
          { id: "open", label: "Open", count: 1204, to: "?view=open" },
          { id: "overdue", label: "Overdue", count: 3, to: "?view=overdue" },
          { id: "all", label: "All", to: "?view=all" },
        ]}
      />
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
      <div ref={list} className="flex gap-6">
        <div className="q-stack q-gap-4 min-w-0 flex-1">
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
                    className="q-link--strong"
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
            <div className="q-stack q-gap-1">
              <h2 className="q-h2">{row.title}</h2>
              <p className="q-mono q-subtle">{row.host}</p>
            </div>
            <ChainRow chain={chains[row.state]} large />
          </SidePanel>
        )}
      </div>
    </Group>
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
    <Card title="Buttons, menus, forms and dialogs">
      <div className="q-row q-row--wrap">
        <Button variant="primary">
          Propose action
          <Key>p</Key>
        </Button>
        <Button>Claim fix</Button>
        <Button variant="quiet">Compact</Button>
        <Button size="small">Small</Button>
        <Button size="large">Large</Button>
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
      <div className="q-row q-row--wrap">
        <Button unavailable="You cannot approve your own proposal. Another approver can.">Approve and send</Button>
        <Button>Withdraw my proposal</Button>
      </div>
      <div className="q-row q-row--wrap">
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
      <Form fields={["reason", "until", "role"]} error={null} label="Accept the risk" className="q-form max-w-form" onSubmit={() => undefined}>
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
    </Card>
  );
}

function Conditions() {
  return (
    <Group title="Conditions of a list">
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
    </Group>
  );
}

/** What screens write with the classes alone. */
function Parts() {
  const [on, setOn] = useState(true);
  return (
    <Group title="Parts without a component of their own">
      <div className="q-tiles">
        <div className="q-card q-stat">
          <span className="q-stat__label">Your move</span>
          <span className="q-stat__value">31</span>
          <span className="q-stat__meta">of 65 open cases</span>
        </div>
        <div className="q-card q-stat q-tone-danger">
          <span className="q-stat__label">Overdue</span>
          <span className="q-stat__value">3</span>
          <span className="q-stat__meta">the oldest for 2 d</span>
        </div>
      </div>
      <Two>
        <Frame caption="Status, initials, keys and a switch">
          <div className="q-row q-row--wrap q-gap-4">
            <span className="q-status q-tone-success">Reporting</span>
            <span className="q-status q-tone-warning">Not reporting</span>
            <span className="q-status q-tone-neutral">Revoked</span>
          </div>
          <div className="q-row q-row--wrap q-gap-4">
            <span className="q-avatar">AR</span>
            <span className="q-avatar q-avatar--square q-tone-neutral">EC</span>
            <span className="q-avatar q-avatar--lg q-tone-info">AR</span>
            <span className="q-badge">31</span>
            <span className="q-badge q-tone-brand">2</span>
            <kbd className="q-kbd">Ctrl K</kbd>
          </div>
          <span className="q-row">
            <button
              type="button"
              role="switch"
              aria-checked={on}
              aria-label="Single-key shortcuts"
              className="q-toggle"
              onClick={() => {
                setOn(!on);
              }}
            />
            Single-key shortcuts
          </span>
          <label className="q-check">
            <input type="checkbox" className="q-toggle" defaultChecked />A switch that is a checkbox
          </label>
          <label className="q-check">
            <input type="checkbox" className="q-toggle" disabled />A switch that is not available
          </label>
          <fieldset>
            <legend className="q-label mb-2">Density</legend>
            <div className="q-segmented">
              {["System", "Comfortable", "Compact"].map((name) => (
                <label key={name} className="q-btn">
                  <input type="radio" name="density" value={name} defaultChecked={name === "System"} className="q-sr" />
                  {name}
                </label>
              ))}
            </div>
          </fieldset>
        </Frame>
        <Frame caption="A record in order, and what a person copies">
          <ol className="q-timeline">
            <li className="q-timeline__item q-tone-info">
              <span className="q-strong">Not exposed, 2 of 3 agreed</span>
              <span className="q-text-s q-subtle">Clean run 2 of 3</span>
            </li>
            <li className="q-timeline__item q-tone-warning">
              <span className="q-strong">Could not tell</span>
              <span className="q-text-s q-subtle">The count stays at 1</span>
            </li>
            <li className="q-timeline__item q-tone-danger">
              <span className="q-strong">Exposed, 2 of 3 agreed</span>
              <span className="q-text-s q-subtle">The count is back at 0</span>
            </li>
          </ol>
          <pre className="q-codeblock">quittance verify pack.json --trusted-key {fingerprint}</pre>
        </Frame>
      </Two>
    </Group>
  );
}

function Messages() {
  const messages = useMessages();
  return (
    <div className="grid gap-3">
      <div className="q-row q-row--wrap">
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
