import { useEffect } from "react";
import { useLocation } from "react-router";

import { Card } from "../ui/Card";
import { ledgerLimits } from "./words";

/** The part of the address that leads here. */
const anchor = "limits";

/** What the evidence cannot show. It stands wherever the evidence is explained, and an address can lead to it. */
export function LedgerLimits() {
  const { hash, key } = useLocation();
  useEffect(() => {
    if (hash !== `#${anchor}`) return;
    const target = document.getElementById(anchor);
    target?.scrollIntoView({ block: "start" });
    target?.focus({ preventScroll: true });
    // `key` too: whoever follows the link a second time has scrolled away.
  }, [hash, key]);
  return (
    <Card title="What the ledger cannot show" anchor={anchor} className="scroll-mt-20 outline-none">
      <ul className="q-stack q-subtle gap-3">
        {ledgerLimits.map((limit) => (
          <li key={limit} className="max-w-prose">
            {limit}
          </li>
        ))}
      </ul>
    </Card>
  );
}
