import { Outlet, useLocation } from "react-router";

import { useSession } from "../session/session";
import { ViewTabs } from "../ui/ViewTabs";
import { evidencePages, permitted } from "./navigation";

/** The pages of the evidence, with a tab for each that the person may open. */
export function EvidenceLayout() {
  const pages = permitted(evidencePages, useSession());
  const { pathname } = useLocation();
  return (
    <>
      {pages.length > 1 && pages.some(({ to }) => to === pathname) && (
        <div className="-ml-2.5 mb-3 max-lg:ml-0 max-lg:flex">
          <ViewTabs label="Evidence" current={pathname} views={pages.map(({ to, label }) => ({ id: to, label, to }))} />
        </div>
      )}
      <Outlet />
    </>
  );
}
