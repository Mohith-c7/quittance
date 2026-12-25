export type Severity = "critical" | "high" | "medium" | "low" | "info";

export const severities: Record<Severity, { label: string; bars: number }> = {
  critical: { label: "Critical", bars: 4 },
  high: { label: "High", bars: 3 },
  medium: { label: "Medium", bars: 2 },
  low: { label: "Low", bars: 1 },
  info: { label: "Info", bars: 0 },
};

/** Bars and a word. Severity is a claim and not an observation, so it has no hue. */
export function SeverityMark({ severity }: { severity: Severity }) {
  const { label, bars } = severities[severity];
  return (
    <span
      className={`inline-flex items-center gap-1.5 whitespace-nowrap ${severity === "critical" ? "font-bold text-ink" : "text-ink-2"}`}
    >
      <svg viewBox="0 0 14 12" fill="currentColor" aria-hidden="true" className="h-3 w-3.5 shrink-0">
        {[1, 2, 3, 4].map((bar) => (
          <rect
            key={bar}
            x={(bar - 1) * 3.6}
            y={12 - bar * 3}
            width="2.4"
            height={bar * 3}
            // Forced colours have one colour for all bars, so the missing ones are outlines there.
            className={bar > bars ? "opacity-28 forced-colors:fill-none forced-colors:stroke-current" : ""}
          />
        ))}
      </svg>
      {label}
    </span>
  );
}
