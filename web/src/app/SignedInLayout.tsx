import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Outlet, ScrollRestoration, useLocation, useMatches, useNavigate, useSearchParams } from "react-router";

import { toApiError } from "../api/failures";
import type { ConnectionSummary, DashboardSummary, Folder, QuestionSummary } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { canEdit, newQuestionPath } from "../connections/access";
import { DashboardDialog } from "../dashboards/DashboardDialog";
import { keepingTab, tabParameter } from "../dashboards/tabs";
import { type InnerLinks, InnerLinksContext } from "../results/links";
import { hasDrafts } from "../session/drafts";
import { useSession } from "../session/session";
import { hasUnsavedPage } from "../session/unsaved";
import { AppShell, type CreateAction } from "../shell/AppShell";
import { GoTo } from "../shell/GoTo";
import { navigationFor } from "../shell/navigation";
import { tabOf } from "../shell/openTabs";
import { focusSearch, useHints, useShortcuts } from "../shell/shortcuts";
import { ShortcutsDialog } from "../shell/ShortcutsDialog";
import { LibraryViews, SideFilters, SideList } from "../shell/SideList";
import { Strip } from "../shell/Strip";
import { ConfirmDialog, ErrorBoundary, IconButton, useToast, useWide } from "../ui";
import { WorkspaceListContext } from "../workspace/listContext";
import { ConnectionsContext } from "./connections";
import { hasChoice, type Library, LibraryContext, readFacets } from "./library";
import { noteRecent } from "./recent";

/** What a route can say about itself in `handle`. */
export interface RouteHandle {
  layout: "workspace";
}

const sideKey = "plotgres.side";
const readSide = () => {
  try {
    return localStorage.getItem(sideKey) !== "hidden";
  } catch {
    return true;
  }
};

const failureOf = ({ error, reload }: Pick<Resource<unknown>, "error" | "reload">) => error && { message: error.message, onRetry: reload };

const noFolders: readonly Folder[] = [];

/** The shell around every screen of a signed-in person. */
export function SignedInLayout() {
  const { user, signOut } = useSession();
  const toast = useToast();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const wide = useWide();
  const workspace = useMatches().some(({ handle }) => (handle as RouteHandle | undefined)?.layout === "workspace");
  const isScreen = /^\/dashboards\/[^/]+\/screen$/.test(pathname);
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const dashboards = useResource<{ dashboards: readonly DashboardSummary[] }>("/api/dashboards");
  const questions = useResource<{ questions: readonly QuestionSummary[] }>("/api/questions");
  const folders = useResource<{ folders: readonly Folder[] }>("/api/folders");
  const library = { dashboards, questions, folders } satisfies Library;
  const tree = folders.data?.folders ?? noFolders;
  const [search] = useSearchParams();
  const [sideShown, setSideShown] = useState(readSide);
  const [dialog, setDialog] = useState<"dashboard" | "sign-out" | "go-to" | "shortcuts">();
  const close = () => { setDialog(undefined); };
  const leave = () => {
    signOut().catch((error: unknown) => { toast("error", `You are still signed in. ${toApiError(error).message}`); });
  };

  // The names and what exists can have changed since the last page.
  const { reload: reloadDashboards } = dashboards;
  const { reload: reloadQuestions, error: questionsError } = questions;
  const { reload: reloadFolders } = folders;
  const listed = useRef(pathname);
  useEffect(() => {
    if (listed.current !== pathname) {
      listed.current = pathname;
      reloadDashboards();
      reloadQuestions();
      reloadFolders();
    }
  }, [pathname, reloadDashboards, reloadQuestions, reloadFolders]);

  const toggleSide = useCallback(() => {
    const next = !sideShown;
    setSideShown(next);
    try {
      localStorage.setItem(sideKey, next ? "shown" : "hidden");
    } catch {
      // Storage is blocked: it lasts until the page is closed.
    }
  }, [sideShown]);

  // Screen readers and the keyboard follow to the new page, as if it had loaded.
  const shown = useRef(pathname);
  useEffect(() => {
    if (shown.current !== pathname) {
      shown.current = pathname;
      if (document.activeElement === document.body || document.activeElement?.closest("nav") != null) {
        document.getElementById("content")?.focus({ preventScroll: true });
      }
    }
  }, [pathname]);

  const create: CreateAction[] = [];
  if (user.role !== "viewer") {
    for (const [kind, label] of [["builder", "Question"], ["sql", "Question in SQL"]] as const) {
      if (connections.data?.connections.some(({ access }) => canEdit(kind, access)) === true) {
        create.push({ label, onSelect: () => { void navigate(newQuestionPath(kind)); } });
      }
    }
    create.push({ label: "Dashboard", onSelect: () => { setDialog("dashboard"); } });
    if (user.role === "administrator") {
      create.push({ label: "Connection", onSelect: () => { void navigate("/connections/new"); } });
    }
  }

  const open = tabOf(pathname);
  const openPath = open && `${open.kind}/${open.id}`;
  useEffect(() => {
    const current = tabOf(`/${openPath ?? ""}`);
    if (current !== undefined) {
      noteRecent(user.id, current.kind, current.id);
    }
  }, [user.id, openPath]);
  const canCreate = user.role !== "viewer";
  const isList = pathname === "/dashboards" || pathname === "/questions" || pathname === "/library";
  const newDashboard = canCreate && <IconButton icon="plus" label="New dashboard" onClick={() => { setDialog("dashboard"); }} />;
  let side: ReactNode;
  if (isList) {
    const kind = pathname === "/dashboards" ? "dashboards" : pathname === "/questions" ? "questions" : "library";
    const items = {
      dashboards: dashboards.data?.dashboards,
      questions: questions.data?.questions,
      library: dashboards.data && questions.data && [...dashboards.data.dashboards, ...questions.data.questions],
    }[kind];
    const facets = readFacets(search);
    if (items !== undefined && (kind === "library" || hasChoice(items) || Object.keys(facets).length > 0)) {
      side = <SideFilters kind={kind} items={items} folders={tree} facets={facets} address={search} canDrop={canCreate} more={kind === "library" && <LibraryViews role={user.role} current={search.get("view")} />} />;
    }
  } else if (open?.kind === "dashboards") {
    side = <SideList kind="dashboards" items={dashboards.data?.dashboards} folders={tree} failure={failureOf(dashboards)} current={open.id} action={newDashboard} />;
  }
  // A question has its own pane, which holds the list too.
  const [listSearch, setListSearch] = useState("");
  const workspaceList = useMemo(
    () => <SideList kind="questions" heading={false} items={questions.data?.questions} folders={tree} failure={failureOf({ error: questionsError, reload: reloadQuestions })} current={open?.id} search={[listSearch, setListSearch]} />,
    [questions.data, tree, questionsError, reloadQuestions, open?.id, listSearch],
  );

  useHints();
  useShortcuts({
    "mod+k": () => { setDialog("go-to"); },
    "/": focusSearch,
    "?": () => { setDialog("shortcuts"); },
    c: () => { document.querySelector<HTMLElement>("[data-create]")?.click(); },
    b: side === undefined ? undefined : toggleSide,
  });

  const tab = search.get(tabParameter);
  const innerLinks = useMemo<InnerLinks>(() => ({
    // The demo on the website is not at the root of its address.
    hrefOf: (path) => `${import.meta.env.BASE_URL.replace(/\/$/, "")}${keepingTab(path, pathname, tab)}`,
    go: (path) => { void navigate(keepingTab(path, pathname, tab)); },
  }), [navigate, pathname, tab]);
  return (
    <ConnectionsContext value={connections}>
      <LibraryContext value={library}>
      <InnerLinksContext value={innerLinks}>
      <WorkspaceListContext value={workspaceList}>
      <AppShell
        user={user}
        create={create}
        layout={workspace ? "workspace" : isScreen ? "screen" : "page"}
        side={sideShown && !isScreen ? side : undefined}
        strip={({ title, startRef }) => (
          <Strip
            library={library}
            userId={user.id}
            title={title}
            startRef={startRef}
            start={
              side !== undefined && wide && (
                <IconButton
                  icon="panel"
                  label={sideShown ? "Hide the list" : "Show the list"}
                  keys="B"
                  aria-expanded={sideShown}
                  onClick={toggleSide}
                />
              )
            }
          />
        )}
        onGoTo={() => { setDialog("go-to"); }}
        onShowShortcuts={() => { setDialog("shortcuts"); }}
        onOpenAccount={() => { void navigate("/account"); }}
        onSignOut={() => {
          if (hasUnsavedPage() || hasDrafts()) {
            setDialog("sign-out");
          } else {
            leave();
          }
        }}
      >
        <ErrorBoundary title="This page cannot be shown" resetKey={pathname}>
          <Outlet />
        </ErrorBoundary>
      </AppShell>
      </WorkspaceListContext>
      </InnerLinksContext>
      </LibraryContext>
      <GoTo open={dialog === "go-to"} onClose={close} userId={user.id} library={library} create={create} pages={navigationFor(user.role)} />
      <ShortcutsDialog open={dialog === "shortcuts"} onClose={close} />
      <ScrollRestoration />
      <ConfirmDialog
        open={dialog === "sign-out"}
        danger
        title="Sign out without saving?"
        confirmLabel="Sign out"
        onCancel={close}
        onConfirm={() => {
          close();
          leave();
        }}
      >
        <p>Something you wrote or changed in this tab is not saved. Signing out discards it, also in your other tabs.</p>
      </ConfirmDialog>
      <DashboardDialog open={dialog === "dashboard"} onClose={close} />
    </ConnectionsContext>
  );
}
