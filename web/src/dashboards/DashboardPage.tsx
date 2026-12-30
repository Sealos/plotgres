import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useLocation, useParams, useSearchParams } from "react-router";

import type { Dashboard } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { ArchiveNote } from "../app/ArchiveNote";
import { DeleteDialog } from "../app/DeleteDialog";
import { Dependents } from "../app/Dependents";
import { useUndoDelete } from "../app/restoring";
import { FilingItems, useItemActions } from "../library/ItemActions";
import { usePageNavigate } from "../app/late";
import { useLibrary } from "../app/library";
import { LinkButton } from "../app/LinkButton";
import { useOpened } from "../app/opening";
import { ResourceView } from "../app/ResourceView";
import { useRetry } from "../app/useRetry";
import { loadAhead } from "../charts/code";
import { EventsContext, missingEvents } from "../charts/events";
import { rememberShown } from "../charts/shown";
import type { FilterChange } from "../deeper/CardClicks";
import { useChartEvents } from "../events/useChartEvents";
import { EventNotes } from "../events/WithEvents";
import { useManagedPlace } from "../files/FromFiles";
import { listsOfDashboard } from "../lists/load";
import { DashboardSheet } from "../print/Sheet";
import { usePrinting } from "../print/usePrinting";
import { NotFoundPage } from "../pages/NotFoundPage";
import { hasNewerDraft, readDraft } from "../session/drafts";
import { describeAge, withinSentence } from "../schedules/words";
import { useSession } from "../session/session";
import { dashboardLinksPath, type DashboardSharing } from "../sharing/types";
import { PageHeader } from "../shell/AppShell";
import { useShortcuts } from "../shell/shortcuts";
import type { ParameterInput } from "../sql/parameters";
import { hintsFor } from "../sql/values";
import { Badge, Button, cx, EmptyState, IconButton, LoadingState, Menu, MenuItem, useVeryWide, useWide } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import type { DashboardEditorProps } from "./DashboardEditor";
import styles from "./DashboardPage.module.css";
import { withAnswer } from "./CardFrame";
import { withClicked } from "./clicks";
import { DashboardTabs } from "./DashboardTabs";
import { DashboardView } from "./DashboardView";
import { dashboardDraftName, parseDashboardDraft } from "./draft";
import { FilterBar } from "./FilterBar";
import { filteredCards, givenTo, periodsOf, toFields, valuesFor, valuesIn, withValuesIn } from "./filters";
import { FullScreen } from "./FullScreen";
import { paperCards } from "./paper";
import { describeUnfiltered, reachOf } from "./reach";
import { cardsOn, tabFor, tabParameter, toEditedTabs, withTab } from "./tabs";
import { UnsavedDashboard } from "./UnsavedDashboard";
import { asFresh, asRepeated, type CardJob, useCardRuns } from "./useCardRuns";
import { useAutoRefresh } from "./useAutoRefresh";
import { useLastGood } from "./useLastGood";
import { enterFullScreen, useFullScreen } from "./useFullScreen";
import { sameValues, summaryOf } from "./values";

const DashboardEditor = lazy(async () => ({ default: (await import("./DashboardEditor")).DashboardEditor }));
// Most people only look at a dashboard, so these come when somebody opens them.
const ReportsDialog = lazy(async () => ({ default: (await import("../reports/ReportsDialog")).ReportsDialog }));
const DashboardVersions = lazy(async () => ({
  default: (await import("../versions/DashboardVersions")).DashboardVersions,
}));
const ShareDialog = lazy(async () => ({ default: (await import("../sharing/ShareDialog")).ShareDialog }));

/** /dashboards/:id, /dashboards/:id/edit and /dashboards/:id/screen, which share the answers they already have. */
export function DashboardPage() {
  const { id = "", mode } = useParams();
  const dashboard = useResource<Dashboard>(`/api/dashboards/${encodeURIComponent(id)}`);
  const isScreen = mode === "screen";
  const navigate = usePageNavigate();
  const { search } = useLocation();
  // Here, so that it also works while the dashboard cannot be shown.
  const leave = () => {
    void navigate(`/dashboards/${id}${search}`, { replace: true });
  };
  useFullScreen(isScreen, leave);
  // Nobody stands beside a computer at the wall that started before the server.
  useRetry(
    isScreen && dashboard.data === undefined && dashboard.error !== undefined && dashboard.error.status !== 404,
    dashboard.reload,
  );
  usePageTitle(dashboard.data?.name ?? "Dashboard");
  if (mode !== undefined && mode !== "edit" && !isScreen) {
    return <NotFoundPage />;
  }
  return (
    <ResourceView
      // The full screen says itself what is wrong, beside the numbers that it still has.
      resource={isScreen && dashboard.data !== undefined ? { ...dashboard, error: undefined } : dashboard}
      loading="Loading the dashboard"
      failed="The dashboard could not be loaded"
      back={{ to: "/dashboards", label: "Go to the dashboards" }}
      missing={<UnsavedDashboard key={id} id={id} />}
    >
      {(data) => (
        <OpenDashboard
          key={data.id}
          dashboard={data}
          resource={dashboard}
          editing={mode === "edit"}
          onLeaveScreen={isScreen ? leave : undefined}
        />
      )}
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
      return [
        {
          key,
          path: `/api/dashboards/${id}/cards/${key}/run`,
          // With another version, the server could use filters or defaults that are not on the screen.
          body: {
            version,
            filters: valuesFor(mappings, values, filters),
            ...(question.scheduled === true && { stored: true }),
          },
          values: givenTo(mappings, values, filters),
          question,
          version,
        },
      ];
    });

/** In milliseconds. A card that takes longer is not started again by each change of a filter. */
const expensiveAfter = 5000;

const clock = new Intl.DateTimeFormat("en", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

function OpenDashboard({
  dashboard,
  resource,
  editing,
  onLeaveScreen,
}: {
  dashboard: Dashboard;
  resource: Resource<Dashboard>;
  editing: boolean;
  /** There while it fills the screen. */
  onLeaveScreen: (() => void) | undefined;
}) {
  const { api, user } = useSession();
  const navigate = usePageNavigate();
  const wide = useWide();
  /** Whether there is room for words on all buttons, and for how old the numbers are. */
  const roomy = useVeryWide();
  const { runs, start, stop, cancel, running, finishedAt } = useCardRuns();
  const [deleting, setDeleting] = useState(false);
  const undo = useUndoDelete();
  const [reporting, setReporting] = useState(false);
  const library = useLibrary();
  const [comparing, setComparing] = useState<boolean>();
  const refresh = useRef<HTMLButtonElement>(null);
  const canEdit = user.role !== "viewer";
  const isLooking = user.look !== undefined;
  const sharing = useResource<DashboardSharing>(canEdit ? dashboardLinksPath(dashboard.id) : undefined);
  const managed = useManagedPlace("dashboard", dashboard.id);
  const { act, dialogs } = useItemActions(() => {
    resource.reload();
    sharing.reload(); // A private dashboard has no public links.
  });
  /** undefined until it is opened for the first time. */
  const [isSharing, setIsSharing] = useState<boolean | undefined>(useOpened("share") || undefined);
  const [shown] = useState(() => rememberShown());
  const path = `/dashboards/${dashboard.id}`;
  const draftName = dashboardDraftName(dashboard.id);
  /** What was unsaved when somebody confirmed the deletion. */
  const deleted = deleting ? readDraft(user.id, draftName) : undefined;

  const { search } = useLocation();
  const [address, setAddress] = useSearchParams();
  const values = useMemo(() => valuesIn(new URLSearchParams(search), dashboard.filters), [search, dashboard]);
  const fields = useMemo(() => toFields(dashboard.filters, dashboard.cards), [dashboard]);

  const loadList = useMemo(() => listsOfDashboard(api, dashboard.id, dashboard.filters), [api, dashboard]);

  const tabs = useMemo(() => toEditedTabs(dashboard.tabs), [dashboard]);
  const tab = tabFor(tabs, address.get(tabParameter))?.key;
  const onTab = useMemo(() => cardsOn(dashboard.cards, tab), [dashboard, tab]);
  /** With the questions of their answers, which can be newer. */
  const filtered = useMemo(
    () =>
      filteredCards(
        dashboard.filters,
        onTab.map((card) => withAnswer(card, runs.get(card.id))),
      ),
    [dashboard, onTab, runs],
  );
  const unfiltered = useMemo(() => describeUnfiltered(fields, values, filtered), [fields, values, filtered]);
  /** The saved cards that the editor shows, whose tab can be another one by now. */
  const [edited, setEdited] = useState<ReadonlySet<string>>();
  if (!editing && edited !== undefined) {
    setEdited(undefined); // The next editor can open with another tab.
  }
  const allJobs = useMemo(() => jobsOf(dashboard, values), [dashboard, values]);
  /** Only what is on the screen asks the database. */
  const jobs = useMemo(() => {
    const shown = (editing ? edited : undefined) ?? new Set(onTab.map(({ id }) => id));
    return allJobs.filter(({ key }) => shown.has(key));
  }, [allJobs, editing, edited, onTab]);
  const runNow = useCallback(
    (key: string) => {
      start(jobs.filter((job) => job.key === key).map(asFresh));
    },
    [jobs, start],
  );
  const latestRuns = useRef(runs);
  useEffect(() => {
    latestRuns.current = runs;
  }, [runs]);
  /** Whether the page loads the dashboard again by itself, and nobody asked for it. */
  const repeats = useRef(false);
  const { context: chartEvents, notes: eventNotes } = useChartEvents(dashboard.folder_id, {
    hidden: dashboard.hide_events === true,
    loaded: dashboard,
    repeats: useCallback(() => repeats.current, []),
  });
  /** What ran last. */
  const started = useRef<{ dashboard: Dashboard; jobs: readonly CardJob[] }>(undefined);
  useEffect(
    () => () => {
      started.current = undefined;
    },
    [],
  );
  useEffect(() => {
    const isNew = started.current?.dashboard !== dashboard;
    const last = started.current === undefined || isNew ? [] : started.current.jobs;
    started.current = { dashboard, jobs: [...last.filter(({ key }) => !jobs.some((job) => job.key === key)), ...jobs] };
    // All of them each time the dashboard arrives, also after a refresh, so that cards that
    // others added or whose questions changed are right. Otherwise those with other values, and those of
    // a tab that was not open since.
    const due = jobs.filter(({ key, values: next }) => {
      const before = last.find((job) => job.key === key);
      return before === undefined || !sameValues(before.values, next);
    });
    const isRepeated = repeats.current && isNew;
    if (due.length > 0) {
      start(isRepeated ? due.map(asRepeated) : due);
    }
  }, [dashboard, jobs, start]);
  // After the cards, because without HTTP/2 a browser sends only six requests at once.
  useEffect(() => {
    loadAhead(jobs.map(({ question }) => question.visualization.type));
  }, [jobs]);
  // Also when it could not be loaded: the next time, somebody can have asked for it.
  useEffect(() => {
    if (!resource.loading) {
      repeats.current = false;
    }
  }, [resource.loading, dashboard]);
  // Such as those that were added and then discarded, or that this person may not see any more. Those on
  // other tabs stop too, unless they have their answer already.
  useEffect(() => {
    if (!editing) {
      const isGone = (key: string) =>
        !allJobs.some((job) => job.key === key) ||
        (latestRuns.current.get(key)?.refreshing === true && !jobs.some((job) => job.key === key));
      stop(isGone);
      if (started.current !== undefined) {
        started.current = { ...started.current, jobs: started.current.jobs.filter(({ key }) => !isGone(key)) };
      }
    }
  }, [allJobs, jobs, editing, stop]);

  // Someone changed the dashboard since this page loaded it. Loading it again helps only once.
  const isOld = [...runs.values()].some(
    ({ execution, refreshing: again, version }) =>
      !again &&
      version === dashboard.version &&
      execution.state === "failed" &&
      execution.error.refusal === "version_conflict",
  );
  const reloaded = useRef<number>(undefined);
  const { reload } = resource;
  useEffect(() => {
    if (isOld && reloaded.current !== dashboard.version) {
      reloaded.current = dashboard.version;
      reload();
    }
  }, [isOld, dashboard.version, reload]);

  // Each tab has numbers of its own age. Those of the others do not run.
  const [finished, setFinished] = useState<{ last?: number; onTabs: ReadonlyMap<string | undefined, number> }>({
    onTabs: new Map(),
  });
  if (finishedAt !== undefined && finished.last !== finishedAt) {
    setFinished({ last: finishedAt, onTabs: new Map(finished.onTabs).set(tab, finishedAt) });
  }
  const updatedAt = finished.onTabs.get(tab);
  const good = useLastGood(runs, finishedAt);

  /** Once a card took long, also when its stored result was made, the button stays. */
  const [isExpensive, setIsExpensive] = useState(false);
  if (
    !isExpensive &&
    [...runs.values()].some(({ execution }) => "duration" in execution && (execution.duration ?? 0) > expensiveAfter)
  ) {
    setIsExpensive(true);
  }

  const refreshing = running || resource.loading;
  /** When the oldest of the stored results on the screen ran. */
  const oldest = onTab
    .flatMap(({ id }) => runs.get(id)?.stored?.at ?? [])
    .sort((a, b) => Date.parse(a) - Date.parse(b))[0];
  useAutoRefresh({
    seconds: editing ? null : dashboard.refresh_seconds,
    busy: refreshing,
    refresh: useCallback(() => {
      repeats.current = true;
      reload();
    }, [reload]),
  });

  /** Not replaced either, so that Back takes a click back. */
  const filterBy = useCallback(
    (clicked: FilterChange) => {
      const { values: next, did } = withClicked(dashboard.filters, values, clicked);
      setAddress(withValuesIn(address, dashboard.filters, next), { preventScrollReset: true });
      return did;
    },
    [dashboard, values, address, setAddress],
  );

  const shownRuns = onLeaveScreen === undefined ? runs : good.runs;
  const printing = usePrinting({
    // Also a card whose run has not begun, and events that the charts wait for.
    pending: () =>
      jobs.filter(({ key }) => runs.get(key)?.refreshing ?? true).length +
      (resource.loading ? 1 : 0) +
      (chartEvents?.loading === true ? 1 : 0),
    // Nothing leaves Plotgres in the name of somebody else, as with exports. The browser prints the page then, with the bar.
    sheet:
      editing || isLooking || dashboard.cards.length === 0
        ? undefined
        : () => (
            <EventsContext value={chartEvents}>
              <DashboardSheet
                title={dashboard.name}
                description={dashboard.description}
                tab={tabs.find(({ key }) => key === tab)?.name}
                filters={summaryOf(fields, values)}
                notes={missingEvents(chartEvents)}
                cards={paperCards(
                  onTab,
                  shownRuns,
                  shown,
                  onLeaveScreen === undefined ? undefined : good.failed,
                  unfiltered,
                )}
              />
            </EventsContext>
          ),
  });

  const cancelAll = () => {
    cancel();
    refresh.current?.focus(); // The button that was pressed goes away.
  };

  const showFullScreen = () => {
    enterFullScreen();
    // Replaced, as when it is left, so that Back leads to what was before the dashboard.
    void navigate(`${path}/screen${search}`, { replace: true });
  };
  useShortcuts({
    f: editing || onLeaveScreen !== undefined || dashboard.cards.length === 0 ? undefined : showFullScreen,
    r: editing || resource.loading ? undefined : resource.reload,
    e:
      editing || onLeaveScreen !== undefined || !canEdit
        ? undefined
        : () => {
            void navigate(`${path}/edit${search}`);
          },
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
        <EventsContext value={chartEvents}>
          <EditingSession
            dashboard={dashboard}
            runs={runs}
            onRun={start}
            onStop={stop}
            onSaved={resource.replace}
            onGone={resource.reload}
            isPublic={sharing.data?.public === true}
            isEmbedded={sharing.data?.embedded === true}
            tab={tab}
            onShow={setEdited}
            onClose={(open) => {
              const next = withTab(address, open).toString();
              return navigate(path + (next === "" ? "" : `?${next}`));
            }}
          />
        </EventsContext>
      </Suspense>
    );
  }

  const view =
    onTab.length === 0 ? (
      <EmptyState title="There is nothing on this tab">
        {canEdit
          ? "Edit the dashboard to add something, or to move cards here."
          : "Nobody has added anything to it yet."}
      </EmptyState>
    ) : (
      <EventsContext value={chartEvents}>
        <DashboardView
          folderId={dashboard.folder_id}
          cards={onTab}
          runs={shownRuns}
          filters={dashboard.filters}
          values={values}
          unfiltered={unfiltered}
          ask={dashboard.ask}
          shown={shown}
          onFilter={onLeaveScreen === undefined ? filterBy : undefined}
          onRunNow={runNow}
        />
      </EventsContext>
    );
  const content =
    tab === undefined ? (
      view
    ) : (
      // Replaced, because the arrow keys open one tab after the other.
      <DashboardTabs
        tabs={tabs}
        selected={tab}
        onSelect={(next) => {
          setAddress(withTab(address, next), { replace: true, preventScrollReset: true });
        }}
      >
        {view}
      </DashboardTabs>
    );
  if (onLeaveScreen !== undefined) {
    return (
      <FullScreen
        name={dashboard.name}
        filters={summaryOf(fields, values)}
        updatedAt={updatedAt}
        failed={onTab.flatMap(({ id }) => good.failed.get(id) ?? [])}
        seconds={dashboard.refresh_seconds}
        error={resource.error}
        reload={resource.reload}
        onLeave={onLeaveScreen}
      >
        {content}
        {printing.element}
      </FullScreen>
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
            {managed !== undefined && (
              <span title={`${managed.path} of ${managed.source}`}>
                <Badge>From files</Badge>{" "}
              </span>
            )}
            {sharing.data?.public === true && (
              <>
                <Badge tone="warning">Public</Badge>{" "}
              </>
            )}
            {sharing.data?.embedded === true && (
              <>
                <Badge tone="warning">In another site</Badge>{" "}
              </>
            )}
            {refreshing ? "Refreshing" : updatedAt !== undefined && `Updated ${clock.format(updatedAt)}`}
            {/* Others have no room for it, and each card says it too. */}
            {roomy && !refreshing && oldest !== undefined && `, oldest result ${withinSentence(describeAge(oldest))}`}
          </span>
        }
        actions={
          <>
            {running &&
              (roomy ? (
                <Button icon="stop" onClick={cancelAll}>
                  Cancel
                </Button>
              ) : (
                <IconButton icon="stop" label="Cancel" onClick={cancelAll} />
              ))}
            {/* Also while cards run or wait: they start again then. */}
            {roomy ? (
              <Button ref={refresh} variant="quiet" keys="R" pending={resource.loading} onClick={resource.reload}>
                Refresh
              </Button>
            ) : (
              <IconButton
                ref={refresh}
                icon="refresh"
                label="Refresh"
                pending={resource.loading}
                onClick={resource.reload}
              />
            )}
            {!isLooking &&
              (roomy ? (
                <Button
                  variant="quiet"
                  onClick={() => {
                    setIsSharing(true);
                  }}
                >
                  Share
                </Button>
              ) : (
                <IconButton
                  icon="link"
                  label="Share"
                  className={cx(styles.spare)}
                  onClick={() => {
                    setIsSharing(true);
                  }}
                />
              ))}
            {roomy && !isLooking && (
              <IconButton
                icon="mail"
                label="Reports"
                onClick={() => {
                  setReporting(true);
                }}
              />
            )}
            {canEdit && wide && (
              <LinkButton to={`${path}/edit${search}`} keys="E">
                Edit
              </LinkButton>
            )}
            <Menu
              label="Dashboard"
              trigger={(props) => <IconButton {...props} icon="more" label="More for this dashboard" />}
            >
              {canEdit && !wide && (
                <MenuItem
                  onSelect={() => {
                    void navigate(`${path}/edit${search}`);
                  }}
                >
                  Edit
                </MenuItem>
              )}
              {!isLooking && (
                <FilingItems
                  item={{
                    kind: "dashboard",
                    id: dashboard.id,
                    name: dashboard.name,
                    owner: dashboard.owner,
                    folder_id: dashboard.folder_id,
                  }}
                  canChange={canEdit}
                  onAct={act}
                />
              )}
              {dashboard.cards.length > 0 && <MenuItem onSelect={showFullScreen}>Full screen</MenuItem>}
              {printing.print !== undefined && <MenuItem onSelect={printing.print}>Print or save as PDF</MenuItem>}
              {/* A phone always has room for its button. */}
              {!isLooking && wide && !roomy && (
                <MenuItem
                  onSelect={() => {
                    setIsSharing(true);
                  }}
                >
                  Share
                </MenuItem>
              )}
              {!isLooking && (
                <MenuItem
                  onSelect={() => {
                    setReporting(true);
                  }}
                >
                  Reports
                </MenuItem>
              )}
              {canEdit && (
                <MenuItem
                  onSelect={() => {
                    setComparing(true);
                  }}
                >
                  Version history
                </MenuItem>
              )}
              {canEdit && (
                <MenuItem
                  danger
                  onSelect={() => {
                    setDeleting(true);
                  }}
                >
                  Delete
                </MenuItem>
              )}
            </Menu>
          </>
        }
      />
      {!canEdit && <UnsavedDashboard key={dashboard.version} id={dashboard.id} />}
      {dashboard.cards.length === 0 ? (
        <EmptyState
          title="This dashboard is empty"
          action={
            canEdit && (
              <LinkButton to={`${path}/edit${search}`} variant="primary">
                Add cards
              </LinkButton>
            )
          }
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
              hints={hintsFor(
                fields,
                values,
                periodsOf(onTab, (index) => {
                  const run = runs.get(onTab[index]?.id ?? "");
                  return run?.outdated === true ? undefined : run?.periods;
                }),
              )}
              reach={reachOf(
                fields.map(({ name }) => name),
                filtered,
              )}
              // Not replaced, so that Back returns to the values before.
              onApply={(next) => {
                setAddress(withValuesIn(address, dashboard.filters, next), { preventScrollReset: true });
              }}
            />
          )}
          <EventNotes notes={eventNotes} />
          {content}
        </div>
      )}
      {dialogs}
      {printing.element}
      <Suspense>
        {reporting && (
          <ReportsDialog
            dashboardId={dashboard.id}
            values={values}
            onClose={() => {
              setReporting(false);
            }}
          />
        )}
        {comparing !== undefined && (
          <DashboardVersions
            open={comparing}
            dashboard={dashboard}
            onClose={() => {
              setComparing(false);
            }}
            onRestored={(restored) => {
              resource.replace(restored);
              sharing.reload(); // Links to a card go with it.
              library?.dashboards.reload(); // Its name is there too.
            }}
          />
        )}
        {isSharing !== undefined && (
          <ShareDialog
            open={isSharing}
            dashboard={dashboard}
            sharing={canEdit ? sharing : undefined}
            onMove={() => {
              setIsSharing(false);
              act("move", [
                {
                  kind: "dashboard",
                  id: dashboard.id,
                  name: dashboard.name,
                  owner: dashboard.owner,
                  folder_id: dashboard.folder_id,
                },
              ]);
            }}
            onClose={() => {
              setIsSharing(false);
            }}
          />
        )}
      </Suspense>
      <DeleteDialog
        kind="dashboard"
        done="is in the archive now."
        item={deleting ? { path: `/api/dashboards/${dashboard.id}`, name: dashboard.name } : undefined}
        onClose={() => {
          setDeleting(false);
        }}
        onDeleted={() => {
          // It is still there if the dashboard comes back from the archive.
          if (!hasNewerDraft(user.id, draftName, deleted)) {
            void navigate("/dashboards", { replace: true });
          } else {
            // The person went on to edit it, which the page then offers as a new one.
            resource.reload();
          }
        }}
        onUndo={() => {
          undo([{ kind: "dashboard", id: dashboard.id, name: dashboard.name }], resource.reload);
        }}
      >
        <ArchiveNote questions={0} dashboards={1} />
        {deleting && <Dependents items={[{ kind: "dashboard", id: dashboard.id, name: dashboard.name }]} />}
      </DeleteDialog>
    </>
  );
}
