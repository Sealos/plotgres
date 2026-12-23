import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { useLocation, useParams, useSearchParams } from "react-router";

import type { Dashboard } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { ArchiveNote } from "../app/ArchiveNote";
import { DeleteDialog } from "../app/DeleteDialog";
import { FilingItems, useItemActions } from "../app/ItemActions";
import { usePageNavigate } from "../app/late";
import { useLibrary } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { listsOfDashboard } from "../lists/load";
import { NotFoundPage } from "../pages/NotFoundPage";
import { ReportsDialog } from "../reports/ReportsDialog";
import { hasNewerDraft, readDraft } from "../session/drafts";
import { describeAge, withinSentence } from "../schedules/words";
import { useSession } from "../session/session";
import { ShareDialog } from "../sharing/ShareDialog";
import { dashboardLinksPath, type DashboardSharing } from "../sharing/types";
import { PageHeader } from "../shell/AppShell";
import { useShortcuts } from "../shell/shortcuts";
import type { ParameterInput } from "../sql/parameters";
import { hintsFor } from "../sql/values";
import { Badge, Button, EmptyState, IconButton, LoadingState, Menu, MenuItem, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import type { DashboardEditorProps } from "./DashboardEditor";
import styles from "./DashboardPage.module.css";
import { DashboardView } from "./DashboardView";
import { dashboardDraftName, parseDashboardDraft } from "./draft";
import { FilterBar } from "./FilterBar";
import { givenTo, periodsOf, toFields, valuesFor, valuesIn, withValuesIn } from "./filters";
import { UnsavedDashboard } from "./UnsavedDashboard";
import { asFresh, type CardJob, useCardRuns } from "./useCardRuns";
import { useAutoRefresh } from "./useAutoRefresh";
import { sameValues } from "./values";
import { dashboardVersions } from "../versions/kinds";
import type { DashboardContent } from "../versions/types";
import { VersionsDialog } from "../versions/VersionsDialog";

const DashboardEditor = lazy(async () => ({ default: (await import("./DashboardEditor")).DashboardEditor }));

/** /dashboards/:id and /dashboards/:id/edit, which share the answers they already have. */
export function DashboardPage() {
  const { id = "", mode } = useParams();
  const dashboard = useResource<Dashboard>(`/api/dashboards/${encodeURIComponent(id)}`);
  usePageTitle(dashboard.data?.name ?? "Dashboard");
  if (mode !== undefined && mode !== "edit") {
    return <NotFoundPage />;
  }
  return (
    <ResourceView
      resource={dashboard}
      loading="Loading the dashboard"
      failed="The dashboard could not be loaded"
      back={{ to: "/dashboards", label: "Go to the dashboards" }}
      missing={<UnsavedDashboard key={id} id={id} />}
    >
      {(data) => <OpenDashboard key={data.id} dashboard={data} resource={dashboard} editing={mode === "edit"} />}
    </ResourceView>
  );
}

/**
 * Keeps the dashboard as it was when editing began. It can be loaded again meanwhile, for
 * example after signing in again, and a newer version must not replace what is edited:
 * saving then finds the conflict. Starts with the unsaved changes if there are some.
 */
function EditingSession({ dashboard, onSaved, ...props }: Omit<DashboardEditorProps, "newest" | "draft">) {
  const { user } = useSession();
  const [base, setBase] = useState(() => ({
    dashboard,
    draft: parseDashboardDraft(readDraft(user.id, dashboardDraftName(dashboard.id))),
    round: 0,
  }));
  return (
    <DashboardEditor
      {...props}
      key={base.round}
      dashboard={base.dashboard}
      newest={dashboard}
      draft={base.draft}
      onSaved={(saved) => {
        setBase(({ round }) => ({ dashboard: saved, draft: undefined, round: round + 1 }));
        onSaved(saved);
      }}
    />
  );
}

const jobsOf = ({ id, version, cards, filters }: Dashboard, values: ParameterInput): CardJob[] =>
  [...cards]
    .sort((a, b) => a.y - b.y || a.x - b.x)
    .flatMap(({ id: key, status, question, mappings }) => {
      if (status !== "ready" || question === undefined) {
        return [];
      }
      return [{
        key,
        path: `/api/dashboards/${id}/cards/${key}/run`,
        // With another version, the server could use filters or defaults that are not on the screen.
        body: { version, filters: valuesFor(mappings, values, filters), ...(question.scheduled === true && { stored: true }) },
        values: givenTo(mappings, values, filters),
        question,
        version,
      }];
    });

/** In milliseconds. A card that takes longer is not started again by each change of a filter. */
const expensiveAfter = 5000;

const clock = new Intl.DateTimeFormat("en", { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });

function OpenDashboard({
  dashboard,
  resource,
  editing,
}: {
  dashboard: Dashboard;
  resource: Resource<Dashboard>;
  editing: boolean;
}) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const wide = useWide();
  const { runs, start, stop, cancel, running, finishedAt } = useCardRuns();
  const [deleting, setDeleting] = useState(false);
  const [reporting, setReporting] = useState(false);
  const library = useLibrary();
  const [comparing, setComparing] = useState(false);
  const refresh = useRef<HTMLButtonElement>(null);
  const canEdit = user.role !== "viewer";
  const sharing = useResource<DashboardSharing>(canEdit ? dashboardLinksPath(dashboard.id) : undefined);
  const { act, dialogs } = useItemActions(() => {
    resource.reload();
    sharing.reload(); // A private dashboard has no public links.
  });
  const [isSharing, setIsSharing] = useState(false);
  const path = `/dashboards/${dashboard.id}`;
  const draftName = dashboardDraftName(dashboard.id);
  /** What was unsaved when somebody confirmed the deletion. */
  const deleted = deleting ? readDraft(user.id, draftName) : undefined;

  const { search } = useLocation();
  const [address, setAddress] = useSearchParams();
  const values = useMemo(() => valuesIn(new URLSearchParams(search), dashboard.filters), [search, dashboard]);
  const fields = useMemo(() => toFields(dashboard.filters, dashboard.cards), [dashboard]);

  const loadList = useMemo(() => listsOfDashboard(api, dashboard.id, dashboard.filters), [api, dashboard]);

  const jobs = useMemo(() => jobsOf(dashboard, values), [dashboard, values]);
  /** What ran last. */
  const started = useRef<{ dashboard: Dashboard; jobs: readonly CardJob[] }>(undefined);
  useEffect(() => () => { started.current = undefined; }, []);
  useEffect(() => {
    const last = started.current;
    started.current = { dashboard, jobs };
    // All of them each time the dashboard arrives, also after a refresh, so that cards that
    // others added or whose questions changed are right. Otherwise those with other values.
    const due = last?.dashboard === dashboard
      ? jobs.filter(({ key, values: next }) => !sameValues(last.jobs.find((job) => job.key === key)?.values, next))
      : jobs;
    if (due.length > 0) {
      start(due);
    }
  }, [dashboard, jobs, start]);
  // Such as those that were added and then discarded, or that this person may not see any more.
  useEffect(() => {
    if (!editing) {
      stop((key) => !jobs.some((job) => job.key === key));
    }
  }, [jobs, editing, stop]);

  // Someone changed the dashboard since this page loaded it. Loading it again helps only once.
  const isOld = [...runs.values()].some(({ execution, refreshing: again, version }) =>
    !again && version === dashboard.version && execution.state === "failed" && execution.error.refusal === "version_conflict");
  const reloaded = useRef<number>(undefined);
  const { reload } = resource;
  useEffect(() => {
    if (isOld && reloaded.current !== dashboard.version) {
      reloaded.current = dashboard.version;
      reload();
    }
  }, [isOld, dashboard.version, reload]);

  /** Once a card took long, also when its stored result was made, the button stays. */
  const [isExpensive, setIsExpensive] = useState(false);
  if (!isExpensive && [...runs.values()].some(({ execution }) => "duration" in execution && (execution.duration ?? 0) > expensiveAfter)) {
    setIsExpensive(true);
  }

  const refreshing = running || resource.loading;
  /** When the oldest of the stored results on the screen ran. */
  const oldest = dashboard.cards.flatMap(({ id }) => runs.get(id)?.stored?.at ?? []).sort((a, b) => Date.parse(a) - Date.parse(b))[0];
  useAutoRefresh({
    seconds: editing ? null : dashboard.refresh_seconds,
    busy: refreshing,
    refresh: resource.reload,
  });

  const cancelAll = () => {
    cancel();
    refresh.current?.focus(); // The button that was pressed goes away.
  };

  useShortcuts({
    r: editing || resource.loading ? undefined : resource.reload,
    e: editing || !canEdit ? undefined : () => { void navigate(`${path}/edit${search}`); },
  });

  if (editing) {
    if (!canEdit) {
      return (
        <>
          <NotFoundPage />
          <UnsavedDashboard key={dashboard.version} id={dashboard.id} />
        </>
      );
    }
    return (
      <Suspense fallback={<LoadingState>Loading the editor</LoadingState>}>
        <EditingSession
          dashboard={dashboard}
          runs={runs}
          onRun={start}
          onStop={stop}
          onSaved={resource.replace}
          onGone={resource.reload}
          isPublic={sharing.data?.public === true}
          onClose={() => navigate(path + search)}
        />
      </Suspense>
    );
  }

  return (
    <>
      <PageHeader
        title={dashboard.name}
        {...(dashboard.description === "" ? {} : { description: dashboard.description })}
        compact
        status={
          <span className={styles.updated}>
            {sharing.data?.public === true && <><Badge tone="warning">Public</Badge> </>}
            {refreshing ? "Refreshing" : finishedAt !== undefined && `Updated ${clock.format(finishedAt)}`}
            {/* A phone has no room for it, and each card says it too. */}
            {wide && !refreshing && oldest !== undefined && `, oldest result ${withinSentence(describeAge(oldest))}`}
          </span>
        }
        actions={
          <>
            {running && (wide ? (
              <Button icon="stop" onClick={cancelAll}>Cancel</Button>
            ) : (
              <IconButton icon="stop" label="Cancel" onClick={cancelAll} />
            ))}
            {/* Also while cards run or wait: they start again then. */}
            {wide ? (
              <Button ref={refresh} variant="quiet" keys="R" pending={resource.loading} onClick={resource.reload}>Refresh</Button>
            ) : (
              <IconButton ref={refresh} icon="refresh" label="Refresh" pending={resource.loading} onClick={resource.reload} />
            )}
            {wide ? (
              <Button variant="quiet" onClick={() => { setIsSharing(true); }}>Share</Button>
            ) : (
              <IconButton icon="link" label="Share" onClick={() => { setIsSharing(true); }} />
            )}
            {canEdit && wide && <LinkButton to={`${path}/edit${search}`} keys="E">Edit</LinkButton>}
            <Menu
              label="Dashboard"
              trigger={(props) => <IconButton {...props} icon="more" label="More for this dashboard" />}
            >
              {canEdit && !wide && <MenuItem onSelect={() => { void navigate(`${path}/edit${search}`); }}>Edit</MenuItem>}
              <FilingItems item={{ kind: "dashboard", id: dashboard.id, name: dashboard.name, owner: dashboard.owner, folder_id: dashboard.folder_id }} canChange={canEdit} onAct={act} />
              <MenuItem onSelect={() => { setReporting(true); }}>Reports</MenuItem>
              {canEdit && <MenuItem onSelect={() => { setComparing(true); }}>Versions</MenuItem>}
              {canEdit && <MenuItem danger onSelect={() => { setDeleting(true); }}>Delete</MenuItem>}
            </Menu>
          </>
        }
      />
      {!canEdit && <UnsavedDashboard key={dashboard.version} id={dashboard.id} />}
      {dashboard.cards.length === 0 ? (
        <EmptyState
          title="This dashboard is empty"
          action={canEdit && <LinkButton to={`${path}/edit${search}`} variant="primary">Add cards</LinkButton>}
        >
          {canEdit ? "Add saved questions and texts, and arrange them." : "Nobody has added anything to it yet."}
        </EmptyState>
      ) : (
        <div data-sheet="quiet" className={styles.sheet}>
          {fields.length > 0 && (
            <FilterBar
              filters={fields}
              values={values}
              expensive={isExpensive}
              loadList={loadList}
              hints={hintsFor(fields, values, periodsOf(dashboard.cards, (index) => {
                const run = runs.get(dashboard.cards[index]?.id ?? "");
                return run?.outdated === true ? undefined : run?.periods;
              }))}
              // Not replaced, so that Back returns to the values before.
              onApply={(next) => { setAddress(withValuesIn(address, dashboard.filters, next), { preventScrollReset: true }); }}
            />
          )}
          <DashboardView cards={dashboard.cards} runs={runs} filters={dashboard.filters} values={values} ask={dashboard.ask} onRunNow={(key) => { start(jobs.filter((job) => job.key === key).map(asFresh)); }} />
        </div>
      )}
      {dialogs}
      {reporting && <ReportsDialog dashboardId={dashboard.id} values={values} onClose={() => { setReporting(false); }} />}
      <VersionsDialog<DashboardContent, Dashboard>
        open={comparing}
        path={`/api/dashboards/${dashboard.id}`}
        name={dashboard.name}
        kind={dashboardVersions}
        warning={sharing.data?.public === true && <p>This dashboard has a public link. Everybody who has it sees the restored version.</p>}
        onClose={() => { setComparing(false); }}
        onRestored={(restored) => {
          resource.replace(restored);
          library?.dashboards.reload(); // Its name is there too.
        }}
      />
      <ShareDialog open={isSharing} dashboard={dashboard} sharing={canEdit ? sharing : undefined} onClose={() => { setIsSharing(false); }} />
      <DeleteDialog
        kind="dashboard"
        done="is in the archive now."
        item={deleting ? { path: `/api/dashboards/${dashboard.id}`, name: dashboard.name } : undefined}
        onClose={() => { setDeleting(false); }}
        onDeleted={() => {
          // It is still there if the dashboard comes back from the archive.
          if (!hasNewerDraft(user.id, draftName, deleted)) {
            void navigate("/dashboards", { replace: true });
          } else {
            // The person went on to edit it, which the page then offers as a new one.
            resource.reload();
          }
        }}
      >
        <ArchiveNote questions={0} dashboards={1} />
      </DeleteDialog>
    </>
  );
}
