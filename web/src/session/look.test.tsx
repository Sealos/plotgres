import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { UserAccount, Visualization } from "../api/types";
import { topFolder } from "../app/folders";
import { tableVisualization } from "../questions/visualization";
import { routes as pages } from "../routes";
import { columnsLine, lastLine, ndjson, testQuestion } from "../test/api";
import { serve } from "../test/server";

const ada = { id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" };
const bo: UserAccount = {
  id: "u2",
  name: "Bo",
  email: "bo@example.com",
  role: "editor",
  active: true,
  has_password: true,
  last_sign_in_at: null,
  has_identity: false,
  connected_providers: [],
  connect_by_email: true,
  can_allow_email: false,
};
const team = {
  created_by: { id: "u1", name: "Ada" },
  folder_id: topFolder,
  owner: { id: "u2", name: "Bo" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
};

/** What the server refuses while somebody looks, which no page may ask for then. */
const allowed =
  /^(GET \/api\/(account|connections|dashboards(\/d1)?|questions(\/q1)?|events(\?.*)?|folders|library\/(items|facets|search).*|map|setup|sign-in)|POST \/api\/(questions\/q1|dashboards\/d1\/cards\/c1)\/run|DELETE \/api\/(look|session))$/;

function start(
  path: string,
  {
    looking = false,
    seconds = 600,
    visualization = tableVisualization,
  }: { looking?: boolean; seconds?: number; visualization?: Visualization } = {},
) {
  const state = { looking, asked: [] as string[] };
  const question = testQuestion({ scheduled: true, visualization });
  const server = serve({
    "GET /api/account": () =>
      Response.json(
        state.looking ? { ...bo, look: { id: "l1", by: { id: "u1", name: "Ada" }, seconds_left: seconds } } : ada,
      ),
    "GET /api/connections": () =>
      Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql", sql_help: true }] }),
    "GET /api/questions": () =>
      Response.json({ questions: [{ ...question, sql: undefined, visualization_type: "table" }] }),
    "GET /api/questions/q1": () => Response.json(question),
    "GET /api/dashboards": () =>
      Response.json({
        dashboards: [{ id: "d1", name: "Sales", description: "", refresh_seconds: null, version: 1, ...team }],
      }),
    "GET /api/dashboards/d1": () =>
      Response.json({
        id: "d1",
        name: "Sales",
        description: "",
        refresh_seconds: null,
        version: 1,
        ...team,
        filters: [],
        tabs: [],
        cards: [
          {
            id: "c1",
            kind: "question",
            status: "ready",
            title: "Card",
            question,
            mappings: [],
            x: 0,
            y: 0,
            width: 6,
            height: 4,
          },
        ],
      }),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
    "GET /api/users": () =>
      Response.json({ users: [{ ...ada, active: true, has_password: true, last_sign_in_at: null }, bo] }),
    "POST /api/questions/q1/run": () => ndjson([columnsLine(["n", "integer"]), ["42"], lastLine]),
    "POST /api/dashboards/d1/cards/c1/run": () => ndjson([columnsLine(["n", "integer"]), ["42"], lastLine]),
    "POST /api/look": () => {
      state.looking = true;
      return Response.json({ ends_at: "2026-01-31T12:15:00Z" }, { status: 201 });
    },
    "DELETE /api/look": () => {
      state.looking = false;
      return new Response(null, { status: 204 });
    },
  });
  const answer = globalThis.fetch;
  vi.stubGlobal("fetch", (address: string, options: RequestInit = {}) => {
    if (state.looking) {
      state.asked.push(`${options.method ?? "GET"} ${address}`);
    }
    return answer(address, options);
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { state, router, ...server };
}

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
});
afterEach(cleanup);

const bar = () => screen.findByRole("region", { name: "Viewing as someone else" });

it("starts on the page of a user and ends in the bar, and keeps the unsaved work of the administrator", async () => {
  sessionStorage.setItem("plotgres.draft.u1.new", "{}");
  const { router, sent } = start("/users/u2");
  fireEvent.click(await screen.findByRole("button", { name: "See as this user" }));
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Start looking" }));
  const shown = await bar();
  expect(sent("POST /api/look")).toEqual([{ user_id: "u2" }]);
  expect(shown.textContent).toContain("You see Plotgres as Bo, editor.");
  expect(shown.textContent).toContain("Ends in 10 minutes.");
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/dashboards");
  });
  expect(
    within(screen.getByRole("navigation", { name: "Main" }))
      .getAllByRole("link")
      .map(({ textContent }) => textContent),
  ).toEqual(["Dashboards", "Questions", "Library"]);
  expect(screen.queryByRole("button", { name: "Create" })).toBeNull();
  expect(sessionStorage.getItem("plotgres.draft.u1.new")).toBe("{}");

  fireEvent.click(within(shown).getByRole("button", { name: "Exit preview" }));
  await screen.findByRole("button", { name: "See as this user" });
  expect(screen.queryByRole("region", { name: "Viewing as someone else" })).toBeNull();
  expect(router.state.location.pathname).toBe("/users/u2");
  expect(sessionStorage.getItem("plotgres.draft.u1.new")).toBe("{}");
});

it("does not offer to look as an administrator", async () => {
  start("/users/u1");
  await screen.findByLabelText("Role");
  expect(screen.queryByRole("button", { name: "See as this user" })).toBeNull();
});

it.each([["/dashboards"], ["/dashboards/d1"], ["/questions"], ["/questions/q1"], ["/library"]])(
  "asks only for what there is to see on %s",
  async (path) => {
    const { state } = start(path, { looking: true });
    await bar();
    if (path.endsWith("1")) {
      await screen.findByText(path.startsWith("/questions") ? /^1 row/ : "42");
    } else {
      await screen.findAllByText(path === "/questions" ? "Orders" : "Sales");
    }
    expect(state.asked.filter((request) => !allowed.test(request))).toEqual([]);
    for (const name of [
      /^Export/,
      "Alerts",
      "Reports",
      "Share",
      /^Actions for/,
      "Save",
      "Edit",
      "Add to dashboard",
      "New dashboard",
    ]) {
      expect(screen.queryByRole("button", { name })).toBeNull();
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
  },
);

it.each([[false], [true]])(
  "prints and saves pictures only for whoever sees Plotgres as themself, looking: %s",
  async (looking) => {
    const print = vi.fn();
    vi.stubGlobal("print", print);
    const { router } = start("/dashboards/d1", {
      looking,
      visualization: { ...tableVisualization, type: "kpi", series: [{ column: "n", label: "", color: null }] },
    });
    const chart = await screen.findByRole("figure", {}, { timeout: 5000 });
    expect(within(chart).queryAllByRole("button", { name: "Save as a picture" })).toHaveLength(looking ? 0 : 1);
    fireEvent.click(screen.getByRole("button", { name: "More for this dashboard" }));
    await screen.findByRole("menuitem", { name: "Full screen" });
    expect(screen.queryAllByRole("menuitem", { name: "Print or save as PDF" })).toHaveLength(looking ? 0 : 1);
    // The menu of the browser prints the page as it is then, with the bar.
    fireEvent(window, new Event("beforeprint"));
    expect(document.querySelectorAll("[data-sheet-of-paper]")).toHaveLength(looking ? 0 : 1);
    fireEvent(window, new Event("afterprint"));

    await act(() => router.navigate("/questions/q1"));
    await screen.findByText(/^1 row/);
    await waitFor(() => {
      expect(screen.queryAllByRole("button", { name: "More for this question" })).toHaveLength(looking ? 0 : 1);
    });
    expect(print).not.toHaveBeenCalled();
  },
);

it.each([[false], [true]])(
  "offers help with SQL only to whoever may change something, looking: %s",
  async (looking) => {
    start("/questions/new?kind=sql", { looking });
    await screen.findByRole("button", { name: /^Run/ });
    expect(screen.queryAllByRole("button", { name: "AI SQL assistant" })).toHaveLength(looking ? 0 : 1);
  },
);

it("shows the page of the administrator again when the time is over", async () => {
  const { state } = start("/dashboards/d1", { looking: true, seconds: 0 });
  await bar();
  state.looking = false;
  const dialog = await screen.findByRole("dialog", { name: "You see Plotgres as yourself again" }, { timeout: 5000 });
  expect(dialog.textContent).toContain("The preview as Bo has ended.");
  expect(screen.queryByRole("region", { name: "Viewing as someone else" })).toBeNull();
  fireEvent.click(within(dialog).getByRole("button", { name: "OK" }));
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

it("counts the rest of the time from when it asked, however long the page took to read the answer", async () => {
  const passed = vi.spyOn(performance, "now");
  const seconds = 600;
  serve({
    "GET /api/account": () =>
      Response.json({ ...bo, look: { id: "l1", by: { id: "u1", name: "Ada" }, seconds_left: seconds } }),
  });
  passed.mockReturnValue(1000);
  const router = createMemoryRouter(pages, { initialEntries: ["/dashboards"] });
  // The code of the page takes two minutes, and the answer is there all the time.
  passed.mockReturnValue(121_000);
  render(<RouterProvider router={router} />);
  expect((await bar()).textContent).toContain("Ends in 8 minutes.");
});

it("goes on asking if a look lasts longer than the page thought", async () => {
  const { state } = start("/dashboards/d1", { looking: true, seconds: 0 });
  await bar();
  const asked = () => state.asked.filter((route) => route === "GET /api/account").length;
  // The first time is the page itself. Each of the others found that it still lasts.
  await waitFor(
    () => {
      expect(asked()).toBeGreaterThanOrEqual(3);
    },
    { timeout: 15_000 },
  );
  state.looking = false;
  expect(await screen.findByRole("dialog", { name: "You see Plotgres as yourself again" })).toBeDefined();
});
