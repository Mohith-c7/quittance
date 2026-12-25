import { Link } from "react-router";

import { usePermission } from "../session/session";
import { isolated } from "../ui/bidi";

/** The name in the address of the vantage point whose panel is open. */
export const vantageParam = "vantage";

/** The name of a vantage point, which leads to it. */
export function VantageLink({ id, name, inSentence = false }: { id: string; name: string; /** Words stand beside it, so its colour alone does not set it apart. */ inSentence?: boolean }) {
  const text = isolated(name);
  if (!usePermission("vantage.read")) return text;
  return (
    <Link to={`/vantage-points?${vantageParam}=${id}`} className={`max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center ${inSentence ? "underline decoration-1 underline-offset-3" : "hover:underline"}`}>
      {text}
    </Link>
  );
}
