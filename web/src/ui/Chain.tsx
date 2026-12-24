import { Fragment, type ComponentType, type CSSProperties, type ReactNode } from "react";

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

/** More pips than this cannot be told apart. */
const mostPips = 5;

const Pips = ({ x, y, clean, needed, step, r }: Record<"x" | "y" | "clean" | "needed" | "step" | "r", number>) =>
  Array.from({ length: needed }, (_, i) => (
    <circle
      key={i}
      className={i < clean ? "chain-pip" : "chain-pip-open"}
      cx={x + (i - (needed - 1) / 2) * step}
      cy={y}
      r={r}
    />
  ));

interface ChainRowProps {
  chain: Chain;
  /** Which links hold, if the server says so. */
  holding?: readonly boolean[];
  large?: boolean;
}

/** The chain of a case in a row: one drawing with one name. */
export function ChainRow({ chain, holding, large = false }: ChainRowProps) {
  const holds = (i: number) => holding?.[i] ?? holdsByState(chain[i]);
  const name = chain.map((state, i) => `${linkNames[i] ?? ""}: ${describe(state)}`).join("; ");
  const left = (i: number) => 1 + i * 20.4;
  return (
    <svg
      viewBox="0 0 118 14"
      role="img"
      aria-label={name}
      // The panel shows it half as large again.
      className={`chain-row ${large ? "h-5.25 w-44" : ""}`}
    >
      {chain.map((state, i) => {
        const x = left(i);
        const ring = typeof state === "object" || state === "recorded" || state === "in_progress";
        return (
          <Fragment key={linkNames[i]}>
            <rect
              className={ring ? "ring" : state === "blocked" ? "unsure" : state}
              x={x}
              y="2"
              width="14"
              height="10"
              rx="5"
            />
            {state === "in_progress" && <circle className="dot" cx={x + 7} cy="7" r="2" />}
            {typeof state === "object" &&
              (state.needed > mostPips ? (
                <path className="half" d={`M${String(x + 7)} 2h-2a5 5 0 0 0 0 10h2z`} />
              ) : (
                <Pips x={x + 7} y={7} step={Math.min(3.4, 9.6 / state.needed)} r={state.needed > 3 ? 0.85 : 1.1} {...state} />
              ))}
          </Fragment>
        );
      })}
      {chain.map(
        (_, i) =>
          holds(i) &&
          holds(i + 1) && (
            <path key={linkNames[i]} className="bar" d={`M${String(left(i) + 11)} 7h12.4`} />
          ),
      )}
    </svg>
  );
}

export interface ChainLink {
  title: string;
  state: LinkState;
  /** Whether it holds, if the server says so. */
  holds?: boolean;
  /** The icon in the ring. A link with clean runs shows those instead. */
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

interface LinkDrawingProps {
  ring: string;
  joined: boolean;
  /** A dashed line leads to the next link. */
  open: boolean;
  children: ReactNode;
}

function LinkDrawing({ ring, joined, open, children }: LinkDrawingProps) {
  return (
    <div
      aria-hidden="true"
      className="link-drawing"
      data-ring={ring}
      data-joined={joined ? "" : undefined}
      data-open={open ? "" : undefined}
    >
      <span>{children}</span>
    </div>
  );
}

/** Sets the number of columns. It is a single property, which the Content-Security-Policy allows. */
const columns = (count: number) => ({ "--count": count }) as CSSProperties;

/** The chain at the head of a page. It runs across, and down the page on a phone. */
export function ChainBand({ label, links }: { label: string; links: readonly ChainLink[] }) {
  return (
    <div className="border-y border-line bg-sunken px-gutter py-4">
      <ol className="chain" aria-label={label} style={columns(links.length)}>
        {links.map(({ title, state, holds, Icon, entry, fact, detail }, i) => {
          const last = i === links.length - 1;
          const next = links[i + 1];
          const joined = (holds ?? holdsByState(state)) && (next?.holds ?? holdsByState(next?.state));
          return (
            <li key={title}>
              <LinkDrawing ring={ring(state)} joined={joined} open={!last && !joined}>
                {typeof state === "string" ? (
                  <Icon className="size-4.5" />
                ) : state.needed > mostPips ? (
                  <span className="text-small font-bold">{`${String(state.clean)}/${String(state.needed)}`}</span>
                ) : (
                  <svg viewBox="0 0 44 12" className="h-3 w-11">
                    <Pips x={22} y={6} step={8.4} r={3} {...state} />
                  </svg>
                )}
              </LinkDrawing>
              <div className="min-w-0 wrap-anywhere">
                <h3 className="flex flex-wrap items-baseline gap-x-2">
                  {title}
                  {entry}
                </h3>
                <span className="sr-only">{describe(state)}. </span>
                <div className="text-small">{fact}</div>
                {detail !== undefined && detail !== false && <div className="text-small text-ink-2">{detail}</div>}
              </div>
            </li>
          );
        })}
      </ol>
    </div>
  );
}

export interface Slot {
  ring: "clear" | "todo";
  content: ReactNode;
  children: ReactNode;
}

/** The clean runs that a closure needs, drawn like the chain. */
export function Slots({ slots }: { slots: readonly Slot[] }) {
  return (
    <ol className="slots" style={columns(slots.length)}>
      {slots.map(({ ring, content, children }, i) => {
        const next = slots[i + 1];
        const joined = ring === "clear" && next?.ring === "clear";
        return (
          <li key={i} className="min-w-0 pr-1 text-small">
            <LinkDrawing ring={ring} joined={joined} open={next !== undefined && !joined}>
              {content}
            </LinkDrawing>
            {children}
          </li>
        );
      })}
    </ol>
  );
}
