import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Outlet, ScrollRestoration, useLocation, useMatches, useNavigate, useSearchParams } from "react-router";

import { pageAddress, storageName } from "./address";
import { toApiError } from "./api/failures";
import type { ConnectionSummary, Folder } from "./api/types";
import { type Resource, useResource } from "./api/useResource";
import { canEdit, newQuestionPath } from "./connections/access";
import { DashboardDialog } from "./dashboards/DashboardDialog";
import { keepingTab, tabParameter } from "./dashboards/tabs";
import { type InnerLinks, InnerLinksContext } from "./results/links";
import { inDemo } from "./demo";
import { GivesFilesContext } from "./print/context";
import { hasDrafts } from "./session/drafts";
import { useSession } from "./session/session";
import { hasUnsavedPage } from "./session/unsaved";
import { AppShell, type CreateAction } from "./shell/AppShell";
import { GoTo } from "./shell/GoTo";
import { LookBar } from "./shell/LookBar";
import { navigationFor } from "./shell/navigation";
import { tabOf } from "./shell/openTabs";
import { focusSearch, useHints, useShortcuts } from "./shell/shortcuts";
import { ShortcutsDialog } from "./shell/ShortcutsDialog";
import { LibraryViews, SideFilters, SideList } from "./shell/SideList";
import { Strip } from "./shell/Strip";
import { ConfirmDialog, ErrorBoundary, IconButton, useToast, useVeryWide, useWide } from "./ui";
import { WorkspaceListContext } from "./workspace/listContext";
import { ConnectionsContext } from "./app/connections";
import {
  type DashboardList,
  FacetsContext,
  hasChoice,
  type Library,
  LibraryContext,
  type QuestionList,
  readFacets,
} from "./app/library";
import { useFacets } from "./app/pages";
import { noteRecent } from "./app/recent";

/** What a route can say about itself in `handle`. */
export interface RouteHandle {
  layout: "workspace";
}

const sideKey = storageName("side");
/** What a person chose, or undefined. */
const readSide = () => {
  try {
    const chosen = localStorage.getItem(sideKey);
    return chosen === null ? undefined : chosen !== "hidden";
  } catch {
    return undefined; // Storage is blocked.
  }
};

const noFolders: readonly Folder[] = [];

/** The shell around every screen of a signed-in person, with the lists that all of them share. */
export function SignedInLayout() {
  const { pathname } = useLocation();
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const dashboards = useResource<DashboardList>("/api/dashboards");
  const questions = useResource<QuestionList>("/api/questions");
  const folders = useResource<{ folders: readonly Folder[] }>("/api/folders");
  const [changes, setChanges] = useState(0);

  // The names and what exists can have changed since the last page. The server sends only a list that did.
  const { reload: reloadDashboards } = dashboards;
  const { reload: reloadQuestions } = questions;
  const { reload: reloadFolders } = folders;
  const { reload: reloadConnections } = connections;
  const listed = useRef(pathname);
  useEffect(() => {
    if (listed.current !== pathname) {
      listed.current = pathname;
      reloadDashboards();
      reloadQuestions();
      reloadFolders();
      if (pathname === "/connections") {
        reloadConnections(); // Plotgres checks their database users by itself.
      }
    }
  }, [pathname, reloadDashboards, reloadQuestions, reloadFolders, reloadConnections]);

  // Whoever asks for a list has changed something, which can be on any page of it.
  const note = () => {
    setChanges((count) => count + 1);
  };
  const library: Library = {
    dashboards: {
      ...dashboards,
      reload: () => {
        note();
        reloadDashboards();
      },
    },
    questions: {
      ...questions,
      reload: () => {
        note();
        reloadQuestions();
      },
    },
    folders,
    changes,
  };
  return (
    <ConnectionsContext value={connections}>
      <LibraryContext value={library}>
        <Shell connections={connections} library={library} />
      </LibraryContext>
    </ConnectionsContext>
  );
}

function Shell({
  connections,
  library,
}: {
  connections: Resource<{ connections: readonly ConnectionSummary[] }>;
  library: Library;
}) {
  const { user, signOut, beginLook } = useSession();
  const isLooking = user.look !== undefined;
  const toast = useToast();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const wide = useWide();
  const veryWide = useVeryWide();
  const workspace = useMatches().some(({ handle }) => (handle as RouteHandle | undefined)?.layout === "workspace");
  const isScreen = /^\/dashboards\/[^/]+\/screen$/.test(pathname);
  const tree = library.folders.data?.folders ?? noFolders;
  const [search] = useSearchParams();
  const [sideChosen, setSideChosen] = useState(readSide);
  const open = tabOf(pathname);
  // Beside an open dashboard, a tablet has no room for it unless somebody wants it.
  const sideShown = sideChosen ?? (veryWide || open === undefined);
  const [dialog, setDialog] = useState<"dashboard" | "sign-out" | "go-to" | "shortcuts">();
  const close = () => {
    setDialog(undefined);
  };
  const leave = () => {
    signOut().catch((error: unknown) => {
      toast("error", `You are still signed in. ${toApiError(error).message}`);
    });
  };

  const toggleSide = useCallback(() => {
    const next = !sideShown;
    setSideChosen(next);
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
    for (const [kind, label] of [
      ["builder", "Question"],
      ["sql", "SQL query"],
    ] as const) {
      if (connections.data?.connections.some(({ access }) => canEdit(kind, access)) === true) {
        create.push({
          label,
          onSelect: () => {
            void navigate(newQuestionPath(kind));
          },
        });
      }
    }
    create.push({
      label: "Dashboard",
      onSelect: () => {
        setDialog("dashboard");
      },
    });
    if (user.role === "administrator") {
      create.push({
        label: "Connection",
        onSelect: () => {
          void navigate("/connections/new");
        },
      });
    }
  }

  const openPath = open && `${open.kind}/${open.id}`;
  useEffect(() => {
    const current = tabOf(`/${openPath ?? ""}`);
    if (current !== undefined && !isLooking) {
      // It would be kept for the other person.
      noteRecent(user.id, current.kind, current.id);
    }
  }, [user.id, isLooking, openPath]);
  const canCreate = user.role !== "viewer";
  const isList = pathname === "/dashboards" || pathname === "/questions" || pathname === "/library";
  const newDashboard = canCreate && (
    <IconButton
      icon="plus"
      label="New dashboard"
      onClick={() => {
        setDialog("dashboard");
      }}
    />
  );
  const listKind = !isList
    ? undefined
    : pathname === "/dashboards"
      ? "dashboards"
      : pathname === "/questions"
        ? "questions"
        : "library";
  const offered = useFacets(listKind);
  let side: ReactNode;
  if (listKind !== undefined) {
    const facets = readFacets(search);
    if (offered !== undefined && (listKind === "library" || hasChoice(offered) || Object.keys(facets).length > 0)) {
      side = (
        <SideFilters
          kind={listKind}
          offered={offered}
          folders={tree}
          facets={facets}
          canDrop={canCreate}
          more={listKind === "library" && <LibraryViews role={user.role} current={search.get("view")} />}
        />
      );
    }
  } else if (open?.kind === "dashboards") {
    side = <SideList kind="dashboards" folders={tree} current={open.id} action={newDashboard} />;
  }
  // A question has its own pane, which holds the list too.
  const [listSearch, setListSearch] = useState("");
  const workspaceList = useMemo(
    () => (
      <SideList
        kind="questions"
        heading={false}
        folders={tree}
        current={open?.id}
        search={[listSearch, setListSearch]}
      />
    ),
    [tree, open?.id, listSearch],
  );

  useHints();
  useShortcuts({
    "mod+k": () => {
      setDialog("go-to");
    },
    "/": focusSearch,
    "?": () => {
      setDialog("shortcuts");
    },
    c: () => {
      document.querySelector<HTMLElement>("[data-create]")?.click();
    },
    b: side === undefined ? undefined : toggleSide,
  });

  const tab = search.get(tabParameter);
  const innerLinks = useMemo<InnerLinks>(
    () => ({
      // The demo on the website is not at the root of its address.
      hrefOf: (path) => pageAddress(keepingTab(path, pathname, tab)),
      go: (path) => {
        void navigate(keepingTab(path, pathname, tab));
      },
    }),
    [navigate, pathname, tab],
  );
  return (
    <GivesFilesContext value={!isLooking}>
      <FacetsContext value={offered}>
        <InnerLinksContext value={innerLinks}>
          <WorkspaceListContext value={workspaceList}>
            {user.look !== undefined && <LookBar look={user.look} />}
            <AppShell
              user={user}
              create={create}
              layout={workspace ? "workspace" : isScreen ? "screen" : "page"}
              side={sideShown && !isScreen ? side : undefined}
              strip={({ title, startRef }) => (
                <Strip
                  userId={user.id}
                  title={title}
                  startRef={startRef}
                  start={
                    side !== undefined &&
                    wide && (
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
              onGoTo={() => {
                setDialog("go-to");
              }}
              onShowShortcuts={() => {
                setDialog("shortcuts");
              }}
              onOpenAccount={() => {
                void navigate("/account");
              }}
              onOpenThemes={() => {
                void navigate("/account#appearance");
              }}
              onSeeAs={
                inDemo
                  ? (email) => {
                      beginLook(email).catch((error: unknown) => {
                        toast("error", toApiError(error).message);
                      });
                    }
                  : undefined
              }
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
      </FacetsContext>
      <GoTo
        open={dialog === "go-to"}
        onClose={close}
        userId={user.id}
        create={create}
        pages={navigationFor(user.role, isLooking)}
      />
      <ShortcutsDialog open={dialog === "shortcuts"} onClose={close} />
      <ScrollRestoration storageKey={storageName("scroll")} />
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
        <p>
          Something you wrote or changed in this tab is not saved. Signing out discards it, also in your other tabs.
        </p>
      </ConfirmDialog>
      <DashboardDialog open={dialog === "dashboard"} onClose={close} />
    </GivesFilesContext>
  );
}
