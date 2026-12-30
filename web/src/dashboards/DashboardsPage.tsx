import { lazy, Suspense, use, useState } from "react";
import { Link, useSearchParams } from "react-router";

import type { DashboardSummary } from "../api/types";
import { ActiveFilters, PhoneFilters } from "../app/ActiveFilters";
import { useConnections } from "../app/connections";
import { NoAccess } from "../connections/NoAccess";
import { ItemMenu, useItemActions } from "../library/ItemActions";
import { FacetsContext, readFacets, useDashboards, useFolders, useQuestions } from "../app/library";
import { personalFolder } from "../app/folders";
import { LinkButton } from "../app/LinkButton";
import { MoreItems } from "../app/MoreItems";
import { useFiltered } from "../app/pages";
import { readRecent } from "../app/recent";
import { ResourceView } from "../app/ResourceView";
import { PrivateMark, RowName } from "../app/RowName";
import { SearchField } from "../app/SearchField";
import { Tags } from "../app/Tags";
import { TimeAgo } from "../app/TimeAgo";
import { useListSearch } from "../app/useListSearch";
import { hasDrafts } from "../session/drafts";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, type ListColumn, ListTable, LoadingState, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import { DashboardDialog } from "./DashboardDialog";
import { FirstSteps, stepsFor } from "./FirstSteps";
import { noteDismissed, readDismissed, useShowing } from "./showing";

// Few people have some, and it needs all that a dashboard can be.
const UnlistedDashboards = lazy(async () => ({ default: (await import("./UnsavedDashboard")).UnlistedDashboards }));

export function DashboardsPage() {
  usePageTitle("Dashboards");
  const { user } = useSession();
  const { data: connections, error: connectionsFailed } = useConnections();
  const dashboards = useDashboards();
  const questions = useQuestions();
  const [params] = useSearchParams();
  const facets = readFacets(params);
  const { folders } = useFolders();
  const [search, setSearch] = useListSearch();
  const wide = useWide();
  const [creating, setCreating] = useState(false);
  const { act, dialogs } = useItemActions();
  const canEdit = user.role !== "viewer";
  const needsConnection = user.role === "administrator" && connections?.connections.length === 0;

  const [recent] = useState(() => readRecent(user.id));
  const offered = use(FacetsContext);
  const listed = useFiltered("dashboards", facets, folders, search, recent);

  const [dismissed, setDismissed] = useState(() => readDismissed(user.id));
  // Only once all of it is known, so that no step is shown that was done long ago.
  const { showing, isSettled } = useShowing(user, !dismissed);
  const known =
    dismissed ||
    !isSettled ||
    connections === undefined ||
    questions.data === undefined ||
    dashboards.data === undefined
      ? undefined
      : {
          role: user.role,
          connections: connections.connections,
          questions: questions.data.questions,
          dashboards: dashboards.data.dashboards,
        };
  const steps = known === undefined ? [] : stepsFor({ ...known, showing });
  const hasNoConnection = !needsConnection && connections?.connections.length === 0;

  const isFindingSteps =
    !dismissed &&
    (!isSettled ||
      (connections === undefined && connectionsFailed === undefined) ||
      (questions.data === undefined && questions.error === undefined));

  const columns: ListColumn<DashboardSummary>[] = [
    {
      header: "Name",
      cell: (item) => (
        <RowName icon="dashboards" detail={item.description}>
          <Link to={`/dashboards/${item.id}`}>{item.name}</Link>
          <PrivateMark item={item} />
        </RowName>
      ),
    },
    // What is the same for all of them tells nothing.
    ...((offered?.authors.length ?? 0) > 1
      ? [{ header: "Author", cell: ({ created_by }: DashboardSummary) => created_by.name, wideOnly: true }]
      : []),
    ...((offered?.tags.length ?? 0) > 0
      ? [{ header: "Tags", cell: ({ tags }: DashboardSummary) => <Tags tags={tags} />, wideOnly: true }]
      : []),
    { header: "Last change", cell: ({ updated_at }) => <TimeAgo time={updated_at} />, wideOnly: true },
  ];
  columns.push({
    header: "Actions",
    headerHidden: true,
    cell: (item) => <ItemMenu item={item} onAct={act} />,
  });

  const create = (label: string) => (
    <Button
      variant="primary"
      icon="plus"
      onClick={() => {
        setCreating(true);
      }}
    >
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
      {dashboards.data !== undefined && hasDrafts() && (
        <Suspense>
          <UnlistedDashboards />
        </Suspense>
      )}
      {!wide && <PhoneFilters offered={offered} folders={folders} />}
      <ActiveFilters facets={facets} folders={folders} offered={offered} />
      {steps.length > 0 && (
        <FirstSteps
          steps={steps}
          canImport={user.role === "administrator"}
          showing={showing}
          ownPrivate={dashboards.data?.dashboards.find(
            ({ owner, has_questions, folder_id }) =>
              owner.id === user.id && has_questions === true && folder_id === personalFolder,
          )}
          emptyDashboard={dashboards.data?.dashboards.find(({ owner }) => owner.id === user.id)}
          onNewDashboard={() => {
            setCreating(true);
          }}
          onDismiss={() => {
            noteDismissed(user.id);
            setDismissed(true);
          }}
        />
      )}
      <ResourceView resource={dashboards} loading="Loading the dashboards" failed="The dashboards could not be loaded">
        {({ dashboards: items }) => {
          if (items.length === 0) {
            if (steps.length > 0) {
              return undefined;
            }
            return isFindingSteps ? (
              <LoadingState>Loading the dashboards</LoadingState>
            ) : needsConnection ? (
              <EmptyState
                title="Start with a database"
                action={
                  <LinkButton to="/connections/new" variant="primary">
                    Connect a database
                  </LinkButton>
                }
              >
                Connect a PostgreSQL database, ask a question about it, and put the result on a dashboard.
              </EmptyState>
            ) : (
              <EmptyState title="No dashboards yet" action={canEdit && create("Create a dashboard")}>
                {canEdit
                  ? "A dashboard shows the results of several questions together, with current data."
                  : hasNoConnection
                    ? "Nobody has created a dashboard yet."
                    : "Nobody has created a dashboard yet. In the meantime, look at the questions."}
                {hasNoConnection && (
                  <>
                    {" "}
                    <NoAccess />
                  </>
                )}
              </EmptyState>
            );
          }
          const { items: found, groups } = listed;
          return (
            <>
              {found === undefined ? undefined : found.length === 0 ? (
                <EmptyState title="Nothing found">No dashboard fits the search and the filters.</EmptyState>
              ) : (
                <ListTable
                  label="Dashboards"
                  items={found}
                  groups={groups}
                  keyOf={({ id }) => id}
                  columns={columns}
                  edge
                  onEnd={listed.onEnd}
                />
              )}
              <MoreItems list={listed} failed="The dashboards could not be loaded" />
            </>
          );
        }}
      </ResourceView>
      <DashboardDialog
        open={creating}
        onClose={() => {
          setCreating(false);
        }}
      />
      {dialogs}
    </>
  );
}
