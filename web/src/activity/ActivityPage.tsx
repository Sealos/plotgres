import { useNavigate, useParams } from "react-router";

import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Tabs } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { AuditLog } from "./AuditLog";
import { QueryHistory } from "./QueryHistory";
import { RunningQueries } from "./RunningQueries";

const sections = ["running", "queries", "audit"] as const;
type Section = (typeof sections)[number];

/** What everybody does and did, for administrators. */
export function ActivityPage() {
  usePageTitle("Activity");
  const { user } = useSession();
  const { section = "running" } = useParams();
  const navigate = useNavigate();
  if (user.role !== "administrator" || !sections.some((known) => known === section)) {
    return <NotFoundPage />;
  }
  return (
    <>
      <PageHeader title="Activity" />
      <Tabs
        label="Activity"
        selected={section as Section}
        onSelect={(next) => { void navigate(next === "running" ? "/activity" : `/activity/${next}`); }}
        tabs={[
          { id: "running", label: "Running now", content: <RunningQueries /> },
          { id: "queries", label: "Queries", content: <QueryHistory /> },
          { id: "audit", label: "Audit log", content: <AuditLog /> },
        ]}
      />
    </>
  );
}
