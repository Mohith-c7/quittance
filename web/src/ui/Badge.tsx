import type { ReactNode } from "react";

const tones = {
  neutral: "border-slate-300 bg-slate-100 text-slate-800",
  positive: "border-emerald-300 bg-emerald-50 text-emerald-900",
  negative: "border-red-300 bg-red-50 text-red-900",
};

export function Badge({ tone, children }: { tone: keyof typeof tones; children: ReactNode }) {
  return (
    <span className={`inline-block rounded-sm border px-1.5 text-xs leading-5 font-medium ${tones[tone]}`}>
      {children}
    </span>
  );
}
