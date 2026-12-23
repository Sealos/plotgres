import { lazy, Suspense, useState } from "react";
import { Link, useSearchParams } from "react-router";

import type { DashboardSummary } from "../api/types";
import { ActiveFilters, PhoneFilters } from "../app/ActiveFilters";
import { useConnections } from "../app/connections";
import { ItemMenu, useItemActions } from "../app/ItemActions";
import { fits, readFacets, useDashboards, useFolders } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { groupByRecent, readRecent } from "../app/recent";
import { ResourceView } from "../app/ResourceView";
import { matches } from "../app/search";
import { PrivateMark, RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { Tags } from "../app/Tags";
import { TimeAgo } from "../app/TimeAgo";
import { useFound } from "../app/useFound";
import { useListSearch } from "../app/useListSearch";
import { hasDrafts } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, type ListColumn, ListTable, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { DashboardDialog } from "./DashboardDialog";

// Few people have some, and it needs all that a dashboard can be.
const UnlistedDashboards = lazy(async () => ({ default: (await import("./UnsavedDashboard")).UnlistedDashboards }));

export function DashboardsPage() {
  usePageTitle("Dashboards");
  const { user } = useSession();
  const { data: connections } = useConnections();
  const dashboards = useDashboards();
  const [params] = useSearchParams();
  const facets = readFacets(params);
  const { folders } = useFolders();
  const [search, setSearch] = useListSearch();
  const byServer = useFound(search);
  const wide = useWide();
  const [creating, setCreating] = useState(false);
  const { act, dialogs } = useItemActions();
  const canEdit = user.role !== "viewer";
  const needsConnection = user.role === "administrator" && connections?.connections.length === 0;

  const [recent] = useState(() => readRecent(user.id));
  const hasAuthors = new Set(dashboards.data?.dashboards.map(({ created_by }) => created_by.id)).size > 1;

  const hasTags = dashboards.data?.dashboards.some(({ tags }) => tags.length > 0) === true;

  const columns: ListColumn<DashboardSummary>[] = [
    {
      header: "Name",
      cell: (item) => <RowName icon="dashboards" detail={item.description}><Link to={`/dashboards/${item.id}`}>{item.name}</Link><PrivateMark item={item} /></RowName>,
    },
    // What is the same for all of them tells nothing.
    ...(hasAuthors ? [{ header: "Author", cell: ({ created_by }: DashboardSummary) => created_by.name, wideOnly: true }] : []),
    ...(hasTags ? [{ header: "Tags", cell: ({ tags }: DashboardSummary) => <Tags tags={tags} />, wideOnly: true }] : []),
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
  ];
  columns.push({
    header: "Actions",
    headerHidden: true,
    cell: (item) => <ItemMenu item={item} onAct={act} />,
  });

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
      {!wide && <PhoneFilters items={dashboards.data?.dashboards ?? []} folders={folders} address={params} />}
      <ActiveFilters facets={facets} folders={folders} address={params} />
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
          const found = items.filter((item) => fits(item, facets, folders) && (matches(search, item.name, item.description, ...item.tags) || byServer.has(item.id)));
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
      {dialogs}
    </>
  );
}
