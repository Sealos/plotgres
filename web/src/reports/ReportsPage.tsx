import { useState } from "react";

import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { ChooseItem } from "../builder/ChooseItem";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { ReportList } from "./ReportList";
import { ReportsDialog } from "./ReportsDialog";
import type { Report } from "./types";

/** The reports of the person. Administrators see those of everybody. */
export function ReportsPage() {
  usePageTitle("Reports");
  const { user } = useSession();
  const reports = useResource<{ reports: readonly Report[] }>(
    user.role === "administrator" ? "/api/reports/all" : "/api/reports",
  );
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<Report>();
  /** The dashboard that gets a new one. */
  const [chosen, setChosen] = useState<Named>();
  const create = (
    <ChooseItem
      kind="dashboards"
      onChoose={setChosen}
      trigger={(props) => (
        <Button {...props} variant="primary" icon="plus">
          New report
        </Button>
      )}
    />
  );
  return (
    <>
      <PageHeader title="Reports" actions={(reports.data?.reports.length ?? 0) > 0 && create}>
        {reports.data !== undefined && reports.data.reports.length > 0 && (
          <SearchField label="Search reports" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      <ResourceView resource={reports} loading="Loading the reports" failed="The reports could not be loaded">
        {({ reports: items }) => {
          if (items.length === 0) {
            return (
              <EmptyState title="No reports yet" action={create}>
                A report sends a dashboard to people regularly. Choose the dashboard first. The envelope on its page
                does the same.
              </EmptyState>
            );
          }
          const found = items.filter(({ name, dashboard, owner, destinations }) =>
            matches(search, name, dashboard?.name ?? "", owner.name, ...destinations.map(({ recipient }) => recipient)),
          );
          return found.length === 0 ? (
            <EmptyState title="Nothing found">
              No report has these words in its name, its dashboard, its owner or its recipients.
            </EmptyState>
          ) : (
            <ReportList isWhole reports={found} onEdit={setEditing} onChanged={reports.reload} />
          );
        }}
      </ResourceView>
      {chosen !== undefined && (
        <ReportsDialog
          isNew
          dashboardId={chosen.id}
          onClose={() => {
            setChosen(undefined);
          }}
          onSaved={reports.reload}
        />
      )}
      {editing?.dashboard != null && (
        <ReportsDialog
          dashboardId={editing.dashboard.id}
          reportId={editing.id}
          onClose={() => {
            setEditing(undefined);
          }}
          onSaved={reports.reload}
        />
      )}
    </>
  );
}
