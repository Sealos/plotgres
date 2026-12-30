import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it } from "vitest";

import type { Dashboard, DashboardInput } from "../api/types";
import { personalFolder, topFolder } from "../app/folders";
import { routes as pages } from "../routes";
import { clearDrafts } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";

const ada = { id: "u1", name: "Ada" };
const sales: Dashboard = {
  id: "d1",
  name: "Sales",
  description: "What we sell",
  refresh_seconds: 60,
  version: 4,
  created_by: ada,
  folder_id: topFolder,
  owner: ada,
  tags: ["a"],
  updated_at: "2026-01-31T12:00:00Z",
  filters: [],
  cards: [
    { id: "t", kind: "text", status: "ready", title: "Note", body: "Paid orders", x: 0, y: 0, width: 6, height: 4 },
    { id: "h", kind: "question", status: "no_access", x: 0, y: 4, width: 6, height: 5 },
  ],
};
const mine: Dashboard = { ...sales, id: "d2", name: "Mine", folder_id: personalFolder, cards: [] };
const conflict = () =>
  Response.json({ error: { code: "version_conflict", message: "Someone else changed it." } }, { status: 409 });

function open(path: string, more: Record<string, Handler> = {}, folder_id = topFolder, role = "editor") {
  const question = testQuestion({ folder_id });
  const server = serve({
    "GET /api/account": () => Response.json({ ...ada, email: "ada@example.com", role }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
    "GET /api/questions": () =>
      Response.json({
        questions: [
          { ...question, visualization_type: "table" },
          { ...question, id: "q2", name: "Returns", visualization_type: "table" },
        ],
      }),
    "GET /api/questions/q1": () => Response.json(question),
    "GET /api/questions/q2": () => Response.json({ ...question, id: "q2", name: "Returns" }),
    "GET /api/questions/q1/alerts": () =>
      Response.json({ alerts: [], refusal: null, channels: [], may_include_value: true }),
    "GET /api/dashboards": () => Response.json({ dashboards: [sales, mine] }),
    "GET /api/dashboards/d1": () => Response.json(sales),
    "GET /api/dashboards/d2": () => Response.json(mine),
    "PUT /api/dashboards/d1": () => Response.json({ ...sales, version: 5 }),
    "PUT /api/dashboards/d2": () => Response.json({ ...mine, version: 5 }),
    "POST /api/questions/q1/run": () => ndjson([sourceLine(3), columnsLine(["n", "integer"]), ["12"], lastLine]),
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, router };
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const begin = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Add to dashboard" }));
  return within(await screen.findByRole("dialog", { name: "Add to a dashboard" }));
};
const choose = async (name: string) => {
  fireEvent.click(await screen.findByRole("radio", { name: new RegExp(`^${name}`) }));
};

beforeEach(() => {
  clearDrafts();
});

it("puts a question at the end of a dashboard, and leaves the rest as it is", async () => {
  let isFirst = true;
  const { sent, router } = open("/questions/q1", {
    "PUT /api/dashboards/d1": () => {
      const answer = isFirst ? conflict() : Response.json(sales); // Somebody else saved it in that moment.
      isFirst = false;
      return answer;
    },
  });
  const dialog = await begin();
  await choose("Sales");
  fireEvent.click(dialog.getByRole("button", { name: "Add" }));
  expect((await dialog.findByText(/is on the dashboard/)).textContent).toBe("Orders is on the dashboard Sales now.");
  const [, last] = sent("PUT /api/dashboards/d1") as [unknown, DashboardInput];
  expect(last).toEqual({
    name: "Sales",
    description: "What we sell",
    refresh_seconds: 60,
    hide_events: false,
    version: 4,
    cards: [
      { id: "t", title: "Note", body: "Paid orders", format: "plain", x: 0, y: 0, width: 6, height: 4 },
      // What this person does not see stays too.
      { id: "h", x: 0, y: 4, width: 6, height: 5 },
      { kind: "question", question_id: "q1", title: "", x: 6, y: 4, width: 6, height: 5 },
    ],
  });
  fireEvent.click(dialog.getByRole("link", { name: "Open the dashboard" }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/dashboards/d1");
  });
});

it("makes a new dashboard for it, where the question is", async () => {
  const { sent } = open(
    "/questions/q1",
    { "POST /api/dashboards": () => Response.json({ ...mine, id: "d3", name: "Weekly" }, { status: 201 }) },
    personalFolder,
  );
  const dialog = await begin();
  await choose("New dashboard");
  fireEvent.click(dialog.getByRole("button", { name: "Add" }));
  expect(dialog.getByText("Give the new dashboard a name.")).toBeDefined();
  fireEvent.change(dialog.getByLabelText("Name of the new dashboard"), { target: { value: " Weekly " } });
  fireEvent.click(dialog.getByRole("button", { name: "Add" }));
  await dialog.findByText(/is on the dashboard/);
  expect(sent("POST /api/dashboards")).toMatchObject([
    { name: "Weekly", folder_id: personalFolder, cards: [{ question_id: "q1" }] },
  ]);
});

it("asks before others can see a private question", async () => {
  const { sent } = open(
    "/questions/q1",
    { "POST /api/library/move": () => new Response(null, { status: 204 }) },
    personalFolder,
  );
  const dialog = await begin();
  await choose("Sales");
  fireEvent.click(dialog.getByRole("button", { name: "Add" }));
  expect(await dialog.findByText(/is in your personal folder, and others can see this dashboard/)).toBeDefined();
  expect(sent("PUT /api/dashboards/d1")).toEqual([]);
  fireEvent.click(dialog.getByRole("button", { name: "Share and add it" }));
  await dialog.findByText(/is on the dashboard/);
  expect(sent("POST /api/library/move")).toEqual([{ items: [{ kind: "question", id: "q1" }], folder_id: topFolder }]);
  expect(sent("PUT /api/dashboards/d1")).toHaveLength(1);
});

it("is not offered to viewers", async () => {
  open(
    "/questions/q1",
    { "GET /api/questions/q1": () => Response.json({ ...testQuestion({ access: "view" }), sql: undefined }) },
    topFolder,
    "viewer",
  );
  await screen.findByRole("grid");
  expect(screen.queryByRole("button", { name: "Add to dashboard" })).toBeNull();
});

it("adds several questions at once, beside each other in the order of the choice", async () => {
  const { sent } = open("/dashboards/d2/edit");
  fireEvent.click(await screen.findByRole("button", { name: "Add question" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Add questions" }));
  fireEvent.click(await dialog.findByRole("checkbox", { name: /^Returns/ }));
  fireEvent.click(dialog.getByRole("checkbox", { name: /^Orders/ }));
  fireEvent.click(dialog.getByRole("button", { name: "Add 2 questions" }));
  await screen.findByRole("region", { name: "Returns" });
  expect(screen.queryByRole("dialog", { name: "Add questions" })).toBeNull();
  press("Save");
  await waitFor(() => {
    expect(sent("PUT /api/dashboards/d2")).toHaveLength(1);
  });
  expect((sent("PUT /api/dashboards/d2")[0] as DashboardInput).cards).toMatchObject([
    { question_id: "q2", x: 0, y: 0 },
    { question_id: "q1", x: 6, y: 0 },
  ]);
});
