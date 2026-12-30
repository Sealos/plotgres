import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AuditEvent, HistoryEntry } from "../api/types";
import { routes } from "../routes";
import { type Handler, serve } from "../test/server";
import { describeChange, describeEvent, startOfDay } from "./audit";

afterEach(() => {
  vi.unstubAllGlobals();
});

const bo = { id: "2", name: "Bo" };
const event = (changes: Partial<AuditEvent> = {}): AuditEvent => ({
  id: "e1",
  occurred_at: "2026-01-31T12:00:00Z",
  action: "signed_in",
  actor: bo,
  target: null,
  connection: null,
  changes: [],
  ip_address: "192.0.2.1",
  ...changes,
});
const entry = (changes: Partial<HistoryEntry> = {}): HistoryEntry => ({
  id: "x1",
  user: bo,
  status: "running",
  sqlstate: null,
  started_at: "2026-01-31T12:00:00Z",
  duration_ms: null,
  row_count: null,
  kind: "sql",
  connection: { id: "c1", name: "Shop" },
  question: null,
  sql: "select 1",
  sql_cut: false,
  ...changes,
});
const executions =
  (entries: readonly HistoryEntry[], next_before: string | null = null) =>
  () =>
    Response.json({ executions: entries, next_before });
const events =
  (found: readonly AuditEvent[], next_before: string | null = null) =>
  () =>
    Response.json({ events: found, next_before });
const refused = (status: number, code: string) => () => Response.json({ error: { code, message: "No." } }, { status });

function openAt(path: string, answers: Record<string, Handler>, role = "administrator") {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/users": () =>
      Response.json({
        users: [
          { ...bo, email: "bo@example.com", role: "editor", active: true, has_password: true, last_sign_in_at: null },
        ],
      }),
    ...answers,
  });
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, router };
}
const choose = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};

describe("the words for events", () => {
  it.each<[Partial<AuditEvent>, string]>([
    [{ action: "signed_in" }, "Signed in"],
    [{ action: "sign_in_failed", actor: null }, "Failed sign-in with an unknown email"],
    [{ action: "sign_in_failed", actor: null, target: { kind: "user", ...bo } }, "Failed sign-in as Bo"],
    [{ action: "sessions_ended" }, "Ended their own sessions"],
    [
      { action: "access_granted", target: { kind: "user", ...bo }, connection: { id: "c1", name: "Shop" } },
      "Set the access of Bo to Shop",
    ],
    [
      { action: "result_exported", target: { kind: "connection", id: "c1", name: "Shop" } },
      "Started an export of a query on Shop",
    ],
    [
      {
        action: "result_exported",
        target: { kind: "question", id: "q1", name: "Orders" },
        connection: { id: "c1", name: "Shop" },
      },
      "Started an export of Orders from Shop",
    ],
    [
      { action: "password_email_requested", target: { kind: "user", ...bo } },
      "Asked for an email with a password link to Bo",
    ],
    [
      { action: "schedule_resumed", target: { kind: "schedule", id: "s1", name: "Orders" } },
      "Started the paused schedule of Orders again",
    ],
    [
      { action: "schedule_reassigned", target: { kind: "schedule", id: "s1", name: "Orders" } },
      "Gave the schedule of Orders to someone else",
    ],
    [{ action: "something_newer" }, "something newer"],
  ])("describe %o", (changes, words) => {
    expect(describeEvent(event(changes))).toBe(words);
  });

  it.each([
    ["role", "viewer", "editor", "Role: from Viewer to Editor"],
    ["active", "true", "false", "Active: from yes to no"],
    ["forbid_value_suggestions", "true", "false", "Not suggesting values of the data: from yes to no"],
    ["access", null, "sql", "Access: SQL"],
    ["access", "view", null, "Access: was View"],
    ["default_access", "none", "future", "Default access: from None to future"],
    ["owner", "Ada", "view", "Owner: from Ada to view"],
    [
      "hidden_rights",
      "",
      "changes_data, something_newer",
      "Hidden warnings about the database user: from none to Can change data, something_newer",
    ],
    ["host", null, null, "Host"],
    ["max_connections", null, null, "Max connections"],
  ])("describe a change of %s", (field, old, current, words) => {
    expect(describeChange({ field, old, new: current })).toBe(words);
  });

  it("take a day where the person is", () => {
    expect(startOfDay("2026-01-31")).toBe(new Date(2026, 0, 31).toISOString());
    expect(startOfDay("2026-01-31", 1)).toBe(new Date(2026, 1, 1).toISOString());
    expect(startOfDay("")).toBeUndefined();
    expect(startOfDay("0026-01-31")).toMatch(/^0026-0[12]-/);
    expect(startOfDay("0000-01-01")).toBe("0001-01-01T00:00:00.000Z");
  });

  it.each(["9999-12-31", "10000-01-01", "275759-12-31"])("keep %s within what the server can read", (day) => {
    // The hour depends on where the test runs.
    expect(startOfDay(day, 1)).toMatch(/^9999-12-31T/);
  });
});

describe("the audit log", () => {
  it("filters by person, kind and time, and keeps the filters in the address", async () => {
    const day = encodeURIComponent(new Date(2026, 0, 31).toISOString());
    const next = encodeURIComponent(new Date(2026, 1, 1).toISOString());
    const { router } = openAt("/activity/audit?kind=user", {
      "GET /api/audit-events?kind=user": events([
        event({ action: "user_changed", changes: [{ field: "role", old: "viewer", new: "editor" }] }),
      ]),
      "GET /api/audit-events?user_id=2&kind=user": events([event({ action: "password_changed" })]),
      [`GET /api/audit-events?user_id=2&kind=user&from=${day}&to=${next}`]: events([]),
    });
    expect(await screen.findByText("Role: from Viewer to Editor")).toBeDefined();
    await screen.findByRole("option", { name: "Bo (bo@example.com)" });
    choose("Person", "2");
    expect(await screen.findByText("Changed their own password")).toBeDefined();
    choose("From", "2026-01-31");
    choose("Until", "2026-01-31");
    expect(await screen.findByText("Nothing found")).toBeDefined();
    expect(router.state.location.search).toBe("?kind=user&person=2&from=2026-01-31&to=2026-01-31");
  });

  it("adds older entries, and never to another list", async () => {
    let release: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    openAt("/activity/audit", {
      "GET /api/audit-events": events([event({ id: "e2" })], "e2"),
      "GET /api/audit-events?before=e2": events([event({ id: "e1", action: "signed_out" })], "e1"),
      "GET /api/audit-events?before=e1": async () => {
        await held;
        return events([event({ id: "e0", action: "setup_completed" })])();
      },
      "GET /api/audit-events?kind=export": events([
        event({ id: "e3", action: "dashboard_deleted", target: { kind: "dashboard", id: "d", name: "Sales" } }),
      ]),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Show older ones" }));
    expect(await screen.findByText("Signed out")).toBeDefined();
    expect(screen.getByText("Signed in")).toBeDefined();
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Show older ones" }).ariaBusy).not.toBe("true");
    });
    fireEvent.click(screen.getByRole("button", { name: "Show older ones" }));
    choose("What", "export");
    expect(await screen.findByText("Deleted the dashboard Sales")).toBeDefined();
    release();
    await held;
    expect(screen.queryByText("Completed the setup")).toBeNull();
    expect(screen.queryByText("Signed out")).toBeNull();
  });

  it("follows a click in the moment in which the button appears", async () => {
    openAt("/activity/audit", {
      "GET /api/audit-events": events([event({ id: "e2" })], "e2"),
      "GET /api/audit-events?before=e2": events([event({ id: "e1", action: "signed_out" })]),
    });
    // Before React runs the effects of what it just showed.
    const observer = new MutationObserver(() => {
      const more = screen.queryByRole("button", { name: "Show older ones" });
      if (more !== null) {
        observer.disconnect();
        more.click();
      }
    });
    observer.observe(document.body, { childList: true, subtree: true });
    expect(await screen.findByText("Signed out", undefined, { timeout: 3000 })).toBeDefined();
  });

  it("starts again when the first page is loaded again, and keeps the focus at the end", async () => {
    const answers = {
      "GET /api/audit-events": events([event({ id: "e2" })], "e2"),
      "GET /api/audit-events?before=e2": events([event({ id: "e1", action: "signed_out" })]),
    };
    openAt("/activity/audit", answers);
    const more = await screen.findByRole("button", { name: "Show older ones" });
    more.focus();
    fireEvent.click(more);
    expect(await screen.findByText("Signed out")).toBeDefined();
    expect(document.activeElement?.textContent).toBe("This is the end of the list.");
  });

  it("shows a filter that it does not know as it is", async () => {
    openAt("/activity/queries?connection=gone", { "GET /api/executions/all?connection_id=gone": executions([]) });
    expect(await screen.findByText("Nothing found")).toBeDefined();
    expect(screen.getByRole<HTMLOptionElement>("option", { name: "Unknown connection" }).selected).toBe(true);
  });

  it("goes away with the role", async () => {
    openAt("/activity/audit", {
      "GET /api/audit-events": events([event()], "e1"),
      "GET /api/audit-events?before=e1": refused(403, "forbidden"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Show older ones" }));
    expect(await screen.findByText("The audit log could not be loaded")).toBeDefined();
    expect(screen.queryByText("Signed in")).toBeNull();
  });
});

describe("the queries of everybody", () => {
  it("shows the slowest first, and says where the SQL is hidden", async () => {
    openAt("/activity/queries", {
      "GET /api/executions/all": executions([
        entry({ status: "failed", sqlstate: "42P01", duration_ms: 20, row_count: 0 }),
      ]),
      "GET /api/executions/all?order=slowest": executions([
        entry({ id: "x2", status: "succeeded", duration_ms: 90_000, sql: null }),
      ]),
    });
    fireEvent.click(await screen.findByRole("button", { name: "select 1" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Query" }));
    expect(dialog.getByText("Failed, SQLSTATE 42P01")).toBeDefined();
    fireEvent.click(dialog.getByRole("button", { name: "Close" }));
    choose("Order", "slowest");
    fireEvent.click(await screen.findByRole("button", { name: "SQL hidden" }));
    expect(screen.getByText(/^The SQL is hidden/)).toBeDefined();
    expect(within(screen.getByRole("table", { name: "Queries" })).getByText("1 min 30 s")).toBeDefined();
  });

  it("tells the queries of lists from those that people ran", async () => {
    openAt("/activity/queries", {
      "GET /api/executions/all": executions([
        entry({ sql: "select 1" }),
        entry({ id: "x2", sql: "select city", for_list: true }),
      ]),
    });
    const table = within(await screen.findByRole("table", { name: "Queries" }));
    expect(table.getAllByText("List of values").map((badge) => badge.closest("tr")?.textContent)).toEqual([
      expect.stringContaining("select city"),
    ]);
    fireEvent.click(table.getByRole("button", { name: "select city" }));
    expect(screen.getByText(/^It read the values of a list from which people choose/)).toBeDefined();
  });

  it("says that a dashboard ran something by itself, and where the SQL is", async () => {
    openAt("/activity/queries", {
      "GET /api/executions/all": executions([
        entry({
          status: "succeeded",
          duration_ms: 20,
          row_count: 1,
          sql: null,
          refreshed: true,
          question: { id: "q1", name: "Orders" },
          question_version: 3,
        }),
      ]),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Refresh of a dashboard" }));
    expect(
      screen.getByText(/^A dashboard ran it because it refreshes by itself.*version 3 of the question/),
    ).toBeDefined();
  });

  it("says where the SQL of a visitor is", async () => {
    openAt("/activity/queries", {
      "GET /api/executions/all": executions([
        entry({
          status: "succeeded",
          duration_ms: 20,
          row_count: 1,
          sql: null,
          public: true,
          question: { id: "q1", name: "Orders" },
          question_version: 3,
        }),
      ]),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Query of a visitor" }));
    expect(screen.getByText(/it is that of version 3 of the question/)).toBeDefined();
  });
});

describe("running queries", () => {
  const list = "GET /api/executions/all?status=running&order=oldest";

  it("cancels one, and leaves no button to do it twice", async () => {
    const { sent, routes: answers } = openAt("/activity", {
      [list]: executions([entry(), entry({ id: "x2", user: { id: "3", name: "Cy" } })]),
      "POST /api/executions/x1/cancel": () => new Response(null, { status: 204 }),
    });
    const button = await screen.findByRole("button", { name: "Cancel the query of Bo" });
    button.focus();
    fireEvent.click(button);
    expect(await screen.findByText("Cancelling")).toBeDefined();
    expect(screen.queryByRole("button", { name: "Cancel the query of Bo" })).toBeNull();
    expect(screen.getByRole("button", { name: "Cancel the query of Cy" })).toBeDefined();
    expect(document.activeElement?.textContent).toContain("Refreshed every");
    expect(sent("POST /api/executions/x1/cancel")).toHaveLength(1);
    await waitFor(() => {
      expect(sent(list).length).toBeGreaterThan(1);
    });

    answers["POST /api/executions/x2/cancel"] = refused(404, "not_found");
    answers[list] = executions([]);
    fireEvent.click(screen.getByRole("button", { name: "Cancel the query of Cy" }));
    expect(await screen.findByText("The query of Cy had already ended.")).toBeDefined();
    expect(await screen.findByText("Nothing is running")).toBeDefined();
  });

  it("keeps the details open when the query ends", async () => {
    const { routes: answers } = openAt("/activity", {
      [list]: executions([entry()]),
      "POST /api/executions/x1/cancel": refused(404, "not_found"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "select 1" }));
    answers[list] = executions([]);
    fireEvent.click(screen.getByRole("button", { name: "Cancel the query of Bo" }));
    expect(await screen.findByText("Nothing is running")).toBeDefined();
    fireEvent.click(within(screen.getByRole("dialog", { name: "Query" })).getByRole("button", { name: "Close" }));
    expect(document.activeElement?.textContent).toContain("Nothing is running");
  });

  it("shows every one, and says when the SQL is only the beginning", async () => {
    const many = Array.from({ length: 120 }, (_, index) =>
      entry({ id: `x${String(index)}`, sql: `select ${String(index)}`, sql_cut: index === 0 }),
    );
    openAt("/activity", { [list]: executions(many) });
    fireEvent.click(await screen.findByRole("button", { name: "select 0" }));
    expect(screen.getByText("This is only the beginning of the SQL.")).toBeDefined();
    fireEvent.click(within(screen.getByRole("dialog", { name: "Query" })).getByRole("button", { name: "Close" }));
    fireEvent.click(screen.getByRole("button", { name: "select 119" }));
    expect(screen.queryByText("This is only the beginning of the SQL.")).toBeNull();
    expect(screen.getAllByRole("button", { name: "Cancel the query of Bo" })).toHaveLength(120);
  });

  it("keeps the button if it did not work", async () => {
    openAt("/activity", { [list]: executions([entry()]), "POST /api/executions/x1/cancel": refused(503, "busy") });
    fireEvent.click(await screen.findByRole("button", { name: "Cancel the query of Bo" }));
    expect(await screen.findByText(/^The query was not cancelled/)).toBeDefined();
    expect(screen.getByRole("button", { name: "Cancel the query of Bo" })).toBeDefined();
  });
});

it("is only for administrators", async () => {
  const { sent } = openAt("/activity", {}, "editor");
  expect(await screen.findByRole("heading", { name: "Page not found" })).toBeDefined();
  expect(sent("GET /api/executions/all?status=running&order=oldest")).toEqual([]);
});
