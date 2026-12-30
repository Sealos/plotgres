import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import type { Card, QuestionSchedule, ScheduleRun, ScheduleState } from "../api/types";
import { routes as pages } from "../routes";
import { clearDrafts } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";

const today = new Date();
today.setHours(7, 0, 0, 0);
const at = today.toISOString();
const daily = { frequency: "daily" as const, time: "07:00", time_zone: "Europe/Rome" };
const none: QuestionSchedule = {
  schedule: null,
  owner: null,
  next_run_at: null,
  paused: null,
  last_run: null,
  result: null,
  refusal: null,
};
const ada = { id: "u1", name: "Ada", active: true };
const scheduled: QuestionSchedule = { ...none, schedule: daily, owner: ada, next_run_at: at };
const rows = (value: string, stored?: object) =>
  ndjson([
    { ...sourceLine(3), ...(stored === undefined ? {} : { stored }) },
    columnsLine(["n", "integer"]),
    [value],
    lastLine,
  ]);
const byStored: Handler = (body) =>
  (body as { stored?: boolean }).stored === true ? rows("1", { at, old: false }) : rows("2");

function open(path: string, routes: Record<string, Handler>, role = "editor") {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/connections": () =>
      Response.json({ connections: [{ id: "c1", name: "Shop", access: role === "viewer" ? "view" : "sql" }] }),
    ...routes,
  });
  render(<RouterProvider router={createMemoryRouter(pages, { initialEntries: [path] })} />);
  return server;
}
const strip = () => screen.findByRole("group", { name: "Schedule" });

beforeEach(() => {
  clearDrafts();
});

describe("a scheduled question", () => {
  const withoutSql = testQuestion({ access: "view", scheduled: true });
  delete withoutSql.sql;

  it("shows a viewer the stored result, its age and a new one on request", async () => {
    const { sent } = open(
      "/questions/q1",
      {
        "GET /api/questions/q1": () => Response.json(withoutSql),
        "GET /api/questions/q1/schedule": () => Response.json(scheduled),
        "POST /api/questions/q1/run": byStored,
      },
      "viewer",
    );
    expect(await within(await strip()).findByText("From 07:00 today")).toBeDefined();
    expect(await within(await strip()).findByText("Every day at 07:00, Europe/Rome")).toBeDefined();
    expect(within(await strip()).queryByRole("button")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Run now" }));
    await waitFor(() => {
      expect(screen.queryByText("From 07:00 today")).toBeNull();
    });
    expect(sent("POST /api/questions/q1/run")).toEqual([{ values: {}, stored: true }, { values: {} }]);
  });

  it("marks an old result, and says why to those who may know", async () => {
    const problem = "The query failed.";
    open(
      "/questions/q1",
      {
        "GET /api/questions/q1": () => Response.json(withoutSql),
        "GET /api/questions/q1/schedule": () =>
          Response.json({ ...scheduled, paused: { at, by: "administrator", reason: "An administrator paused it." } }),
        "POST /api/questions/q1/run": () => rows("1", { at, old: true, problem }),
      },
      "viewer",
    );
    expect(await within(await strip()).findByText("Old")).toBeDefined();
    expect(within(await strip()).getByText(problem)).toBeDefined();
    expect(await within(await strip()).findByText("Paused. An administrator paused it.")).toBeDefined();
  });

  it("shows its author the stored result as the answer to the SQL on the screen", async () => {
    const { sent } = open("/questions/q1", {
      "GET /api/questions/q1": () => Response.json(testQuestion({ scheduled: true })),
      "GET /api/questions/q1/schedule": () => Response.json(scheduled),
      "POST /api/questions/q1/run": byStored,
    });
    expect(await within(await strip()).findByText("From 07:00 today")).toBeDefined();
    expect(screen.queryByText("Rows of an earlier query")).toBeNull();
    // Also beside the rows, where the time of a run would mislead.
    const rowsOnScreen = within(screen.getByRole("region", { name: "Result" }))
      .getAllByRole("status")
      .map(({ textContent }) => textContent);
    expect(rowsOnScreen).toContain("1 row, from 07:00 today");
    fireEvent.click(screen.getByRole("button", { name: "Run now" }));
    await waitFor(() => {
      expect(screen.queryByText("From 07:00 today")).toBeNull();
    });
    expect(sent("POST /api/questions/q1/run")).toEqual([{ values: {}, stored: true }, { values: {} }]);
    expect(sent("POST /api/connections/c1/run")).toEqual([]);
  });
});

describe("the dialog", () => {
  async function openDialog(answers: Record<string, Handler>) {
    const server = open("/questions/q1", {
      "GET /api/questions/q1": () => Response.json(testQuestion()),
      "POST /api/connections/c1/run": () => rows("1"),
      "POST /api/questions/q1/run": byStored,
      ...answers,
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this question" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Schedule", hidden: true }));
    return { ...server, dialog: await screen.findByRole("dialog", { name: "Schedule" }) };
  }

  it("makes a schedule in plain words, and stores a first result", async () => {
    const { sent, routes, dialog } = await openDialog({ "GET /api/questions/q1/schedule": () => Response.json(none) });
    routes["PUT /api/questions/q1/schedule"] = (body) => {
      const saved = { ...scheduled, schedule: body };
      routes["GET /api/questions/q1/schedule"] = () => Response.json(saved);
      return Response.json(saved);
    };
    fireEvent.change(await within(dialog).findByLabelText("Run it"), { target: { value: "weekly" } });
    fireEvent.click(within(dialog).getByRole("button", { name: /^Time zone:/ }));
    fireEvent.change(await within(dialog).findByRole("combobox", { name: "Search time zones" }), {
      target: { value: "rome" },
    });
    fireEvent.click(within(dialog).getByRole("option", { name: /^Europe\/Rome/ }));
    expect(within(dialog).getByText("Every weekday at 07:00, Europe/Rome")).toBeDefined();
    for (const day of ["Tuesday", "Wednesday", "Thursday", "Friday", "Monday"]) {
      fireEvent.click(within(dialog).getByLabelText(day));
    }
    fireEvent.click(within(dialog).getByRole("button", { name: "Save schedule" }));
    expect(await within(dialog).findByText("Choose at least one day.")).toBeDefined();
    fireEvent.click(within(dialog).getByLabelText("Sunday"));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save schedule" }));
    expect(await within(await strip()).findByText("Every Sunday at 07:00, Europe/Rome")).toBeDefined();
    expect(sent("PUT /api/questions/q1/schedule")).toEqual([
      { frequency: "weekly", time: "07:00", time_zone: "Europe/Rome", weekdays: [7] },
    ]);
    expect(sent("POST /api/questions/q1/run")).toEqual([{ values: {}, stored: true }]);
  });

  it("changes and removes one", async () => {
    const { sent, routes, dialog } = await openDialog({
      "GET /api/questions/q1": () => Response.json(testQuestion({ scheduled: true })),
      "GET /api/questions/q1/schedule": () =>
        Response.json({ ...scheduled, owner: { id: "u2", name: "Bo", active: true } }),
      "PUT /api/questions/q1/schedule": () =>
        Response.json({ error: { code: "invalid_time_zone", message: "Not this one." } }, { status: 422 }),
      "DELETE /api/questions/q1/schedule": () => new Response(null, { status: 204 }),
    });
    expect(await within(dialog).findByText(/Bo owns this schedule/)).toBeDefined();
    fireEvent.change(within(dialog).getByLabelText("Run it"), { target: { value: "hourly" } });
    // The field says it already.
    expect(within(dialog).queryByText("Every hour", { selector: "strong" })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("Run it"), { target: { value: "monthly" } });
    expect(within(dialog).getByText(/^On day 1 of every month/, { selector: "strong" })).toBeDefined();
    fireEvent.change(within(dialog).getByLabelText("Day of the month"), { target: { value: "31" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save schedule" }));
    expect(await within(dialog).findByText("Not this one.")).toBeDefined();
    expect(sent("PUT /api/questions/q1/schedule")).toEqual([
      { frequency: "monthly", time: "07:00", time_zone: "Europe/Rome", month_day: 31 },
    ]);
    routes["GET /api/questions/q1/schedule"] = () => Response.json(none);
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove schedule" }));
    await waitFor(() => {
      expect(screen.queryByRole("group", { name: "Schedule" })).toBeNull();
    });
  });

  it("says why there cannot be one", async () => {
    const refusal = "An administrator does not allow stored results for this connection.";
    const { dialog } = await openDialog({
      "GET /api/questions/q1/schedule": () => Response.json({ ...none, refusal }),
    });
    expect(await within(dialog).findByText(refusal)).toBeDefined();
    expect(within(dialog).queryByRole("button", { name: "Save schedule" })).toBeNull();
  });
});

it("says for each card of a dashboard whether it is stored, and refreshes without running those", async () => {
  const card = (id: string, y: number, title: string, isScheduled: boolean): Card => ({
    id,
    kind: "question",
    status: "ready",
    title,
    question: testQuestion({ id: `q${id}`, scheduled: isScheduled }),
    x: 0,
    y,
    width: 6,
    height: 4,
    mappings: [],
  });
  const { sent } = open(
    "/dashboards/d1",
    {
      "GET /api/dashboards/d1": () =>
        Response.json({
          id: "d1",
          name: "Sales",
          description: "",
          refresh_seconds: null,
          version: 1,
          created_by: ada,
          updated_at: at,
          filters: [],
          cards: [card("a", 0, "Orders", true), card("b", 4, "Visits", false)],
        }),
      "POST /api/dashboards/d1/cards/a/run": byStored,
      "POST /api/dashboards/d1/cards/b/run": () => rows("5"),
    },
    "viewer",
  );
  const live = { version: 1, filters: {} };
  const orders = await screen.findByRole("region", { name: "Orders" });
  const visits = screen.getByRole("region", { name: "Visits" });
  expect(await within(orders).findByText("From 07:00 today")).toBeDefined();
  expect(await within(visits).findByText("Live")).toBeDefined();
  expect(within(visits).queryByRole("button", { name: "Run Visits now" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  await waitFor(() => {
    expect(sent("POST /api/dashboards/d1/cards/b/run")).toEqual([live, live]);
  });
  await waitFor(() => {
    expect(within(orders).getByRole("button", { name: "Run Orders now" }).ariaBusy).not.toBe("true");
  });
  fireEvent.click(within(orders).getByRole("button", { name: "Run Orders now" }));
  await waitFor(() => {
    expect(within(orders).queryByText("From 07:00 today")).toBeNull();
  });
  expect(sent("POST /api/dashboards/d1/cards/a/run")).toEqual([
    { ...live, stored: true },
    { ...live, stored: true },
    { ...live, stored: false },
  ]);
});

it("shows administrators the schedules and runs, and lets them pause and give one away", async () => {
  const error = "The query failed.";
  const last = {
    id: "r1",
    status: "failed" as const,
    failures: 1,
    scheduled_for: at,
    started_at: at,
    ended_at: at,
    error,
  };
  const about = { title: "Orders", subject: { kind: "question", id: "q1", name: "Orders" } };
  const state: ScheduleState = {
    ...about,
    id: "s1",
    owner: { ...ada, id: "u2", name: "Bo" },
    schedule: daily,
    next_run_at: at,
    paused: null,
    last_run: last,
  };
  const run: ScheduleRun = { ...last, ...about, schedule_id: "s1", owner: state.owner };
  const person = { email: "x@example.com", role: "editor", has_password: true, last_sign_in_at: null };
  const { sent, routes } = open(
    "/activity/schedules",
    {
      "GET /api/schedules": () => Response.json({ schedules: [state] }),
      "GET /api/schedule-runs": () => Response.json({ runs: [run], next_before: null }),
      "GET /api/schedule-runs?schedule_id=s1": () => Response.json({ runs: [], next_before: null }),
      "GET /api/users": () =>
        Response.json({
          users: [
            { ...ada, ...person },
            { ...person, id: "u3", name: "Cy", active: false },
            { ...person, id: "u2", name: "Bo", active: true },
          ],
        }),
      "POST /api/schedules/s1/pause": () => new Response(null, { status: 204 }),
      "PUT /api/schedules/s1/owner": () => new Response(null, { status: 204 }),
    },
    "administrator",
  );
  const table = await screen.findByRole("table", { name: "Schedules" });
  expect(within(table).getByRole("link", { name: "Orders" }).getAttribute("href")).toBe("/questions/q1");
  expect(within(table).getByText(new RegExp(error))).toBeDefined();
  expect(within(await screen.findByRole("table", { name: "Runs" })).getByText(error)).toBeDefined();

  const choose = (name: string) => {
    fireEvent.click(screen.getByRole("button", { name: "More for the schedule of Orders" }));
    fireEvent.click(screen.getByRole("menuitem", { name, hidden: true }));
  };
  routes["GET /api/schedules"] = () =>
    Response.json({
      schedules: [{ ...state, paused: { at, by: "administrator", reason: "An administrator paused it." } }],
    });
  choose("Pause");
  expect(await screen.findByText("An administrator paused it.")).toBeDefined();
  expect(sent("POST /api/schedules/s1/pause")).toHaveLength(1);

  choose("Give to someone else");
  // Neither the owner nor someone who was deactivated.
  const field = await screen.findByLabelText("New owner");
  expect(
    within(field)
      .getAllByRole("option")
      .map(({ textContent }) => textContent),
  ).toEqual(["Ada (x@example.com)"]);
  fireEvent.click(screen.getByRole("button", { name: "Give the schedule" }));
  await waitFor(() => {
    expect(sent("PUT /api/schedules/s1/owner")).toEqual([{ owner_id: "u1" }]);
  });

  choose("Show its runs");
  expect(await screen.findByText("Nothing found")).toBeDefined();
});
