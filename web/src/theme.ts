import { preference } from "./preference";

export const themeOptions = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
] as const;

export type Theme = (typeof themeOptions)[number]["value"];

export const themePreference = preference<Theme>(
  "quittance-theme",
  themeOptions.map(({ value }) => value),
  "system",
);

/** Shows every later change of the choice or of the system. public/theme.js has done so for the first paint. */
export function followTheme(): () => void {
  const system = window.matchMedia("(prefers-color-scheme: dark)");
  const apply = () => {
    const choice = themePreference.get();
    document.documentElement.dataset["theme"] = choice === "system" ? (system.matches ? "dark" : "light") : choice;
  };
  apply();
  const unsubscribe = themePreference.subscribe(apply);
  system.addEventListener("change", apply);
  return () => {
    unsubscribe();
    system.removeEventListener("change", apply);
  };
}
