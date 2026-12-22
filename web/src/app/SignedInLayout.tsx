import { useEffect, useRef, useState } from "react";
import { Outlet, ScrollRestoration, useLocation, useMatches, useNavigate } from "react-router";

import type { ConnectionSummary } from "../api/types";
import { useResource } from "../api/useResource";
import { DashboardDialog } from "../dashboards/DashboardDialog";
import { ChangePasswordDialog } from "../session/ChangePasswordDialog";
import { useSession } from "../session/session";
import { AppShell, type CreateAction } from "../shell/AppShell";
import { ErrorBoundary } from "../ui";
import { ConnectionsContext } from "./connections";

/** What a route can say about itself in `handle`. */
export interface RouteHandle {
  layout: "workspace";
}

/** The shell around every screen of a signed-in person. */
export function SignedInLayout() {
  const { user, signOut } = useSession();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const workspace = useMatches().some(({ handle }) => (handle as RouteHandle | undefined)?.layout === "workspace");
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  const [dialog, setDialog] = useState<"password" | "dashboard">();
  const close = () => { setDialog(undefined); };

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
    if (connections.data?.connections.some(({ access }) => access === "sql") === true) {
      create.push({ label: "Question", onSelect: () => { void navigate("/questions/new"); } });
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
        onChangePassword={() => { setDialog("password"); }}
        onSignOut={() => { void signOut(); }}
      >
        <ErrorBoundary title="This page cannot be shown" resetKey={pathname}>
          <Outlet />
        </ErrorBoundary>
      </AppShell>
      <ScrollRestoration />
      <ChangePasswordDialog open={dialog === "password"} onClose={close} />
      <DashboardDialog open={dialog === "dashboard"} onClose={close} />
    </ConnectionsContext>
  );
}
