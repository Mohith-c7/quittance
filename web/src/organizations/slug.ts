export const slugHint = "Lowercase letters, digits and hyphens. It cannot be changed later.";

/** Suggests a short name for an organisation. The server decides whether it is acceptable. */
export function slugFrom(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+/, "")
    .slice(0, 63)
    .replace(/-+$/, "");
}
