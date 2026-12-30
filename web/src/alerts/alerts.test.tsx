import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import { routes as pages } from "../routes";
import { addressesIn } from "../recipients/recipients";
import { clearDrafts, writeDraft } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";
import type { Alert, CheckWithMessages, QuestionAlerts } from "./types";
import { describeFinding, describeMessages, pauseOptions } from "./words";

const ada = { id: "u1", name: "Ada", active: true };
const alert: Alert = {
  id: "a1",
  name: "Stock is low",
  question: { id: "q1", name: "Stock" },
  owner: ada,
  titles: {},
  oldest_by: null,
  condition: { kind: "below", column: "pieces", lower: "20" },
  schedule: { frequency: "interval", interval_minutes: 60 },
  repeat: { kind: "after_pause", pause_minutes: 1440 },
  include: { question: true, condition: false, value: false },
  destinations: [
    { channel: "email", recipient: "bo@example.com" },
    { channel: "slack", recipient: "#gone" },
  ],
  state: "triggered",
  state_since: "2026-01-31T09:00:00Z",
  muted_until: null,
  paused: null,
  next_run_at: "2026-01-31T10:00:00Z",
  last_check: {
    id: "k1",
    checked_at: "2026-01-31T09:00:00Z",
    state: "triggered",
    value: "12",
    problem: null,
    notified: true,
    dropped: 0,
  },
};
const settings: QuestionAlerts = { alerts: [], refusal: null, channels: ["email"], may_include_value: true };

function open(path: string, routes: Record<string, Handler>, role = "editor", id = "u1") {
  const server = serve({
    "GET /api/account": () => Response.json({ id, name: "Ada", email: "ada@example.com", role }),
    "GET /api/connections": () =>
      Response.json({ connections: [{ id: "c1", name: "Shop", access: role === "viewer" ? "view" : "sql" }] }),
    "GET /api/questions/q1": () => {
      const question = testQuestion(role === "viewer" ? { access: "view" } : {});
      return Response.json(role === "viewer" ? { ...question, sql: undefined } : question);
    },
    "GET /api/slack/channels": () => Response.json({ channels: ["#alerts", "#sales"], default: "#alerts" }),
    "POST /api/questions/q1/run": () => ndjson([sourceLine(3), columnsLine(["pieces", "integer"]), ["12"], lastLine]),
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
const row = () => screen.findByRole("row", { name: /Stock is low/ });

beforeEach(() => {
  clearDrafts();
});

describe("the form of an alert", () => {
  it("is open to viewers, tries the condition and sends what was chosen", async () => {
    let alerts: Alert[] = [];
    const server = open(
      "/questions/q1",
      {
        "GET /api/questions/q1/alerts": () => Response.json({ ...settings, alerts }),
        "POST /api/questions/q1/alerts/test": () =>
          Response.json({
            state: "triggered",
            value: "12",
            problem: null,
            fields: [
              { name: "pieces", type: "integer" },
              { name: "shelf", type: "bigint" },
              { name: "note", type: "text" },
            ],
            oldest_by: null,
          }),
        "POST /api/questions/q1/alerts": () => {
          alerts = [alert];
          return Response.json(alert, { status: 201 });
        },
      },
      "viewer",
    );
    fireEvent.click(await screen.findByRole("button", { name: "Alerts" }));
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    await screen.findByLabelText("Name");
    const dialog = within(screen.getByRole("dialog", { name: "Alerts" }));
    expect(dialog.getByText(/Recipients may have no access to Plotgres/)).toBeDefined();
    expect(dialog.getByRole<HTMLButtonElement>("button", { name: "Try it" }).disabled).toBe(true);

    // The columns of the answer are offered. The only one with numbers is chosen.
    const offered = () => [...screen.getByLabelText<HTMLSelectElement>("Column").options].map(({ value }) => value);
    expect(offered()).toEqual(["pieces"]);
    expect(screen.getByLabelText<HTMLSelectElement>("Column").value).toBe("pieces");
    expect(screen.getByLabelText<HTMLSelectElement>("Row").value).toBe("");
    fill("Name", "Stock is low");
    fill("Alert when", "below");
    fill("Lower limit", "1,5");
    press("Save alert");
    expect(await dialog.findByText("Enter a number, for example 1000 or 0.5.")).toBeDefined();
    fill("Lower limit", "20");
    press("Try it");
    expect(await dialog.findByText("The condition is met now. pieces: 12 in the first row.")).toBeDefined();
    expect(offered()).toEqual(["pieces", "shelf"]);
    fill("Lower limit", "20.5"); // The answer was about another one.
    expect(dialog.queryByText(/The condition is met now/)).toBeNull();
    fill(/^Email addresses/, "bo@example.com, cy@example.com\nbo@example.com");
    fireEvent.click(screen.getByLabelText("#alerts")); // It is suggested.
    fireEvent.click(screen.getByLabelText("#sales"));
    fireEvent.click(screen.getByLabelText("The condition, with its column and limits"));
    press("Save alert");
    expect((await row()).textContent).toContain("pieces is below 20");
    expect(server.sent("POST /api/questions/q1/alerts")).toEqual([
      {
        name: "Stock is low",
        condition: { kind: "below", column: "pieces", lower: "20.5" },
        schedule: { frequency: "interval", interval_minutes: 60 },
        repeat: { kind: "once" },
        include: { question: false, condition: true, value: false },
        destinations: [
          { channel: "email", recipient: "bo@example.com" },
          { channel: "email", recipient: "cy@example.com" },
          { channel: "slack", recipient: "#sales" },
        ],
      },
    ]);
  });

  it("offers the goals of the chart as limits", async () => {
    const question = testQuestion({});
    const goal = (label: string, value: number) => ({ label, value, column: null, right_axis: false });
    open(
      "/questions/q1",
      {
        "GET /api/questions/q1": () =>
          Response.json({
            ...question,
            access: "view",
            sql: undefined,
            visualization: { ...question.visualization, goals: [goal("Target", 50_000), goal("Tiny", 1e-9)] },
          }),
        "GET /api/questions/q1/alerts": () => Response.json(settings),
      },
      "viewer",
    );
    fireEvent.click(await screen.findByRole("button", { name: "Alerts" }));
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    await screen.findByLabelText("Name");
    expect(screen.queryByRole("button", { name: /Tiny/ })).toBeNull(); // An alert takes no such number.
    press("Use Target of the chart: 50000");
    expect(screen.getByLabelText<HTMLInputElement>("Upper limit").value).toBe("50000");
    expect(screen.queryByRole("button", { name: /Target/ })).toBeNull();
  });

  const monthly = [
    { name: "ordered_at_month", type: "timestamp with time zone", title: "Month of ordered at", period: "month" },
    { name: "count", type: "bigint", title: "Number of rows" },
  ];
  const months = () =>
    ndjson([
      sourceLine(3),
      { columns: monthly },
      ["2025-01-01 00:00:00+00", "851"],
      ["2026-12-01 00:00:00+00", "593"],
      lastLine,
    ]);

  it("reads the latest row of a time series, unless somebody chooses the first", async () => {
    let finding = {
      state: "triggered",
      value: "593",
      date: "Dec 2026",
      problem: null,
      fields: monthly,
      oldest_by: "ordered_at_month",
    };
    const server = open(
      "/questions/q1",
      {
        "GET /api/questions/q1/alerts": () => Response.json(settings),
        "POST /api/questions/q1/run": months,
        "POST /api/questions/q1/alerts/test": () => Response.json(finding),
        "POST /api/questions/q1/alerts": () => Response.json(alert, { status: 201 }),
      },
      "viewer",
    );
    await screen.findByRole("grid");
    press("Alerts");
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    await screen.findByLabelText("Name");
    const labels = (field: string) =>
      [...screen.getByLabelText<HTMLSelectElement>(field).options].map(({ label }) => label);
    expect(labels("Column")).toEqual(["Number of rows"]);
    expect(labels("Row")).toEqual(["The latest by Month of ordered at", "The first row"]);
    expect(screen.getByLabelText<HTMLSelectElement>("Row").value).toBe("ordered_at_month");
    fill("Name", "Few orders");
    fill("Alert when", "below");
    expect(screen.getByText(/Later dates, such as those of a forecast, do not count\..* can grow/)).toBeDefined();
    fill("Lower limit", "700");
    press("Try it");
    expect(await screen.findByText("The condition is met now. Number of rows: 593 on Dec 2026.")).toBeDefined();
    const latest = { kind: "below", column: "count", latest_by: "ordered_at_month", lower: "700" };
    expect(server.sent("POST /api/questions/q1/alerts/test")).toEqual([{ condition: latest }]);

    // The first row is the oldest one, and one click leads back. A try that failed does not take that away.
    finding = { ...finding, state: "failed", fields: [] };
    press("Try it");
    await screen.findByText(/^Plotgres cannot tell whether/);
    fill("Row", "");
    expect(screen.getByText("The first row is the oldest one by Month of ordered at.")).toBeDefined();
    finding = { ...finding, state: "normal", value: "851", date: "Jan 2025", oldest_by: "ordered_at_month" };
    press("Try it");
    expect(
      await screen.findByText("The condition is not met now. Number of rows: 851 on Jan 2025, the first row."),
    ).toBeDefined();
    expect(screen.getByText("The first row is the oldest one by Month of ordered at.")).toBeDefined();
    press("Keep the first row");
    expect(screen.queryByText(/The first row is the oldest one/)).toBeNull();
    press("Save alert");
    await waitFor(() => {
      expect(server.sent("POST /api/questions/q1/alerts")).toEqual([
        expect.objectContaining({ condition: { kind: "below", column: "count", lower: "700" }, first_row_meant: true }),
      ]);
    });
  });

  it("leads back from the oldest row to the latest", async () => {
    const latest = { kind: "below", column: "count", latest_by: "ordered_at_month", lower: "700" };
    const server = open(
      "/questions/q1",
      {
        "GET /api/questions/q1/alerts": () => Response.json(settings),
        "POST /api/questions/q1/run": months,
        "POST /api/questions/q1/alerts/test": () =>
          Response.json({
            state: "normal",
            value: "851",
            date: "Jan 2025",
            problem: null,
            fields: monthly,
            oldest_by: "ordered_at_month",
          }),
        "POST /api/questions/q1/alerts": () => Response.json(alert, { status: 201 }),
      },
      "viewer",
    );
    await screen.findByRole("grid");
    press("Alerts");
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    await screen.findByLabelText("Name");
    fill("Name", "Few orders");
    fill("Alert when", "below");
    fill("Lower limit", "700");
    fill("Row", "");
    press("Try it");
    await screen.findByText("The first row is the oldest one by Month of ordered at.");
    press("Use the latest row");
    expect(screen.queryByText(/The first row is the oldest one/)).toBeNull();
    press("Save alert");
    await waitFor(() => {
      expect(server.sent("POST /api/questions/q1/alerts")).toEqual([expect.objectContaining({ condition: latest })]);
    });
  });

  it.each([
    [
      "a list of things with a date",
      [
        ["host", "text"],
        ["errors", "bigint"],
        ["last_seen", "date"],
      ],
      [
        ["a", "120", "2026-01-01"],
        ["b", "3", "2026-12-20"],
      ],
    ],
    [
      "a count with the last date",
      [
        ["errors", "bigint"],
        ["last_seen", "date"],
      ],
      [["0", null]],
    ],
  ] as const)("reads the first row of %s, unless somebody chooses", async (_, columns, rows) => {
    open(
      "/questions/q1",
      {
        "GET /api/questions/q1/alerts": () => Response.json(settings),
        "POST /api/questions/q1/run": () =>
          ndjson([
            sourceLine(3),
            columnsLine(...columns.map(([name, type]): [string, string] => [name, type])),
            ...rows,
            { ...lastLine, row_count: rows.length },
          ]),
      },
      "viewer",
    );
    await screen.findByText(rows.length === 1 ? /^1 row in/ : /^2 rows in/);
    press("Alerts");
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    await screen.findByLabelText("Name");
    const chosen = screen.getByLabelText<HTMLSelectElement>("Row");
    expect(chosen.value).toBe("");
    expect([...chosen.options].map(({ label }) => label)).toEqual(["The latest by last_seen", "The first row"]);
    // Also before anything is tried, because no other sign is there.
    expect(screen.queryAllByText("The first row is the oldest one by last_seen.")).toHaveLength(rows.length - 1);
  });

  it("reads the columns if there is no result, or says why it cannot", async () => {
    writeDraft("u1", "q1", {
      kind: "sql",
      connectionId: "c1",
      name: "Orders",
      description: "",
      sql: "select 2 as n",
      declarations: [],
      showAs: "table",
      version: 3,
    });
    let finding: object = {
      state: "failed",
      value: null,
      problem: "The query took longer than this connection allows.",
      fields: [],
    };
    open("/questions/q1", {
      "GET /api/questions/q1/alerts": () => Response.json(settings),
      "POST /api/questions/q1/alerts/test": () => Response.json(finding),
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this question" }));
    press("Alerts", "menuitem");
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    await screen.findByLabelText("Name");
    press("Read the columns");
    expect(
      await screen.findByText("The columns could not be read. The query took longer than this connection allows."),
    ).toBeDefined();
    finding = {
      state: "triggered",
      value: "2",
      problem: null,
      fields: monthly,
      series_by: "ordered_at_month",
      oldest_by: "ordered_at_month",
    };
    press("Read the columns");
    await waitFor(() => {
      expect(screen.getByLabelText<HTMLSelectElement>("Row").value).toBe("ordered_at_month");
    });
    expect(screen.queryByText(/These times have no time zone/)).toBeNull();
    fill("Row", "");
    expect(screen.getByText("The first row is the oldest one by Month of ordered at.")).toBeDefined();
  });

  it("says where times without a time zone are", async () => {
    open(
      "/questions/q1",
      {
        "GET /api/questions/q1/alerts": () => Response.json(settings),
        "POST /api/questions/q1/run": () =>
          ndjson([
            sourceLine(3),
            columnsLine(["at", "timestamp without time zone"], ["n", "integer"]),
            ["2026-01-01 10:00:00", "1"],
            ["2026-01-01 11:00:00", "2"],
            { ...lastLine, row_count: 2 },
          ]),
      },
      "viewer",
    );
    await screen.findByText(/^2 rows in/);
    press("Alerts");
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    expect(
      await screen.findByText(/These times have no time zone, so they count as times in that of the connection\./),
    ).toBeDefined();
  });

  it("says that it uses the saved question while there are unsaved changes", async () => {
    const list = { "GET /api/questions/q1/alerts": () => Response.json(settings) };
    const begin = async () => {
      fireEvent.click(await screen.findByRole("button", { name: "More for this question" }));
      press("Alerts", "menuitem");
      fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
      await screen.findByLabelText("Name");
    };
    open("/questions/q1", list);
    await begin();
    expect(screen.queryByText(/It runs as it was saved/)).toBeNull();
    cleanup();
    writeDraft("u1", "q1", {
      kind: "sql",
      connectionId: "c1",
      name: "Orders",
      description: "",
      sql: "select 2 as n",
      declarations: [],
      showAs: "table",
      version: 3,
    });
    open("/questions/q1", list);
    await begin();
    expect(screen.getByText(/It runs as it was saved/)).toBeDefined();
  });

  it("says why there cannot be one, or nothing can be sent", async () => {
    const server = open("/questions/q1", {
      "GET /api/questions/q1/alerts": () =>
        Response.json({ ...settings, refusal: "This connection tells the database who runs a query." }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this question" }));
    press("Alerts", "menuitem");
    expect(await screen.findByText("This connection tells the database who runs a query.")).toBeDefined();
    expect(screen.queryByRole("button", { name: "New alert" })).toBeNull();
    press("Close");
    server.routes["GET /api/questions/q1/alerts"] = () =>
      Response.json({ ...settings, channels: [], may_include_value: false });
    press("More for this question");
    press("Alerts", "menuitem");
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    expect(await screen.findByText(/Plotgres is not set up to send email/)).toBeDefined();
    expect(screen.getByLabelText<HTMLInputElement>("The value, or the number of rows").disabled).toBe(true);
  });
});

describe("saving an alert that is refused", () => {
  const refusal = (code: string, message: string) => () => Response.json({ error: { code, message } }, { status: 422 });
  async function edit(channels: readonly string[], destinations: Alert["destinations"]) {
    const current = { ...alert, destinations };
    const server = open("/alerts", {
      "GET /api/alerts": () => Response.json({ alerts: [current] }),
      "GET /api/questions/q1/alerts": () => Response.json({ ...settings, channels, alerts: [current] }),
    });
    fireEvent.click(within(await row()).getByRole("button", { name: "Actions for Stock is low" }));
    press("Edit", "menuitem");
    await screen.findByLabelText("Name");
    return server;
  }
  const slackTo = (...names: string[]) => names.map((recipient) => ({ channel: "slack", recipient }));
  const save = () => {
    press("Save alert");
  };
  /** What stands directly above the buttons. */
  const above = () => screen.getByRole("button", { name: "Save alert" }).parentElement?.previousElementSibling;

  it.each([
    ["with email", ["email"]],
    ["without email", []],
  ])("shows at which channel, %s", async (_, channels) => {
    const server = await edit(channels, slackTo("#sales", "#gone"));
    server.routes["PUT /api/alerts/a1"] = refusal(
      "channel_not_allowed",
      "The settings of Plotgres do not allow messages to #gone in Slack.",
    );
    save();
    await screen.findByText(/do not allow messages to #gone/);
    const gone = screen.getByLabelText("#gone");
    expect(gone.getAttribute("aria-invalid")).toBe("true");
    expect(document.getElementById(gone.getAttribute("aria-describedby") ?? "")?.textContent).toContain(
      "#gone in Slack",
    );
    expect(document.activeElement).toBe(gone);
  });

  it.each([
    ["a channel that is on the list here", "channel_not_allowed"],
    ["too many recipients", "too_many_destinations"],
    ["an address", "recipient_not_allowed"],
    ["something without a field", "alert_value_forbidden"],
    ["an unknown reason", "brand_new"],
  ])("shows it above the buttons if its field is not there: %s", async (_, code) => {
    const server = await edit([], slackTo("#sales"));
    server.routes["PUT /api/alerts/a1"] = refusal(code, "That is not possible.");
    save();
    await screen.findByText("That is not possible.");
    expect(above()?.getAttribute("role")).toBe("alert");
    expect(above()?.textContent).toBe("That is not possible.");
    server.routes["PUT /api/alerts/a1"] = () => Response.json(alert);
    save();
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });
  });
});

describe("leaving the form", () => {
  const escape = (name: string) => {
    fireEvent(screen.getByRole("dialog", { name }), new Event("cancel", { cancelable: true }));
  };
  const asks = () => screen.queryByRole("alertdialog", { name: "Leave without saving?" });

  it("asks only if something was entered", async () => {
    open("/questions/q1", { "GET /api/questions/q1/alerts": () => Response.json(settings) }, "viewer");
    const begin = async () => {
      fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
      await screen.findByLabelText("Name");
    };
    fireEvent.click(await screen.findByRole("button", { name: "Alerts" }));
    await begin();
    escape("Alerts");
    expect(asks()).toBeNull();
    expect(screen.queryByRole("dialog", { name: "Alerts" })).toBeNull();

    press("Alerts");
    await begin();
    fill("Name", "Stock");
    escape("Alerts");
    expect(asks()).not.toBeNull();
    fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Cancel" }));
    expect(asks()).toBeNull();
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("Stock");
    // A browser may close it without asking first when Escape is pressed again.
    screen.getByRole<HTMLDialogElement>("dialog", { name: "Alerts" }).close();
    await waitFor(() => {
      expect(asks()).not.toBeNull();
    });
    expect(screen.getByRole<HTMLDialogElement>("dialog", { name: "Alerts" }).open).toBe(true);
    fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Cancel" }));
    press("Cancel");
    press("Discard changes");
    expect(await screen.findByRole("button", { name: "New alert" })).toBeDefined(); // Back in the list.
    escape("Alerts");
    expect(asks()).toBeNull();
    expect(screen.queryByRole("dialog", { name: "Alerts" })).toBeNull();
  });
});

describe("the list of alerts", () => {
  const paused = (by: "owner" | "administrator"): Alert => ({
    ...alert,
    paused: { at: "2026-01-31T09:00:00Z", by, reason: "Why." },
  });
  const actions = async () => {
    fireEvent.click(within(await row()).getByRole("button", { name: "Actions for Stock is low" }));
    return screen.getAllByRole("menuitem").map(({ textContent }) => textContent);
  };

  it("offers owners to start only what they may start", async () => {
    open("/alerts", { "GET /api/alerts": () => Response.json({ alerts: [paused("administrator")] }) });
    expect(await actions()).not.toContain("Start again");
    cleanup();
    open("/alerts", { "GET /api/alerts": () => Response.json({ alerts: [paused("owner")] }) });
    expect(await actions()).toContain("Start again");
  });

  it("lets administrators take over the pause of an owner, and names the owners on a question", async () => {
    const server = open(
      "/questions/q1",
      {
        "GET /api/questions/q1/alerts": () => Response.json({ ...settings, alerts: [paused("owner")] }),
        "POST /api/schedules/a1/pause": () => new Response(null, { status: 204 }),
      },
      "administrator",
      "u2",
    );
    fireEvent.click(await screen.findByRole("button", { name: "Show alert" }));
    expect((await row()).textContent).toContain("Belongs to Ada");
    expect(await actions()).toContain("Start again");
    press("Keep the owner from starting it", "menuitem");
    await waitFor(() => {
      expect(server.sent("POST /api/schedules/a1/pause")).toHaveLength(1);
    });
  });

  it("says that an alert reads the oldest row, and lets its owner change that at once", async () => {
    const condition = { kind: "below" as const, column: "count", lower: "700" };
    let current: Alert = {
      ...alert,
      condition,
      titles: { count: "Number of rows", ordered_at_month: "Month of ordered at" },
      oldest_by: "ordered_at_month",
      last_check: {
        id: "k1",
        checked_at: "2026-01-31T09:00:00Z",
        state: "normal",
        value: "851",
        date: "Jan 2025",
        problem: null,
        notified: false,
        dropped: 0,
      },
    };
    const list: Record<string, Handler> = {
      "GET /api/alerts": () => Response.json({ alerts: [current] }),
      "PUT /api/alerts/a1": (body) => {
        const { first_row_meant: isMeant = false } = body as { first_row_meant?: boolean };
        current = { ...current, ...(body as object), ...(isMeant ? {} : { oldest_by: null, last_check: null }) };
        return Response.json(current);
      },
    };
    let server = open("/alerts", list);
    expect((await row()).textContent).toContain("Number of rows is below 700");
    expect((await row()).textContent).toContain("The first row was the oldest one by Month of ordered at.");
    expect((await row()).textContent).toContain("Number of rows: 851 on Jan 2025, the first row");
    // Each button names its alert, because there can be many of them.
    press("Keep the first row for Stock is low");
    await waitFor(() => {
      expect(screen.queryByText(/The first row was the oldest one/)).toBeNull();
    });
    expect(server.sent("PUT /api/alerts/a1")).toEqual([expect.objectContaining({ condition, first_row_meant: true })]);
    cleanup();
    current = { ...current, first_row_meant: false, oldest_by: "ordered_at_month" };
    server = open("/alerts", list);
    await row();
    press("Check the latest row for Stock is low");
    await waitFor(async () => {
      expect((await row()).textContent).toContain("in the latest row by Month of ordered at");
    });
    expect(screen.queryByText(/The first row was the oldest one/)).toBeNull();
    const { name, schedule, repeat, include, destinations } = alert;
    expect(server.sent("PUT /api/alerts/a1")).toEqual([
      { name, condition: { ...condition, latest_by: "ordered_at_month" }, schedule, repeat, include, destinations },
    ]);

    // Only the owner changes what is sent.
    cleanup();
    open(
      "/alerts",
      {
        "GET /api/alerts/all": () =>
          Response.json({ alerts: [{ ...current, oldest_by: "ordered_at_month", condition }] }),
      },
      "administrator",
      "u2",
    );
    expect((await row()).textContent).toContain("The first row was the oldest one");
    expect(screen.queryByRole("button", { name: /^Check the latest row/ })).toBeNull();
  });

  it("says that messages were left out", async () => {
    open("/alerts", {
      "GET /api/alerts": () =>
        Response.json({ alerts: [{ ...alert, last_check: { ...alert.last_check, notified: false, dropped: 1 } }] }),
    });
    expect((await row()).textContent).toContain(
      "1 message was not sent, because all alerts of a person together send at most 200 a day",
    );
  });

  it("has one's own, and changes them", async () => {
    let current = alert;
    const server = open("/alerts", {
      "GET /api/alerts": () => Response.json({ alerts: [current] }),
      "GET /api/questions/q1/alerts": () => Response.json({ ...settings, alerts: [current] }),
      "PUT /api/alerts/a1": () => Response.json(current),
      "POST /api/alerts/a1/mute": (body) => {
        current = { ...current, muted_until: (body as { until: string | null }).until };
        return new Response(null, { status: 204 });
      },
      "POST /api/alerts/a1/pause": () => {
        current = { ...current, paused: { at: "2026-01-31T09:00:00Z", by: "owner", reason: "The owner paused it." } };
        return new Response(null, { status: 204 });
      },
    });
    expect((await row()).textContent).toContain("Triggered");
    expect((await row()).textContent).toContain("pieces: 12");
    expect(
      within(await row())
        .getByRole("link", { name: "Stock is low" })
        .getAttribute("href"),
    ).toBe("/questions/q1");
    expect(
      within(screen.getByRole("navigation", { name: "Main" }))
        .getByRole("link", { name: "Alerts" })
        .getAttribute("href"),
    ).toBe("/alerts");
    press("Actions for Stock is low");
    expect(screen.queryByRole("menuitem", { name: "Give to someone else" })).toBeNull();
    press("Mute for a day", "menuitem");
    await waitFor(async () => {
      expect((await row()).textContent).toContain("Muted until");
    });
    const { until } = server.sent("POST /api/alerts/a1/mute")[0] as { until: string };
    expect(Math.round((Date.parse(until) - Date.now()) / 3_600_000)).toBe(24);
    press("Actions for Stock is low");
    press("Unmute", "menuitem");
    await waitFor(async () => {
      expect((await row()).textContent).not.toContain("Muted until");
    });
    press("Actions for Stock is low");
    press("Pause", "menuitem");
    await waitFor(async () => {
      expect((await row()).textContent).toContain("The owner paused it.");
    });

    press("Actions for Stock is low");
    press("Edit", "menuitem");
    expect((await screen.findByLabelText<HTMLTextAreaElement>(/^Email addresses/)).value).toBe("bo@example.com");
    fill("Name", "Stock is very low");
    press("Save alert");
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "Edit alert" })).toBeNull();
    });
    // Also the channel that may not be used any more.
    expect(server.sent("PUT /api/alerts/a1")).toEqual([
      expect.objectContaining({
        name: "Stock is very low",
        repeat: alert.repeat,
        destinations: alert.destinations,
        schedule: alert.schedule,
        condition: alert.condition,
      }),
    ]);
  });

  it("lets administrators pause the alerts of others and give them away, but not change them", async () => {
    const server = open(
      "/alerts",
      {
        "GET /api/alerts/all": () => Response.json({ alerts: [alert] }),
        "POST /api/schedules/a1/pause": () => new Response(null, { status: 204 }),
        "GET /api/users": () =>
          Response.json({ users: [{ id: "u3", name: "Cy", email: "cy@example.com", role: "editor", active: true }] }),
        "PUT /api/schedules/a1/owner": () => new Response(null, { status: 204 }),
        "GET /api/alerts/a1/checks": () =>
          Response.json({
            next_before: null,
            checks: [
              {
                ...alert.last_check,
                messages: [
                  { channel: "email", recipient: "bo@example.com", status: "failed", error: "No such mailbox." },
                ],
              },
              {
                ...alert.last_check,
                id: "k0",
                state: "failed",
                value: null,
                problem: "The question returned no row.",
                notified: false,
                dropped: 2,
                messages: [],
              },
              {
                ...alert.last_check,
                id: "kc",
                state: "cancelled",
                value: null,
                problem: "Someone cancelled the query.",
                notified: false,
                messages: [],
              },
            ],
          }),
      },
      "administrator",
      "u2",
    );
    expect((await row()).textContent).toContain("Ada");
    press("Actions for Stock is low");
    for (const name of ["Edit", "Mute for a day"]) {
      expect(screen.queryByRole("menuitem", { name })).toBeNull();
    }
    press("Pause", "menuitem");
    await waitFor(() => {
      expect(server.sent("POST /api/schedules/a1/pause")).toHaveLength(1);
    });
    press("Actions for Stock is low");
    press("Give to someone else", "menuitem");
    fireEvent.click(await screen.findByRole("button", { name: "Give the schedule" }));
    await waitFor(() => {
      expect(server.sent("PUT /api/schedules/a1/owner")).toEqual([{ owner_id: "u3" }]);
    });
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "Give to someone else" })).toBeNull();
    });
    press("Actions for Stock is low");
    press("History", "menuitem");
    const checks = await screen.findByRole("table", { name: "Checks" });
    expect(checks.textContent).toContain("bo@example.com: not sent. No such mailbox.");
    expect(checks.textContent).toContain("Check failed");
    expect(checks.textContent).toContain(
      "No notifications sent2 messages were not sent, because all alerts of a person together send at most 200 a day",
    );
    expect(within(checks).getByText("Cancelled")).toBeDefined();
  });

  it("starts a new one for a question, and suggests its column, its name and people", async () => {
    const server = open("/alerts", {
      "GET /api/alerts": () => Response.json({ alerts: [] }),
      "GET /api/questions": () =>
        Response.json({
          questions: [testQuestion({ name: "Stock" })].map((question) => ({
            ...question,
            visualization_type: "table",
          })),
        }),
      "GET /api/people": () =>
        Response.json({
          people: [
            { name: "Ada", email: "ada@example.com" },
            { name: "Bo", email: "bo@example.com" },
          ],
        }),
      "GET /api/questions/q1/alerts": () => Response.json(settings),
      "POST /api/questions/q1/alerts/test": () =>
        Response.json({
          state: "triggered",
          value: "1",
          problem: null,
          fields: [{ name: "pieces", type: "integer" }],
          oldest_by: null,
        }),
      "POST /api/questions/q1/alerts": () => Response.json(alert, { status: 201 }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "New alert" }));
    fireEvent.click(await screen.findByRole("option", { name: /^Stock/ }));
    let dialog = within(await screen.findByRole("dialog", { name: "New alert" }));
    // The question runs once without a click, because no result is on this page.
    await waitFor(() => {
      expect(dialog.getByLabelText<HTMLSelectElement>("Column").value).toBe("pieces");
    });
    expect(server.sent("POST /api/questions/q1/alerts/test")).toEqual([{ condition: { kind: "rows" } }]);
    expect(dialog.getByRole("button", { name: "Use this name: Stock" })).toBeDefined();
    // Nobody entered anything yet, so nothing can be lost.
    fireEvent.click(dialog.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "New alert" })).toBeNull();
    });
    fireEvent.click(screen.getByRole("button", { name: "New alert" }));
    fireEvent.click(await screen.findByRole("option", { name: /^Stock/ }));
    dialog = within(await screen.findByRole("dialog", { name: "New alert" }));
    await waitFor(() => {
      expect(dialog.getByLabelText<HTMLSelectElement>("Column").value).toBe("pieces");
    });
    fill("Upper limit", "20");
    // The name goes to everyone who gets a message, so it is only suggested.
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("");
    fireEvent.click(dialog.getByRole("button", { name: "Use this name: Stock: pieces is above 20" }));
    // The button is gone, so the focus goes where its text went.
    expect(document.activeElement).toBe(screen.getByLabelText("Name"));
    fireEvent.click(dialog.getByRole("button", { name: "Add me" }));
    fireEvent.click(dialog.getByRole("button", { name: "Add a person" }));
    fireEvent.click(await dialog.findByRole("option", { name: /^Bo/ }));
    expect(dialog.queryByRole("button", { name: /^Add/ })).toBeNull();
    fireEvent.click(dialog.getByRole("button", { name: "Save alert" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "New alert" })).toBeNull();
    });
    expect(server.sent("POST /api/questions/q1/alerts")).toEqual([
      expect.objectContaining({
        name: "Stock: pieces is above 20",
        destinations: [
          { channel: "email", recipient: "ada@example.com" },
          { channel: "email", recipient: "bo@example.com" },
          { channel: "slack", recipient: "#alerts" },
        ],
      }),
    ]);
  });
});

describe("the words of alerts", () => {
  it("say what was found, and never that all is well without an answer", () => {
    expect(describeFinding({ kind: "rows" }, { state: "normal", value: "0", problem: null })).toBe(
      "The condition is not met now. Rows: 0.",
    );
    expect(
      describeFinding(
        { kind: "above", column: "n", upper: "1" },
        { state: "failed", value: null, problem: "The column “n” is NULL." },
      ),
    ).toBe("Plotgres cannot tell whether the condition is met. The column “n” is NULL.");
  });

  it("describe messages, pauses and addresses", () => {
    const check: CheckWithMessages = {
      id: "k",
      checked_at: "",
      state: "normal",
      value: null,
      problem: null,
      notified: true,
      dropped: 0,
      messages: [],
    };
    expect(describeMessages(check)).toEqual(["Notifications created"]);
    expect(pauseOptions(90).map(({ label }) => label)).toEqual(["1 hour", "90 minutes", "4 hours", "1 day", "7 days"]);
    expect(addressesIn(" a@b.c;\n d@e.f, a@b.c ")).toEqual(["a@b.c", "d@e.f"]);
  });
});
