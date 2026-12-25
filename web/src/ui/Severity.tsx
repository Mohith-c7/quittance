export type Severity = "critical" | "high" | "medium" | "low" | "info";

export const severities: Record<Severity, { label: string; bars: number }> = {
  critical: { label: "Critical", bars: 4 },
  high: { label: "High", bars: 3 },
  medium: { label: "Medium", bars: 2 },
  low: { label: "Low", bars: 1 },
  info: { label: "Info", bars: 0 },
};

/** Bars and a word. The number of bars says it without the colour. */
export function SeverityMark({ severity }: { severity: Severity }) {
  return <span className={severity === "info" ? "q-sev" : `q-sev q-sev--${severity}`}>{severities[severity].label}</span>;
}
