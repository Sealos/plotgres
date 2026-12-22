import { useState } from "react";
import { Link } from "react-router";

import type { DashboardSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { useConnections } from "../app/connections";
import { DeleteDialog } from "../app/DeleteDialog";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { SearchField } from "../app/SearchField";
import { TimeAgo } from "../app/TimeAgo";
import { writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, IconButton, type ListColumn, ListTable, Menu, MenuItem } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { DashboardDialog } from "./DashboardDialog";
import { dashboardDraftName } from "./draft";
import { UnlistedDashboards } from "./UnsavedDashboard";

export function DashboardsPage() {
  usePageTitle("Dashboards");
  const { user } = useSession();
  const { data: connections } = useConnections();
  const dashboards = useResource<{ dashboards: readonly DashboardSummary[] }>("/api/dashboards");
  const [search, setSearch] = useState("");
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<DashboardSummary>();
  const canEdit = user.role !== "viewer";
  const needsConnection = user.role === "administrator" && connections?.connections.length === 0;

  const columns: ListColumn<DashboardSummary>[] = [
    { header: "Name", cell: ({ id, name }) => <Link to={`/dashboards/${id}`}>{name}</Link> },
    { header: "Description", cell: ({ description }) => description, wideOnly: true },
    { header: "Author", cell: ({ created_by }) => created_by.name, wideOnly: true },
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} /> },
  ];
  if (canEdit) {
    columns.push({
      header: "Actions",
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

  const create = (variant: "primary" | "secondary", label: string) => (
    <Button variant={variant} {...(variant === "secondary" ? { icon: "plus" as const } : {})} onClick={() => { setCreating(true); }}>
      {label}
    </Button>
  );

  return (
    <>
      <PageHeader title="Dashboards" actions={canEdit && create("secondary", "New dashboard")} />
      {dashboards.data !== undefined && <UnlistedDashboards listed={dashboards.data.dashboards} />}
      <ResourceView resource={dashboards} loading="Loading the dashboards" failed="The dashboards could not be loaded">
        {({ dashboards: items }) => {
          if (items.length === 0) {
            return needsConnection ? (
              <EmptyState
                title="Start with a database"
                action={<LinkButton to="/connections/new" variant="primary">Connect a database</LinkButton>}
              >
                Connect a PostgreSQL database, write a question about it, and put the answer on a dashboard.
              </EmptyState>
            ) : (
              <EmptyState title="No dashboards yet" action={canEdit && create("primary", "Create a dashboard")}>
                {canEdit
                  ? "A dashboard shows the answers of several questions together, with the data of this moment."
                  : "Nobody has made a dashboard yet. Until then, look at the questions."}
              </EmptyState>
            );
          }
          const found = items.filter(({ name, description }) => matches(search, name, description));
          return (
            <>
              <SearchField label="Search dashboards" value={search} onChange={setSearch} />
              {found.length === 0 ? (
                <EmptyState title="Nothing found">No dashboard has these words in its name or description.</EmptyState>
              ) : (
                <ListTable label="Dashboards" items={found} keyOf={({ id }) => id} columns={columns} />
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
        <p>Its questions stay. The arrangement and its texts are lost, which cannot be undone.</p>
      </DeleteDialog>
    </>
  );
}
