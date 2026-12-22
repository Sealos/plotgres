import { useEffect, useRef, useState } from "react";
import { Outlet, ScrollRestoration, useLocation, useMatches, useNavigate } from "react-router";

import { toApiError } from "../api/failures";
import type { ConnectionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { canEdit, newQuestionPath } from "../connections/access";
import { DashboardDialog } from "../dashboards/DashboardDialog";
import { hasDrafts } from "../session/drafts";
import { useSession } from "../session/session";
import { hasUnsavedPage } from "../session/unsaved";
import { AppShell, type CreateAction } from "../shell/AppShell";
import { ConfirmDialog, ErrorBoundary, useToast } from "../ui";
import { ConnectionsContext } from "./connections";

/** What a route can say about itself in `handle`. */
export interface RouteHandle {
  layout: "workspace";
}

/** The shell around every screen of a signed-in person. */
export function SignedInLayout() {
  const { user, signOut } = useSession();
  const toast = useToast();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const workspace = useMatches().some(({ handle }) => (handle as RouteHandle | undefined)?.layout === "workspace");
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const [dialog, setDialog] = useState<"dashboard" | "sign-out">();
  const close = () => { setDialog(undefined); };
  const leave = () => {
    signOut().catch((error: unknown) => { toast("error", `You are still signed in. ${toApiError(error).message}`); });
  };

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

  return (
    <ConnectionsContext value={connections}>
      <AppShell
        user={user}
        create={create}
        layout={workspace ? "workspace" : "page"}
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
