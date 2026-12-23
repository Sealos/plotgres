import { useState } from "react";

import { useResource } from "../api/useResource";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { ReportList } from "./ReportList";
import { ReportsDialog } from "./ReportsDialog";
import type { Report } from "./types";

/** The reports of the person. Administrators see those of everybody. */
export function ReportsPage() {
  usePageTitle("Reports");
  const { user } = useSession();
  const reports = useResource<{ reports: readonly Report[] }>(user.role === "administrator" ? "/api/reports/all" : "/api/reports");
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<Report>();
  return (
    <>
      <PageHeader title="Reports">
        {reports.data !== undefined && reports.data.reports.length > 0 && <SearchField label="Search reports" value={search} onChange={setSearch} />}
      </PageHeader>
      <ResourceView resource={reports} loading="Loading the reports" failed="The reports could not be loaded">
        {({ reports: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState title="No reports yet" action={<LinkButton to="/dashboards">Choose a dashboard</LinkButton>}>
                A report sends a dashboard to people regularly. Open a dashboard and choose Reports in its menu.
              </EmptyState>
            );
          }
          const found = items.filter(({ name, dashboard, owner, destinations }) => matches(search, name, dashboard?.name ?? "", owner.name, ...destinations.map(({ recipient }) => recipient)));
          return found.length === 0
            ? <EmptyState title="Nothing found">No report has these words in its name, its dashboard, its owner or its recipients.</EmptyState>
            : <ReportList isWhole reports={found} onEdit={setEditing} onChanged={reports.reload} />;
        }}
      </ResourceView>
      {editing?.dashboard != null && (
        <ReportsDialog dashboardId={editing.dashboard.id} reportId={editing.id} onClose={() => { setEditing(undefined); }} onSaved={reports.reload} />
      )}
    </>
  );
}
