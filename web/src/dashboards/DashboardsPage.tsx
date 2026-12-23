import { lazy, Suspense, useState } from "react";
import { Link, useSearchParams } from "react-router";

import type { DashboardSummary } from "../api/types";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { fits, readFacets, useDashboards } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { groupByRecent, readRecent } from "../app/recent";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { TimeAgo } from "../app/TimeAgo";
import { hasDrafts, writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { DashboardDialog } from "./DashboardDialog";
import { dashboardDraftName } from "./draft";
import { LostWithDashboard } from "./LostWithDashboard";

// Few people have some, and it needs all that a dashboard can be.
const UnlistedDashboards = lazy(async () => ({ default: (await import("./UnsavedDashboard")).UnlistedDashboards }));

export function DashboardsPage() {
  usePageTitle("Dashboards");
  const { user } = useSession();
  const { data: connections } = useConnections();
  const dashboards = useDashboards();
  const [params] = useSearchParams();
  const facets = readFacets(params);
  const [search, setSearch] = useState("");
  const wide = useWide();
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<DashboardSummary>();
  const canEdit = user.role !== "viewer";
  const needsConnection = user.role === "administrator" && connections?.connections.length === 0;

  const [recent] = useState(() => readRecent(user.id));
  const hasAuthors = new Set(dashboards.data?.dashboards.map(({ created_by }) => created_by.id)).size > 1;

  const columns: ListColumn<DashboardSummary>[] = [
    {
      header: "Name",
      cell: ({ id, name, description }) => <RowName icon="dashboards" detail={description}><Link to={`/dashboards/${id}`}>{name}</Link></RowName>,
    },
    // What is the same for all of them tells nothing.
    ...(hasAuthors ? [{ header: "Author", cell: ({ created_by }: DashboardSummary) => created_by.name, wideOnly: true }] : []),
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
  ];
  if (canEdit) {
    columns.push({
      header: "Actions",
      headerHidden: true,
      cell: (dashboard) => (
        <Menu
          label={`Actions for ${dashboard.name}`}
          trigger={(props) => <IconButton {...props} icon="more" label={`Actions for ${dashboard.name}`} />}
        >
          <MenuItem danger onSelect={() => { setDeleting(dashboard); }}>Delete</MenuItem>
        </Menu>
      ),
    });
  }

  const create = (label: string) => (
    <Button variant="primary" icon="plus" onClick={() => { setCreating(true); }}>
      {label}
    </Button>
  );

  return (
    <>
      <PageHeader title="Dashboards" actions={wide && canEdit && create("New dashboard")}>
        {dashboards.data !== undefined && dashboards.data.dashboards.length > 0 && (
          <SearchField label="Search dashboards" value={search} onChange={setSearch} />
        )}
      </PageHeader>
      {dashboards.data !== undefined && hasDrafts() && <Suspense><UnlistedDashboards listed={dashboards.data.dashboards} /></Suspense>}
      <ResourceView resource={dashboards} loading="Loading the dashboards" failed="The dashboards could not be loaded">
        {({ dashboards: items }) => {
          if (items.length === 0) {
            return needsConnection ? (
              <EmptyState
                title="Start with a database"
                action={<LinkButton to="/connections/new" variant="primary">Connect a database</LinkButton>}
              >
                Connect a PostgreSQL database, ask a question about it, and put the answer on a dashboard.
              </EmptyState>
            ) : (
              <EmptyState title="No dashboards yet" action={canEdit && create("Create a dashboard")}>
                {canEdit
                  ? "A dashboard shows the answers of several questions together, with the data of this moment."
                  : "Nobody has made a dashboard yet. Until then, look at the questions."}
              </EmptyState>
            );
          }
          const found = items.filter((item) => fits(item, facets) && matches(search, item.name, item.description));
          return (
            <>
              {found.length === 0 ? (
                <EmptyState title="Nothing found">No dashboard fits the search and the filters.</EmptyState>
              ) : (
                <ListTable label="Dashboards" items={found} groups={groupByRecent(found, "dashboards", recent)} keyOf={({ id }) => id} columns={columns} edge />
              )}
            </>
          );
        }}
      </ResourceView>
      <DashboardDialog open={creating} onClose={() => { setCreating(false); }} />
      <DeleteDialog
        kind="dashboard"
        item={deleting && { path: `/api/dashboards/${deleting.id}`, name: deleting.name }}
        onClose={() => { setDeleting(undefined); }}
        onDeleted={() => {
          if (deleting !== undefined) {
            writeDraft(user.id, dashboardDraftName(deleting.id), undefined);
          }
          dashboards.reload();
        }}
      >
        {deleting !== undefined && <LostWithDashboard id={deleting.id} />}
      </DeleteDialog>
    </>
  );
}
