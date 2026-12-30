import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import type { ConnectionDetails, ConnectionSummary, RightsCheck } from "../api/types";
import { useResource } from "../api/useResource";
import { ConnectionsContext } from "../app/connections";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { testConnection } from "../test/connection";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { ConnectionPage } from "./ConnectionPage";
import { ConnectionsPage } from "./ConnectionsPage";

afterEach(cleanup);

const administrator = testSession({ user: { id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" } });

function Pages({ router }: { router: ReturnType<typeof createMemoryRouter> }) {
  const connections = useResource<{ connections: readonly ConnectionSummary[] }>("/api/connections");
  return (
    <ConnectionsContext value={connections}>
      <RouterProvider router={router} />
    </ConnectionsContext>
  );
}

/** The server finds `excess` when it looks again. */
function open(path: string, connection: ConnectionDetails | ConnectionSummary, found: RightsCheck["excess"] = []) {
  let current = connection;
  const router = createMemoryRouter(
    [
      { path: "/connections", element: <ConnectionsPage /> },
      { path: "/connections/:id/:section?", element: <ConnectionPage /> },
    ],
    { initialEntries: [path] },
  );
  const server = serve({
    "GET /api/connections": () => Response.json({ connections: [current] }),
    "GET /api/connections/c1": () => Response.json(current),
    "GET /api/connections/c1/schema": () => Response.json({ schemas: [] }),
    "POST /api/connections/c1/rights": () => {
      current = { ...current, rights_check: check(...found) };
      return Response.json({ role: "reader", rights: [], cut: false, refusal: null, warnings: [] });
    },
    "PUT /api/connections/c1/rights/hidden": (body) => {
      const { kinds } = body as { kinds: string[] };
      const { rights_check: before } = current as ConnectionDetails;
      current = {
        ...current,
        rights_check: check(...(before?.excess ?? []).map(({ kind }) => ({ kind, hidden: kinds.includes(kind) }))),
      };
      return new Response(null, { status: 204 });
    },
  });
  render(
    <SessionContext value={administrator}>
      <ToastProvider>
        <Pages router={router} />
      </ToastProvider>
    </SessionContext>,
  );
  return server;
}

const check = (...excess: RightsCheck["excess"]): RightsCheck => ({ checked_at: new Date().toISOString(), excess });
const changesData = { kind: "changes_data", hidden: false } as const;
const createsObjects = { kind: "creates_objects", hidden: false } as const;
const title = "This database user can do more than read";

it("warns with the worst right, and leads to the SQL", async () => {
  open("/connections/c1/access", testConnection({ rights_check: check(changesData, createsObjects) }));
  expect(await screen.findByRole("heading", { name: title })).toBeDefined();
  expect(screen.getByText(/^reader can change data\./)).toBeDefined();
  expect(screen.getByText(/Anyone who can write SQL on this connection could do the same/)).toBeDefined();
  expect(screen.getByRole("link", { name: "Show its rights and the SQL to revoke them" }).getAttribute("href")).toBe(
    "/connections/c1/user",
  );
});

it("says that such a connection is not used, unless somebody allowed it", async () => {
  open("/connections/c1/access", testConnection({ rights_check: check({ kind: "controls_server", hidden: false }) }));
  expect(await screen.findByText(/refuses to use this connection unless you allow that in its settings/)).toBeDefined();
});

it("says nothing about a user that can only read, or that nobody looked at", async () => {
  open("/connections/c1/access", testConnection());
  await screen.findByRole("tab", { name: "Access" });
  expect(screen.queryByText(title)).toBeNull();
  cleanup();
  open("/connections/c1/access", testConnection({ rights_check: { checked_at: null, excess: [] } }));
  await screen.findByRole("tab", { name: "Access" });
  expect(screen.queryByText(title)).toBeNull();
});

it("can be hidden, and comes back when there is more", async () => {
  const { sent } = open("/connections/c1/access", testConnection({ rights_check: check(changesData, createsObjects) }));
  fireEvent.click(await screen.findByRole("button", { name: "Hide warning" }));
  await waitFor(() => {
    expect(screen.queryByText(title)).toBeNull();
  });
  expect(sent("PUT /api/connections/c1/rights/hidden")).toEqual([{ kinds: ["changes_data", "creates_objects"] }]);
  cleanup();
  open(
    "/connections/c1/access",
    testConnection({ rights_check: check({ ...changesData, hidden: true }, createsObjects) }),
  );
  expect(await screen.findByText(/^reader can change data\./)).toBeDefined();
});

it("goes away once the tab has looked again and the rights are gone", async () => {
  const { sent } = open("/connections/c1/access", testConnection({ rights_check: check(changesData) }));
  fireEvent.click(await screen.findByRole("link", { name: /^Show its rights/ }));
  expect(await screen.findByText("Nothing. This user can only read.")).toBeDefined();
  await waitFor(() => {
    expect(screen.queryByRole("button", { name: "Hide warning" })).toBeNull();
  });
  fireEvent.click(screen.getByRole("tab", { name: "Access" }));
  expect(screen.queryByText(title)).toBeNull();
  // Looking makes the page load the connection again, and that must not make it look again.
  expect(sent("POST /api/connections/c1/rights")).toHaveLength(1);
});

it("does not say that a user can only read who can do more like every role", async () => {
  open("/connections/c1/user", testConnection(), [changesData]);
  expect(await screen.findByText(/^Nothing was given to this user itself/)).toBeDefined();
  expect(screen.queryByText("Nothing. This user can only read.")).toBeNull();
});

it("can be shown again on the tab", async () => {
  open("/connections/c1/user", testConnection(), [{ ...changesData, hidden: true }]);
  fireEvent.click(await screen.findByRole("button", { name: "Show warning" }));
  expect(await screen.findByRole("button", { name: "Hide warning" })).toBeDefined();
});

it("marks the connection in the list, only for administrators", async () => {
  open("/connections", testConnection({ rights_check: check(changesData, createsObjects) }));
  expect(within(await screen.findByRole("table", { name: "Connections" })).getByText("Can change data")).toBeDefined();
  cleanup();
  open("/connections", testConnection({ rights_check: check({ ...changesData, hidden: true }) }));
  await screen.findByRole("table", { name: "Connections" });
  expect(screen.queryByText("Can change data")).toBeNull();
  cleanup();
  open("/connections", { id: "c1", name: "Shop", access: "sql" });
  await screen.findByRole("table", { name: "Connections" });
  expect(screen.queryByText(/^Can /)).toBeNull();
});
