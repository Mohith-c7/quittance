import type { CreateFindingRequest, NamedMatcher } from "../api/cases";

/** What is written in the form, field by field. The names are those of the members in the API, so its messages find them. */
export interface Draft {
  target: string;
  title: string;
  severity: string;
  kind: string;
  "check.scheme": string;
  "check.port": string;
  "check.path": string;
  "check.matcher": string;
  "check.contains": string;
}

export const emptyDraft: Draft = {
  target: "",
  title: "",
  severity: "",
  kind: "port",
  "check.scheme": "https",
  "check.port": "",
  "check.path": "",
  "check.matcher": "git-config",
  "check.contains": "",
};

/** The matchers of docs/architecture/finding-mapping.md, section 4.3, with the path where each is usually found. */
export const matchers: Record<NamedMatcher, { label: string; path: string }> = {
  "git-config": { label: "Git configuration", path: "/.git/config" },
  dotenv: { label: "Environment file (.env)", path: "/.env" },
  phpinfo: { label: "PHP information page", path: "/phpinfo.php" },
  "apache-server-status": { label: "Apache server status", path: "/server-status" },
  "ds-store": { label: ".DS_Store file", path: "/.DS_Store" },
};

/** What a target says about the check: an address has a scheme and a path, and both can have a port. */
export function fromTarget(target: string): Partial<Draft> {
  const text = target.trim();
  if (/^https?:\/\//i.test(text)) {
    if (!URL.canParse(text)) return {};
    const { protocol, port, pathname } = new URL(text);
    return {
      "check.scheme": protocol.slice(0, -1),
      ...(port !== "" && { "check.port": port }),
      ...(pathname !== "/" && { "check.path": pathname }),
    };
  }
  const port = /^[^/:\s]+:(\d{1,5})$/.exec(text)?.[1];
  return port === undefined ? {} : { "check.port": port };
}

export const isPort = (text: string) => /^\d{1,5}$/.test(text) && Number(text) >= 1 && Number(text) <= 65_535;

/** The fields that belong to a kind of check, besides the target, the title and the severity. */
export const fieldsOf: Readonly<Record<string, readonly (keyof Draft)[]>> = {
  port: ["check.port"],
  path_with_matcher: ["check.matcher", "check.scheme", "check.path", "check.port"],
  path_with_text: ["check.contains", "check.scheme", "check.path", "check.port"],
  alias: [],
  none: [],
};

export function problemsOf(draft: Draft): Partial<Record<keyof Draft, string>> {
  const fields = fieldsOf[draft.kind] ?? [];
  const port = draft["check.port"];
  const path = draft["check.path"];
  return {
    ...(fields.includes("check.port") && port !== "" && !isPort(port) && { "check.port": "Write a number from 1 to 65535." }),
    ...(fields.includes("check.path") &&
      path !== "" &&
      !/^\/[^?#]*$/.test(path) && { "check.path": "Write a path that begins with / and has no ? and no #." }),
  };
}

/**
 * The question for the preview, or undefined while something that it needs is missing. A title and a severity that are not
 * there yet have values that nobody wrote, so this is never what is recorded.
 */
export function requestOf(draft: Draft): CreateFindingRequest | undefined {
  const { target, title, severity, kind } = draft;
  const check = checkOf(draft);
  if (target.trim() === "" || check === undefined || Object.keys(problemsOf(draft)).length > 0) return undefined;
  if (kind === "none" && title.trim() === "") return undefined;
  return {
    target: target.trim(),
    // The preview takes the whole request, and nothing that it says depends on these two while a recipe checks the claim.
    title: title.trim() === "" ? "Not named yet" : title.trim(),
    severity: severity === "" ? "info" : (severity as CreateFindingRequest["severity"]),
    check,
  };
}

/** What is recorded in the name of the person, who has written all of it. */
export function findingOf(draft: Draft): CreateFindingRequest | undefined {
  return draft.title.trim() === "" || draft.severity === "" ? undefined : requestOf(draft);
}

function checkOf(draft: Draft): CreateFindingRequest["check"] | undefined {
  const port = draft["check.port"];
  const path = draft["check.path"];
  const place = {
    scheme: draft["check.scheme"] === "http" ? "http" : "https",
    path,
    ...(isPort(port) && { port: Number(port) }),
  } as const;
  switch (draft.kind) {
    case "port":
      return isPort(port) ? { kind: "port", port: Number(port) } : undefined;
    case "path_with_matcher":
      return path === "" ? undefined : { kind: "path_with_matcher", ...place, matcher: draft["check.matcher"] as NamedMatcher };
    case "path_with_text": {
      const contains = draft["check.contains"];
      return path === "" || contains === "" ? undefined : { kind: "path_with_text", ...place, contains };
    }
    case "alias":
      return { kind: "alias" };
    default:
      return { kind: "none" };
  }
}
