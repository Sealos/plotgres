import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import { routes as pages } from "../routes";
import { clearDrafts } from "../session/drafts";
import { type Handler, serve } from "../test/server";
import type { DashboardReports, ReportOnDashboard, ReportPreview, ReportRun, ReportRunDetails } from "./types";
import { describeRun, describeSize, outcomeOf } from "./words";

const ada = { id: "u1", name: "Ada", active: true };
const lastRun: ReportRun = {
  id: "k1",
  ran_at: "2026-01-26T06:00:00Z",
  problem: null,
  missing: 1,
  missed: false,
  dropped: 0,
};
const report: ReportOnDashboard = {
  id: "r1",
  name: "Weekly sales",
  dashboard: { id: "d1", name: "Sales" },
  owner: ada,
  schedule: { frequency: "weekly", weekdays: [1], time: "07:00", time_zone: "Europe/Rome" },
  filters: { city: "Rome" },
  include_files: true,
  destinations: [
    { channel: "email", recipient: "bo@example.com" },
    { channel: "slack", recipient: "#sales" },
  ],
  paused: null,
  next_run_at: "2026-02-02T06:00:00Z",
  last_run: lastRun,
};
const settings: DashboardReports = { reports: [], refusal: null, channels: ["email"], may_test: true };
const preview: ReportPreview = {
  title: "Weekly sales",
  html: "<p>The email</p>",
  text: "The email",
  files: [{ name: "Orders.csv", bytes: 1_500_000 }],
  omitted: [{ title: "Stock", reason: "The query failed." }],
};
const dashboard = {
  id: "d1",
  name: "Sales",
  description: "",
  refresh_seconds: null,
  version: 1,
  created_by: { id: "u1", name: "Ada" },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  filters: [{ id: "f1", name: "city", label: "City", type: "text", default_value: null, locked: false }],
  cards: [
    {
      id: "c1",
      kind: "question",
      status: "ready",
      title: "",
      x: 0,
      y: 0,
      width: 6,
      height: 4,
      mappings: [{ parameter: "city", filter: "city" }],
      question: {
        id: "q1",
        name: "Orders",
        kind: "sql",
        connection: { id: "s1", name: "Shop" },
        access: "view",
        description: "",
        version: 1,
        scheduled: false,
        parameters: [{ name: "city", label: "", type: "text", default_value: null, required: true }],
        visualization: { type: "table", series: [] },
      },
    },
  ],
};

function open(path: string, routes: Record<string, Handler>, role = "viewer") {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    "GET /api/slack/channels": () => Response.json({ channels: ["#sales"], default: null }),
    ...routes,
  });
  render(<RouterProvider router={createMemoryRouter(pages, { initialEntries: [path] })} />);
  return server;
}
const press = (name: string | RegExp, role = "button") => {
  fireEvent.click(screen.getByRole(role, { name }));
};
const fill = (label: string | RegExp, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};
const row = () => screen.findByRole("row", { name: /Weekly sales/ });

beforeEach(() => {
  clearDrafts();
});

describe("the form of a report", () => {
  it("is open to viewers, begins with the filters on the screen, shows a preview and sends a test", async () => {
    let reports: ReportOnDashboard[] = [];
    const server = open("/dashboards/d1?city=Rome", {
      "GET /api/dashboards/d1/reports": () => Response.json({ ...settings, reports }),
      "POST /api/dashboards/d1/reports/preview": () => Response.json(preview),
      "POST /api/dashboards/d1/reports/test": () => new Response(null, { status: 204 }),
      "POST /api/dashboards/d1/reports": () => {
        reports = [report];
        return Response.json(report, { status: 201 });
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this dashboard" }));
    expect(screen.queryByRole("menuitem", { name: "Delete" })).toBeNull();
    press("Reports", "menuitem");
    fireEvent.click(await screen.findByRole("button", { name: "New report" }));
    expect((await screen.findByLabelText<HTMLInputElement>("Name")).value).toBe("Sales");
    const dialog = within(screen.getByRole("dialog", { name: "Reports" }));
    expect(dialog.getByText("Recipients may have no access to Plotgres")).toBeDefined();
    expect(dialog.queryByRole("option", { name: "Every few minutes" })).toBeNull();
    const city = dialog.getByLabelText<HTMLInputElement>("City");
    expect(city.value).toBe("Rome");

    // Nothing can be tried without what it needs.
    fireEvent.change(city, { target: { value: "" } });
    expect(dialog.getByRole<HTMLButtonElement>("button", { name: "Preview" }).disabled).toBe(true);
    press("Save report");
    expect(city.getAttribute("aria-invalid")).toBe("true");
    fireEvent.change(city, { target: { value: "Bern" } });
    fill("Name", "Weekly sales");
    press("Preview");
    const shown = within(await screen.findByRole("dialog", { name: "Preview" }));
    const page = shown.getByTitle("Email");
    expect([page.getAttribute("srcdoc"), page.getAttribute("sandbox")]).toEqual(["<p>The email</p>", ""]);
    expect(shown.getByText("Stock: The query failed.")).toBeDefined();
    expect(shown.getByText("Files: Orders.csv (1.5 MB)")).toBeDefined();
    fireEvent.click(shown.getByRole("button", { name: "Close" }));
    press("Send a test to me");
    expect(await dialog.findByText("Sent to ada@example.com.")).toBeDefined();

    fill(/^Email addresses/, "bo@example.com");
    fireEvent.click(screen.getByLabelText("#sales"));
    fireEvent.click(screen.getByLabelText("Add a CSV file for each result"));
    press("Save report");
    expect((await row()).textContent).toContain("To bo@example.com, #sales in Slack");
    const [sent] = server.sent("POST /api/dashboards/d1/reports") as [Record<string, unknown>];
    expect(sent).toMatchObject({
      name: "Weekly sales",
      filters: { city: "Bern" },
      include_files: true,
      destinations: report.destinations,
    });
    expect(sent.schedule).toMatchObject({ frequency: "weekly", weekdays: [1, 2, 3, 4, 5], time: "07:00" });
    // What is tried is what is entered, whether it has recipients or not.
    expect(server.sent("POST /api/dashboards/d1/reports/test")).toMatchObject([
      { filters: { city: "Bern" }, destinations: [] },
    ]);
  });

  it("asks once before a click outside gives up what was entered", async () => {
    open("/dashboards/d1", { "GET /api/dashboards/d1/reports": () => Response.json(settings) });
    fireEvent.click(await screen.findByRole("button", { name: "More for this dashboard" }));
    press("Reports", "menuitem");
    fireEvent.click(await screen.findByRole("button", { name: "New report" }));
    // As a browser does: both events come from typing.
    fireEvent.input(await screen.findByLabelText("Name"), { target: { value: "Changed" } });
    const dialog = screen.getByRole("dialog", { name: "Reports" });
    fireEvent.pointerDown(dialog, { clientX: 5, clientY: 5 });
    fireEvent.click(dialog, { clientX: 5, clientY: 5 });
    expect(screen.getAllByRole("alertdialog")).toEqual([
      screen.getByRole("alertdialog", { name: "Leave without saving?" }),
    ]);
    press("Discard changes");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("says why there cannot be one", async () => {
    open("/dashboards/d1", {
      "GET /api/dashboards/d1/reports": () => Response.json({ ...settings, refusal: "The dashboard is empty." }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this dashboard" }));
    press("Reports", "menuitem");
    expect(await screen.findByText("The dashboard is empty.")).toBeDefined();
    expect(screen.queryByRole("button", { name: "New report" })).toBeNull();
  });

  it("shows refusals at their fields, and warns of a filter that is gone", async () => {
    const lost = { ...report, filters: {}, lost_filters: 1 };
    const server = open("/reports", {
      "GET /api/reports": () => Response.json({ reports: [report] }),
      "GET /api/dashboards/d1/reports": () => Response.json({ ...settings, may_test: false, reports: [lost] }),
      "PUT /api/reports/r1": () =>
        Response.json(
          { error: { code: "recipients_required", message: "Enter at least one recipient." } },
          { status: 422 },
        ),
    });
    fireEvent.click(within(await row()).getByRole("button", { name: "Actions for Weekly sales" }));
    press("Edit", "menuitem");
    expect(await screen.findByText("Nothing is sent until you save this report again.")).toBeDefined();
    expect(screen.queryByRole("button", { name: "Send a test to me" })).toBeNull();
    fill("City", "Bern");
    fill(/^Email addresses/, "");
    press("Save report");
    await screen.findByText("Enter at least one recipient.");
    expect(screen.getByLabelText(/^Email addresses/).getAttribute("aria-invalid")).toBe("true");
    server.routes["PUT /api/reports/r1"] = () => Response.json(report);
    press("Save report");
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "Edit report" })).toBeNull();
    });
  });
});

it("offers only the intervals that the server accepts, also for a report that was made through the API", async () => {
  const every = (minutes: number) => ({
    ...report,
    schedule: { frequency: "interval" as const, interval_minutes: minutes },
  });
  let made = every(90);
  const { sent } = open("/reports", {
    "GET /api/reports": () => Response.json({ reports: [made] }),
    "GET /api/dashboards/d1/reports": () => Response.json({ ...settings, reports: [made] }),
    "PUT /api/reports/r1": () => {
      made = every(60);
      return Response.json(made);
    },
  });
  const edit = async () => {
    fireEvent.click(within(await row()).getByRole("button", { name: "Actions for Weekly sales" }));
    press("Edit", "menuitem");
  };
  const optionsOf = (label: string) =>
    within(screen.getByLabelText(label))
      .getAllByRole("option")
      .map(({ textContent }) => textContent);
  await edit();
  await screen.findByLabelText("Send it");
  expect(optionsOf("Minutes between two runs")).toEqual(["90"]);
  // The way back stays open.
  fill("Send it", "daily");
  expect(optionsOf("Send it")).toContain("At another interval");
  fill("Send it", "interval");
  expect(optionsOf("Minutes between two runs")).toEqual(["90"]);
  fill("Send it", "hourly");
  press("Save report");
  await waitFor(() => {
    expect(screen.queryByRole("dialog", { name: "Edit report" })).toBeNull();
  });
  expect(sent("PUT /api/reports/r1")).toMatchObject([{ schedule: { frequency: "interval", interval_minutes: 60 } }]);
  await within(await row()).findByText("Every hour");
  await edit();
  await screen.findByLabelText("Send it");
  expect(optionsOf("Send it")).toEqual(["Every hour", "Every day", "On chosen days", "Every month"]);
});

describe("the list of reports", () => {
  it("starts a new one for a dashboard", async () => {
    open("/reports", {
      "GET /api/reports": () => Response.json({ reports: [] }),
      "GET /api/dashboards": () =>
        Response.json({ dashboards: [{ ...dashboard, owner: dashboard.created_by, folder_id: "f", tags: [] }] }),
      "GET /api/dashboards/d1/reports": () => Response.json(settings),
    });
    fireEvent.click(await screen.findByRole("button", { name: "New report" }));
    fireEvent.click(await screen.findByRole("option", { name: "Sales" }));
    await screen.findByRole("dialog", { name: "New report" });
    expect((await screen.findByLabelText<HTMLInputElement>("Name")).value).toBe("Sales");
    press("Cancel");
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "New report" })).toBeNull();
    });
  });

  it("has the history with what is missing, and what administrators can do", async () => {
    const runs: ReportRunDetails[] = [
      {
        ...lastRun,
        omitted: [{ title: null, reason: "The owner has no access." }],
        messages: [{ channel: "email", recipient: "bo@example.com", status: "sent" }],
      },
      {
        id: "k0",
        ran_at: "2026-01-19T06:00:00Z",
        problem: "The dashboard is empty.",
        missing: 0,
        missed: false,
        dropped: 0,
        omitted: [],
        messages: [],
      },
      {
        id: "k2",
        ran_at: "2026-01-12T06:00:00Z",
        problem: "The next time came before it could start.",
        missing: 0,
        missed: true,
        dropped: 0,
        omitted: [],
        messages: [],
      },
    ];
    const other = {
      ...report,
      owner: { id: "u2", name: "Cy", active: true },
      paused: { at: "2026-01-27T00:00:00Z", by: "owner", reason: "The owner paused it." },
    };
    const server = open(
      "/reports",
      {
        "GET /api/reports/all": () => Response.json({ reports: [other] }),
        "GET /api/reports/r1/runs": () => Response.json({ runs, next_before: null }),
        "POST /api/schedules/r1/resume": () => new Response(null, { status: 204 }),
      },
      "administrator",
    );
    const line = await row();
    expect(line.textContent).toContain("Of Sales");
    expect(line.textContent).toContain("Incomplete1 card is missing");
    fireEvent.click(within(line).getByRole("button", { name: "Actions for Weekly sales" }));
    expect(screen.queryByRole("menuitem", { name: "Edit" })).toBeNull();
    press("History", "menuitem");
    const history = await screen.findByRole("table", { name: "Runs" });
    expect(history.textContent).toContain("A card that you cannot see: The owner has no access.");
    expect(history.textContent).toContain("bo@example.com: sent");
    expect(history.textContent).toContain("Sent to nobody");
    expect(history.textContent).toContain("MissedThe next time came before it could start.");
    press("Close");
    fireEvent.click(within(await row()).getByRole("button", { name: "Actions for Weekly sales" }));
    press("Start again", "menuitem");
    await waitFor(() => {
      expect(server.sent("POST /api/schedules/r1/resume")).toHaveLength(1);
    });
  });
});

it("says what became of a run", () => {
  expect(outcomeOf({ problem: null, missing: 0, missed: false, dropped: 0 }).name).toBe("Complete");
  expect(describeRun({ problem: null, missing: 2, missed: false, dropped: 1 })).toEqual([
    "2 cards are missing",
    "1 message was not sent, because all reports of a person together send at most 200 a day",
  ]);
  expect(describeRun({ problem: "Why.", missing: 0, missed: false, dropped: 3 })).toEqual(["Why."]);
  expect([describeSize(12), describeSize(12_400), describeSize(2_000_000)]).toEqual(["1 KB", "12 KB", "2.0 MB"]);
});

it("says why a report stands still, and does not offer what cannot work", async () => {
  const lost = { ...report, dashboard: null };
  const stopped = {
    ...lost,
    id: "r2",
    name: "Old numbers",
    paused: { at: "2026-01-26T06:00:00Z", by: "archive", reason: "Its dashboard is in the archive." },
  };
  open("/reports", { "GET /api/reports": () => Response.json({ reports: [lost, stopped] }) });
  expect((await row()).textContent).toContain("You have no access to its dashboard any more");
  expect(screen.getByRole("row", { name: /Old numbers/ }).textContent).toContain("Its dashboard is in the archive");
  press("Actions for Old numbers");
  expect(screen.queryByRole("menuitem", { name: "Edit" })).toBeNull();
  expect(screen.queryByRole("menuitem", { name: "Start again" })).toBeNull();
  expect(screen.getByRole("menuitem", { name: "Delete" })).toBeDefined();
});
