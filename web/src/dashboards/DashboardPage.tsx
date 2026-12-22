import { lazy, Suspense, useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router";

import type { Dashboard } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { DeleteDialog } from "../app/DeleteDialog";
import { LinkButton } from "../app/LinkButton";
import { ResourceView } from "../app/ResourceView";
import { NotFoundPage } from "../pages/NotFoundPage";
import { useSession } from "../session/session";
import { PageHeader } from "../shell/AppShell";
import { Button, EmptyState, IconButton, LoadingState, Menu, MenuItem } from "../ui";
import { usePageTitle } from "../ui/usePageTitle";
import type { DashboardEditorProps } from "./DashboardEditor";
import styles from "./DashboardPage.module.css";
import { DashboardView } from "./DashboardView";
import { type CardJob, useCardRuns } from "./useCardRuns";
import { useAutoRefresh } from "./useAutoRefresh";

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
    >
      {(data) => <OpenDashboard key={data.id} dashboard={data} resource={dashboard} editing={mode === "edit"} />}
    </ResourceView>
  );
}

/**
 * Keeps the dashboard as it was when editing began. It can be loaded again meanwhile, for
 * example after signing in again, and a newer version must not replace what is edited:
 * saving then finds the conflict.
 */
function EditingSession({ dashboard, onSaved, ...props }: DashboardEditorProps) {
  const [base, setBase] = useState({ dashboard, round: 0 });
  return (
    <DashboardEditor
      {...props}
      key={base.round}
      dashboard={base.dashboard}
      onSaved={(saved) => {
        setBase(({ round }) => ({ dashboard: saved, round: round + 1 }));
        onSaved(saved);
      }}
    />
  );
}

const jobsOf = ({ id, cards }: Dashboard): CardJob[] =>
  [...cards]
    .sort((a, b) => a.y - b.y || a.x - b.x)
    .filter(({ kind, status }) => kind === "question" && status === "ready")
    .map((card) => ({ key: card.id, path: `/api/dashboards/${id}/cards/${card.id}/run`, body: {} }));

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
  const { user } = useSession();
  const navigate = useNavigate();
  const { runs, start, running, finishedAt } = useCardRuns();
  const [deleting, setDeleting] = useState(false);
  const canEdit = user.role !== "viewer";
  const path = `/dashboards/${dashboard.id}`;

  // Each time the dashboard arrives, also after a refresh, so that cards that others
  // added or whose questions changed are right.
  useEffect(() => { start(jobsOf(dashboard)); }, [dashboard, start]);

  const refreshing = running || resource.loading;
  useAutoRefresh({
    seconds: editing ? null : dashboard.refresh_seconds,
    busy: refreshing,
    refresh: resource.reload,
  });

  if (editing) {
    if (!canEdit) {
      return <NotFoundPage />;
    }
    return (
      <Suspense fallback={<LoadingState>Loading the editor</LoadingState>}>
        <EditingSession dashboard={dashboard} runs={runs} onRun={start} onSaved={resource.replace} onClose={() => navigate(path)} />
      </Suspense>
    );
  }

  return (
    <>
      <PageHeader
        title={dashboard.name}
        {...(dashboard.description === "" ? {} : { description: dashboard.description })}
        actions={
          <>
            <span className={styles.updated}>
              {refreshing ? "Refreshing" : finishedAt !== undefined && `Updated ${clock.format(finishedAt)}`}
            </span>
            <Button icon="refresh" pending={refreshing} onClick={resource.reload}>Refresh</Button>
            {canEdit && (
              <>
                <LinkButton to={`${path}/edit`}>Edit</LinkButton>
                <Menu
                  label="Dashboard"
                  trigger={(props) => <IconButton {...props} icon="more" label="More for this dashboard" />}
                >
                  <MenuItem danger onSelect={() => { setDeleting(true); }}>Delete</MenuItem>
                </Menu>
              </>
            )}
          </>
        }
      />
      {dashboard.cards.length === 0 ? (
        <EmptyState
          title="This dashboard is empty"
          action={canEdit && <LinkButton to={`${path}/edit`} variant="primary">Add cards</LinkButton>}
        >
          {canEdit ? "Add saved questions and texts, and arrange them." : "Nobody has added anything to it yet."}
        </EmptyState>
      ) : (
        <DashboardView cards={dashboard.cards} runs={runs} />
      )}
      <DeleteDialog
        kind="dashboard"
        item={deleting ? { path: `/api/dashboards/${dashboard.id}`, name: dashboard.name } : undefined}
        onClose={() => { setDeleting(false); }}
        onDeleted={() => { void navigate("/dashboards", { replace: true }); }}
      >
        <p>Its questions stay. The arrangement and its texts are lost, which cannot be undone.</p>
      </DeleteDialog>
    </>
  );
}
