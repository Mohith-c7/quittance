import type { ComponentType, CSSProperties, ReactNode } from "react";

import { CheckIcon } from "./icons";

/** How far one link of the chain has come. */
export type LinkState =
  | "recorded"
  | "in_progress"
  | "exposed"
  | "proven"
  | "unsure"
  | "blocked"
  | "todo"
  /** The clean runs so far, out of those that the policy asks for. */
  | { clean: number; needed: number };

export const linkNames = ["Claim", "Ownership", "Reproduction", "Action", "Verification", "Closure"] as const;

/** The six links, in the order of `linkNames`. */
export type Chain = readonly [LinkState, LinkState, LinkState, LinkState, LinkState, LinkState];

/**
 * Where the server has not said it, a link holds unless it has not been reached, could not be told or is blocked. A bar
 * joins two that hold.
 */
function holdsByState(state: LinkState | undefined): boolean {
  return state !== undefined && state !== "todo" && state !== "unsure" && state !== "blocked";
}

function describe(state: LinkState): string {
  if (typeof state === "object") return `${String(state.clean)} of ${String(state.needed)} clean runs`;
  return {
    recorded: "recorded",
    in_progress: "in progress",
    exposed: "exposed at quorum",
    proven: "closed, verified",
    unsure: "could not tell",
    blocked: "blocked",
    todo: "not yet",
  }[state];
}

/** The tone of the chain in a row: how far it has come, or what stops it. */
function toneOf(chain: Chain): string {
  const [, , reproduction, action, verification, closure] = chain;
  if (closure === "proven") return "q-tone-success";
  if (closure === "recorded") return "q-tone-discovery";
  if (chain.some((state) => state === "blocked" || state === "unsure")) return "q-tone-warning";
  if (verification !== "todo") return "q-tone-info";
  if (action !== "todo") return "q-tone-high";
  return reproduction === "exposed" ? "q-tone-danger" : "q-tone-neutral";
}

interface ChainRowProps {
  chain: Chain;
  /** Which links hold, if the server says so. */
  holding?: readonly boolean[];
  large?: boolean;
}

/** The chain of a case in a row: six segments with one name. They are filled up to the first link that does not hold. */
export function ChainRow({ chain, holding, large = false }: ChainRowProps) {
  const gap = chain.findIndex((state, i) => !(holding?.[i] ?? holdsByState(state)));
  const name = chain.map((state, i) => `${linkNames[i] ?? ""}: ${describe(state)}`).join("; ");
  return (
    <span
      role="img"
      aria-label={name}
      className={`q-steps ${large ? "q-steps--large" : ""} ${toneOf(chain)}`}
      // A single property, which the Content-Security-Policy allows.
      style={{ "--n": gap === -1 ? chain.length : gap } as CSSProperties}
    />
  );
}

export interface ChainLink {
  title: string;
  state: LinkState;
  /** Whether it holds, if the server says so. */
  holds?: boolean;
  /** The icon in the ring while the link is in progress. In every other state the ring has a sign for that state. */
  Icon: ComponentType<{ className?: string }>;
  /** The ledger entry, usually a link to it. */
  entry?: ReactNode;
  fact: ReactNode;
  /** One date, or what comes next. */
  detail?: ReactNode;
}

function ring(state: LinkState): string {
  if (typeof state === "object" || state === "recorded" || state === "in_progress") return "ink";
  return state === "blocked" ? "unsure" : state;
}

function stepStyle(state: LinkState): string {
  if (typeof state === "object") return "q-tone-info";
  return {
    recorded: "q-tone-neutral",
    in_progress: "q-tone-high",
    exposed: "q-step--solid q-tone-danger",
    proven: "q-step--solid q-tone-success",
    unsure: "q-step--blocked q-tone-warning",
    blocked: "q-step--blocked q-tone-warning",
    todo: "",
  }[state];
}

function sign(state: LinkState, place: number, Icon: ChainLink["Icon"]): ReactNode {
  if (typeof state === "object") return `${String(state.clean)}/${String(state.needed)}`;
  switch (state) {
    case "recorded":
    case "proven":
      return <CheckIcon />;
    case "in_progress":
      return <Icon />;
    case "exposed":
      return "!";
    case "unsure":
    case "blocked":
      return "?";
    case "todo":
      return place;
  }
}

/**
 * The chain at the head of a page. The line between two links is dark only where both hold, so a gap stays visible. Tests
 * find the drawings by `link-drawing` and its data.
 */
export function ChainBand({ label, links }: { label: string; links: readonly ChainLink[] }) {
  return (
    <div className="q-frame">
      <div className="q-card__body">
        <ol className="q-stepper chain" aria-label={label}>
          {links.map(({ title, state, holds, Icon, entry, fact, detail }, i) => {
            const last = i === links.length - 1;
            const next = links[i + 1];
            const joined = (holds ?? holdsByState(state)) && (next?.holds ?? holdsByState(next?.state));
            const hasDetail = detail !== undefined && detail !== false;
            return (
              <li key={title} className={`q-step ${joined ? "q-step--held" : ""} ${stepStyle(state)}`}>
                <div
                  aria-hidden="true"
                  className="q-step__track link-drawing"
                  data-ring={ring(state)}
                  data-joined={joined ? "" : undefined}
                  data-open={!last && !joined ? "" : undefined}
                >
                  <span className="q-step__ring">{sign(state, i + 1, Icon)}</span>
                  <span className="q-step__line" />
                </div>
                <h3 className={`q-step__title ${state === "todo" ? "q-subtle" : ""}`}>{title}</h3>
                <span className="sr-only">{describe(state)}. </span>
                <div className="q-step__fact wrap-anywhere">{fact}</div>
                {(entry !== undefined || hasDetail) && (
                  <div className="q-step__fact wrap-anywhere">
                    {entry} {detail}
                  </div>
                )}
              </li>
            );
          })}
        </ol>
      </div>
    </div>
  );
}

export interface Slot {
  ring: "clear" | "todo";
  content: ReactNode;
  children: ReactNode;
}

/** The clean runs that a closure needs, side by side. */
export function Slots({ slots }: { slots: readonly Slot[] }) {
  return (
    <ol className="slots grid grid-cols-[repeat(auto-fit,minmax(min(8.5rem,100%),1fr))] gap-2">
      {slots.map(({ ring, content, children }, i) => (
        <li key={i} className={`q-message ${ring === "clear" ? "q-tone-info" : ""}`}>
          {content}
          <div className="q-text-s min-w-0 flex-1">{children}</div>
        </li>
      ))}
    </ol>
  );
}
