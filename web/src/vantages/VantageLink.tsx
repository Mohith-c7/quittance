import { Link } from "react-router";

import { usePermission } from "../session/session";
import { isolated } from "../ui/bidi";

/** The name in the address of the vantage point whose panel is open. */
export const vantageParam = "vantage";

/** The name of a vantage point, which leads to it. */
export function VantageLink({ id, name }: { id: string; name: string }) {
  const text = isolated(name);
  if (!usePermission("vantage.read")) return text;
  return (
    <Link to={`/vantage-points?${vantageParam}=${id}`} className="hover:underline max-md:-my-3 max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center">
      {text}
    </Link>
  );
}
