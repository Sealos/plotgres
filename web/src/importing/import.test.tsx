import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { expect, it } from "vitest";

import type { ConnectionSummary } from "../api/types";
import type { Resource } from "../api/useResource";
import { ConnectionsContext } from "../app/connections";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { ImportPage } from "./ImportPage";
import {
  describeOverwrite,
  describePlan,
  type ImportedConnection,
  type ImportedItem,
  type ImportReport,
  summarize,
} from "./report";

const item = (id: string, name: string, changes: Partial<ImportedItem> = {}): ImportedItem => ({
  id,
  name,
  folder: ["Sales"],
  result: "converted",
  action: "create",
  private: true,
  moves: false,
  publishes: false,
  ends: [],
  outside: [],
  notes: [],
  ...changes,
});

const shop: ImportedConnection = {
  id: "1",
  name: "Shop there",
  address: "db:5432",
  database: "shop",
  action: "create",
  default_access: "none",
  notes: [{ text: "It has a tunnel.", todo: "Enter a host." }],
};

const report = (changes: Partial<ImportReport> = {}): ImportReport => ({
  plan: "first",
  product: "metabase",
  version: "0.66.3",
  tested: true,
  address: "https://metabase.example.org",
  connections: [shop],
  questions: [
    item("1", "Revenue", { result: "approximated", notes: [{ text: "Its trend line is left out." }] }),
    item("2", "Steps", { result: "skipped", action: "none", notes: [{ text: "Its database is not PostgreSQL." }] }),
    item("3", "Mine now", { action: "changed_here", local_id: "q3" }),
  ],
  dashboards: [item("1", "Today")],
  other: ["2 alerts: make them again."],
  ...changes,
});

function open(sources: object[] = []) {
  const server = serve({
    "GET /api/imports/sources": () => Response.json({ sources }),
    "GET /api/folders": () =>
      Response.json({ folders: [{ id: "00000000-0000-4000-8000-000000000001", name: "Team", parent_id: null }] }),
    "POST /api/imports/preview": () => Response.json(report()),
    "POST /api/imports": () => Response.json(report({ connections: [{ ...shop, connection_id: "c1" }] })),
  });
  const connections = {
    data: { connections: [{ id: "here", name: "Shop here", access: "sql" }] },
  } as unknown as Resource<{ connections: readonly ConnectionSummary[] }>;
  render(
    <MemoryRouter>
      <ToastProvider>
        <SessionContext
          value={testSession({ user: { id: "a", name: "Ada", email: "ada@example.com", role: "administrator" } })}
        >
          <ConnectionsContext value={connections}>
            <ImportPage />
          </ConnectionsContext>
        </SessionContext>
      </ToastProvider>
    </MemoryRouter>,
  );
  return server;
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const type = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};
const preview = "POST /api/imports/preview";

async function look() {
  await screen.findByLabelText("Address");
  type("Address", "https://metabase.example.org");
  type("Key of an administrator", "secret");
  press("Preview import");
  await screen.findByText("What was found");
}

it("asks before anything is sent, and keeps the result private at first", async () => {
  const { sent } = open();
  await screen.findByLabelText("Address");
  press("Preview import");
  expect(await screen.findByText("Enter the key.")).toBeDefined();
  expect(sent(preview)).toEqual([]);
  await look();
  expect(sent(preview)).toEqual([
    {
      product: "metabase",
      address: "https://metabase.example.org",
      key: "secret",
      same_as: "",
      folder_id: "personal",
      connections: [],
      leave_out: [],
      overwrite: [],
      plan: "",
    },
  ]);
  expect(sent("POST /api/imports")).toEqual([]);
});

it("warns when the key goes without TLS", async () => {
  open();
  await screen.findByLabelText("Address");
  type("Address", "http://metabase:3000");
  expect(screen.getByText("Without https://, everyone on the way can read the key.")).toBeDefined();
});

it("shows what fits, what does not and what is never imported", async () => {
  open();
  await look();
  const list = screen.getByRole("list", { name: "Questions and dashboards" });
  expect(within(list).getAllByRole("listitem").length).toBeGreaterThanOrEqual(4);
  expect(screen.getByText("Its trend line is left out.")).toBeDefined();
  expect(screen.getByText("2 alerts: make them again.")).toBeDefined();
  type("Show", "skipped");
  expect(within(list).queryByText("Revenue")).toBeNull();
  expect(within(list).getByText("Its database is not PostgreSQL.")).toBeDefined();
});

it("imports only what was seen, so a change needs another look", async () => {
  const { sent } = open();
  await look();
  type("Shop there", "here");
  fireEvent.click(screen.getByLabelText(/Take it from there.*Mine now/));
  fireEvent.click(screen.getByLabelText("Leave out Today"));
  await screen.findByLabelText("Folder"); // It is there once the folders are loaded.
  type("Folder", "00000000-0000-4000-8000-000000000001");
  expect(screen.getByText(/Everyone with an account sees the names/)).toBeDefined();
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Import" }).disabled).toBe(true);
  press("Look again");
  await waitFor(() => {
    expect(sent(preview)).toHaveLength(2);
  });
  expect(sent(preview)[1]).toMatchObject({
    key: "secret",
    folder_id: "00000000-0000-4000-8000-000000000001",
    connections: [{ id: "1", action: "use", connection_id: "here" }],
    leave_out: [{ kind: "dashboard", id: "1" }],
    overwrite: [{ kind: "question", id: "3" }],
  });
  await waitFor(() => {
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Import" }).disabled).toBe(false);
  });
  press("Import");
  expect(await screen.findByRole("link", { name: "Enter the password of Shop there" })).toBeDefined();
  expect(sent("POST /api/imports")).toEqual([{ ...(sent(preview)[1] as object), plan: "first" }]);
});

it("knows an installation again, also at a new address", async () => {
  const { sent } = open([
    { id: "s1", product: "redash", address: "https://old.example.org", last_imported_at: "2026-12-23T10:00:00Z" },
  ]);
  expect((await screen.findByLabelText<HTMLInputElement>("Address")).value).toBe("https://old.example.org");
  await look();
  expect(sent(preview)[0]).toMatchObject({ product: "redash", same_as: "" });
  press("Use another address or key");
  type("Address", "https://metabase.example.org");
  fireEvent.click(screen.getByLabelText("It is the same installation at a new address"));
  await look();
  expect(sent(preview)[1]).toMatchObject({ product: "redash", same_as: "s1", address: "https://metabase.example.org" });
});

it("says in words what happens", () => {
  expect(describePlan(item("1", "a", { action: "unchanged", moves: true }))).toBe("Moved to a team folder");
  expect(describePlan(item("1", "a", { action: "changed_here" }))).toMatch(/someone changed it here/);
  expect(summarize(report())).toEqual([
    "New: one question and one dashboard",
    "New connections: Shop there",
    "Not changed: one question",
    "Skipped: one question",
  ]);
});

it("says when a choice shows others what is private there", () => {
  const changed = item("1", "a", { action: "changed_here", local_id: "q1" });
  expect(describeOverwrite(changed)).toBe("Take it from there, and lose what was changed here");
  expect(describeOverwrite({ ...changed, publishes: true })).toMatch(
    /lose what was changed here. Others then see what is private there now$/,
  );
});

it("says what an update ends and who sees it, before and afterwards", async () => {
  const today = item("1", "Today", {
    action: "update",
    local_id: "d1",
    ends: ["The filter Nation is removed."],
    outside: ["This dashboard has a public link."],
  });
  const server = open();
  server.routes[preview] = () => Response.json(report({ dashboards: [today] }));
  server.routes["POST /api/imports"] = () => Response.json(report({ dashboards: [today] }));
  await look();
  expect(await screen.findByText("Something goes or stops: one dashboard")).toBeDefined();
  expect(screen.getByText("This dashboard has a public link.")).toBeDefined();
  expect(screen.getByText("This goes or stops:")).toBeDefined();
  type("Show", "effects");
  expect(screen.getAllByRole("listitem").filter(({ textContent }) => textContent.includes("Leave out"))).toHaveLength(
    1,
  );
  press("Import");
  expect(await screen.findByText("This went or stopped with it:")).toBeDefined();
  expect(screen.getByText("The filter Nation is removed.")).toBeDefined();
});

it("does not start an import of which the server knows that it would fail", async () => {
  const server = open();
  server.routes[preview] = () => Response.json(report({ problem: "Nothing was imported, because of Today." }));
  await look();
  expect((await screen.findByText(/This import would fail/)).textContent).toContain("because of Today");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Import" }).disabled).toBe(true);
});
