import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Card, CardClick, Dashboard, DashboardFilter, DashboardInput, Question } from "../api/types";
import { type EditedCard, toDashboardInput } from "../dashboards/cards";
import { noClick, withFilterNamed } from "../dashboards/clicks";
import { fitAll } from "../dashboards/filters";
import { tableVisualization } from "../questions/visualization";
import { routes as pages } from "../routes";
import { clearDrafts, draftNames, readDraft } from "../session/drafts";
import type { BuilderDraft } from "../questions/draft";
import { lastLine, ndjson, sourceLine, testClient, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";

const definition = {
  source: { alias: "orders", schema: "public", table: "orders" },
  columns: [{ alias: "orders", column: "land" }, { aggregate: "count" as const }],
  filters: [{ alias: "orders", column: "state", operator: "equals" as const, parameter: "state" }],
};
const parameters = [{ name: "state", label: "State", type: "text" as const, default_value: "paid", required: false }];
const bars = {
  ...tableVisualization,
  type: "bar" as const,
  x_column: "land",
  series: [{ column: "count", label: "", color: null }],
};
const built = testQuestion({
  kind: "builder",
  access: "explore",
  name: "Orders by land",
  parameters,
  visualization: bars,
});
delete built.sql;
const written = testQuestion({ name: "Orders in SQL", parameters, visualization: bars });
const filters: readonly DashboardFilter[] = [
  { id: "f1", name: "land", label: "Country", type: "text", default_value: null, locked: false },
  { id: "f2", name: "status", label: "State", type: "text", default_value: "open", locked: false },
];
const columns = {
  columns: [
    { name: "land", type: "text" },
    { name: "count", type: "bigint" },
  ],
};
const answer = () =>
  ndjson([sourceLine(3), columns, ["IT", "5"], [null, "3"], ["", "1"], { ...lastLine, row_count: 3 }]);
const run = "POST /api/dashboards/d1/cards/a/run";
const steps = "POST /api/connections/c1/builder/steps";

function start(
  question: Question,
  click: CardClick | undefined,
  {
    more = {},
    path = "/dashboards/d1",
    role = "editor",
  }: { more?: Record<string, Handler>; path?: string; role?: string } = {},
) {
  const card: Card = {
    id: "a",
    x: 0,
    y: 0,
    width: 6,
    height: 6,
    kind: "question",
    status: "ready",
    title: "",
    question,
    mappings: [
      { parameter: "state", filter: "status" },
      { parameter: "land", filter: "land" },
    ],
    ...(click === undefined ? {} : { click }),
  };
  const dashboard: Dashboard = {
    id: "d1",
    name: "Sales",
    description: "",
    refresh_seconds: null,
    version: 1,
    created_by: { id: "u1", name: "Ada" },
    folder_id: "f",
    owner: { id: "u1", name: "Ada" },
    tags: [],
    updated_at: "2026-01-31T12:00:00Z",
    filters,
    cards: [card],
  };
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "explore" }] }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/questions/q1": () =>
      Response.json({ ...question, ...(question.kind === "builder" ? { definition } : {}) }),
    "GET /api/dashboards": () => Response.json({ dashboards: [dashboard] }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    [run]: answer,
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, router, dashboard };
}

const card = (name: string) => screen.findByRole("region", { name });
/** The value of a line in the list of bars, or the cell of a table: nothing has a size here, so a chart shows its table. */
async function cell(name: string, text: string) {
  const region = await card(name);
  const toggle = await within(region).findByRole("button", { name: "Show as table" });
  fireEvent.click(toggle);
  const found = await within(region).findByRole("gridcell", { name: text });
  return found;
}
const click = (element: Element) => {
  fireEvent.mouseDown(element);
  fireEvent.click(element);
};

beforeEach(() => {
  clearDrafts();
  // Without a layout, a table has no cells.
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(900);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(600);
  for (const [size, value] of [
    ["clientWidth", 900],
    ["clientHeight", 600],
    ["scrollWidth", 9000],
    ["scrollHeight", 9000],
  ] as const) {
    vi.spyOn(Element.prototype, size, "get").mockReturnValue(value);
  }
});

describe("a card of a question made without SQL", () => {
  const offered = () =>
    Response.json({
      steps: [
        {
          kind: "split",
          split_by: "sales_channel",
          column: -1,
          definition: {
            ...definition,
            columns: [{ alias: "orders", column: "sales_channel" }, { aggregate: "count" }],
            filters: [...definition.filters, { alias: "orders", column: "land", operator: "equals", operands: ["IT"] }],
            sorts: [{ column: 1, descending: true }],
          },
        },
        { kind: "only", column: 0, definition },
      ],
    });

  it("offers the rows and the next steps, and opens a question that is not saved", async () => {
    const { sent, router } = start(built, undefined, { more: { [steps]: offered }, path: "/dashboards/d1?status=new" });
    const italy = await cell("Orders by land", "IT");
    // Pressing a cell only selects it, as in every table. The button beside it goes on.
    click(italy);
    expect(sent(steps)).toEqual([]);
    fireEvent.focus(italy);
    fireEvent.click(screen.getByRole("button", { name: "Drill down" }));
    const menu = await screen.findByRole("menu", { name: "Drill down into IT", hidden: true });
    fireEvent.click(await within(menu).findByRole("menuitem", { name: "Split by sales channel", hidden: true }));
    expect(sent(steps)).toMatchObject([
      { values: { state: "new" }, behind: { groups: [{ column: 0, values: ["IT"] }] } },
    ]);
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/questions/build");
    });
    const [name = ""] = draftNames("u1");
    const draft = readDraft("u1", name) as BuilderDraft;
    // The events are those of the dashboard, until it is saved in a folder. It is not saved there on its own.
    expect([draft.eventsFrom, draft.folderId]).toEqual(["f", undefined]);
    // The value that the filter had is what the new question starts with.
    expect(draft.declarations).toMatchObject([{ name: "state", defaultValue: "new" }]);
    expect(draft.definition?.filters.map(({ column, operands, parameter }) => [column, operands, parameter])).toEqual([
      ["state", [], "state"],
      ["land", ["IT"], ""],
    ]);
    expect(draft.chart).toMatchObject({ type: "bar", x: "sales_channel", series: [{ column: "count" }] });
  });

  it("asks for the rows with the values that the card had, and tells NULL from an empty text", async () => {
    const behind = "POST /api/connections/c1/builder/run";
    const { sent } = start(
      built,
      { kind: "rows", works: true },
      { more: { [behind]: () => ndjson([{ columns: [{ name: "id", type: "integer" }] }, ["41"], lastLine]) } },
    );
    click(await cell("Orders by land", "no value"));
    const dialog = await screen.findByRole("dialog", { name: /^The rows behind no land/ });
    expect(await within(dialog).findByRole("gridcell", { name: "41" })).toBeDefined();
    fireEvent.click(within(dialog).getAllByRole("button", { name: "Close" })[0] ?? dialog);
    click(await screen.findByRole("gridcell", { name: "empty text" }));
    await waitFor(() => {
      expect(sent(behind)).toHaveLength(2);
    });
    expect(sent(behind).map((body) => (body as { behind: unknown }).behind)).toEqual([
      { groups: [{ column: 0, empty: true }] },
      { groups: [{ column: 0, values: [""] }] },
    ]);
    expect(sent(behind)[0]).toMatchObject({ values: { state: "open" } });
  });

  it("says that the rows are those of now if the number was stored", async () => {
    start(
      built,
      { kind: "rows", works: true },
      {
        more: {
          [run]: () =>
            ndjson([
              { ...sourceLine(3), stored: { at: "2026-01-31T07:00:00Z", old: false } },
              columns,
              ["IT", "5"],
              ["DE", "3"],
              { ...lastLine, row_count: 2 },
            ]),
          "POST /api/connections/c1/builder/run": () =>
            ndjson([{ columns: [{ name: "id", type: "integer" }] }, ["41"], lastLine]),
        },
      },
    );
    click(await cell("Orders by land", "IT"));
    expect((await screen.findByText(/These rows are those of now/)).textContent).toMatch(
      /^The number is from .*\. These rows/,
    );
  });

  it("says when nobody knows what belongs to a value", async () => {
    start(built, undefined, {
      more: { "GET /api/questions/q1": () => Response.json({ ...built, definition, version: 9 }) },
    });
    fireEvent.focus(await cell("Orders by land", "IT"));
    fireEvent.click(screen.getByRole("button", { name: "Drill down" }));
    expect(await screen.findByText("The question changed since this result. Refresh it and try again.")).toBeDefined();
  });

  it("offers nothing to somebody who may not explore, and nothing where an editor said so", async () => {
    start({ ...built, access: "view" }, undefined, { role: "viewer" });
    fireEvent.focus(await cell("Orders by land", "IT"));
    expect(screen.queryByRole("button", { name: "Drill down" })).toBeNull();
  });
});

describe("what an editor chose", () => {
  const filter: CardClick = {
    kind: "filter",
    works: true,
    values: [{ column: "land", filter: "land", filter_id: "f1", name: "land", type: "text" }],
  };

  it("filters the dashboard, and the same again takes the filter out", async () => {
    const { sent, router } = start(written, filter, { path: "/dashboards/d1?status=new" });
    const italy = await cell("Orders in SQL", "IT");
    click(italy);
    await waitFor(() => {
      expect(router.state.location.search).toBe("?status=new&land=IT");
    });
    await waitFor(() => {
      expect(sent(run)).toHaveLength(2);
    });
    expect(sent(run)[1]).toMatchObject({ filters: { land: "IT", status: "new" } });
    click(await screen.findByRole("gridcell", { name: "IT" }));
    await waitFor(() => {
      expect(router.state.location.search).toBe("?status=new");
    });
    await act(() => router.navigate(-1)); // Back takes back one click.
    expect(router.state.location.search).toBe("?status=new&land=IT");
  });

  it("does nothing with a value for which a filter cannot look, and says so", async () => {
    const { router } = start(written, filter);
    click(await cell("Orders in SQL", "no value"));
    expect(await screen.findByText("land has no value here, and a filter cannot look for that.")).toBeDefined();
    expect(router.state.location.search).toBe("");
  });

  it("follows Enter, and leaves dragging over cells alone", async () => {
    const { router } = start(written, filter);
    const italy = await cell("Orders in SQL", "IT");
    fireEvent.mouseDown(italy);
    fireEvent.click(await screen.findByRole("gridcell", { name: "5" }));
    expect(router.state.location.search).toBe("");
    fireEvent.focus(italy);
    fireEvent.keyDown(italy, { key: "Enter" });
    await waitFor(() => {
      expect(router.state.location.search).toBe("?land=IT");
    });
  });

  it.each([
    [
      {
        kind: "dashboard",
        dashboard_id: "d2",
        target_name: "Lands",
        values: [{ column: "land", filter_id: "x", name: "country", type: "text" }],
      },
      "/dashboards/d2?country=IT",
    ],
    [
      {
        kind: "question",
        question_id: "q2",
        target_name: "One land",
        values: [{ column: "land", parameter: "l", name: "l", type: "text" }],
      },
      "/questions/q2?l=IT",
    ],
  ] satisfies [CardClick, string][])("opens %o", async (target, address) => {
    const { router } = start(written, { ...target, works: true });
    click(await cell("Orders in SQL", "IT"));
    await waitFor(() => {
      expect(router.state.location.pathname + router.state.location.search).toBe(address);
    });
  });

  it("does nothing without all that it needs", async () => {
    const { router } = start(written, { ...filter, works: false });
    click(await cell("Orders in SQL", "IT"));
    expect(router.state.location.search).toBe("");
  });

  it("is chosen in the editor, and sent only if somebody chose it", async () => {
    const save = "PUT /api/dashboards/d1";
    const { sent, dashboard } = start(written, undefined, {
      path: "/dashboards/d1/edit",
      more: { [save]: () => Response.json({ ...dashboard, version: 2 }) },
    });
    fireEvent.click(await screen.findByRole("menuitem", { name: "What a click does", hidden: true }));
    const dialog = await screen.findByRole("dialog", { name: "What a click on Orders in SQL does" });
    expect(within(dialog).getByText(/^This question is written in SQL. Plotgres does not guess/)).toBeDefined();
    expect(within(dialog).queryByRole("option", { name: "Show the rows behind it" })).toBeNull();
    fireEvent.change(within(dialog).getByLabelText("A click on a bar, a point or a cell"), {
      target: { value: "filter" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Apply" }));
    expect(within(dialog).getByText("Choose at least one filter, or let a click do something else.")).toBeDefined();
    await within(dialog).findAllByRole("option", { name: "land" });
    fireEvent.change(within(dialog).getByLabelText("Filter Country"), { target: { value: "land" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => {
      expect(sent(save)).toHaveLength(1);
    });
    expect((sent(save)[0] as DashboardInput).cards).toMatchObject([
      { id: "a", click: { kind: "filter", values: [{ column: "land", filter: "land" }] } },
    ]);
  });
});

describe("a target that is in the archive or gone", () => {
  const archived: CardClick = {
    kind: "dashboard",
    dashboard_id: "d2",
    target_name: "Old one",
    archived: true,
    values: [{ column: "land", filter_id: "x" }],
  };
  const open = async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "What a click does", hidden: true }));
    return screen.findByRole("dialog", { name: "What a click on Orders in SQL does" });
  };

  it("is named, and can be applied as it is", async () => {
    start(written, archived, { path: "/dashboards/d1/edit" });
    const dialog = await open();
    expect(within(dialog).getByText(/^This dashboard is in the archive/)).toBeDefined();
    expect(within(dialog).getByRole("button", { name: "Dashboard: Old one" })).toBeDefined();
    expect(within(dialog).queryByText(/you cannot see/)).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Apply" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: /^What a click/ })).toBeNull();
    });
  });

  it("says nothing more of one that is hidden, and can be applied as it is", async () => {
    start(written, { kind: "question", hidden: true }, { path: "/dashboards/d1/edit" });
    const dialog = await open();
    expect(within(dialog).getByText(/^It leads to something that you cannot see/)).toBeDefined();
    fireEvent.click(within(dialog).getByRole("button", { name: "Apply" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: /^What a click/ })).toBeNull();
    });
  });

  it("does not keep a new dashboard from being saved", async () => {
    const { routes } = serve({
      "GET /api/dashboards/here": () => Response.json({ folder_id: "f", owner: { id: "u2" }, filters: [{ id: "x" }] }),
      "GET /api/dashboards/private": () =>
        Response.json({ folder_id: "personal", owner: { id: "u2" }, filters: [{ id: "x" }] }),
      "GET /api/questions/asked": () =>
        Response.json({ folder_id: "f", owner: { id: "u2" }, parameters: [{ name: "other" }] }),
    });
    const card = (title: string, click: CardClick): EditedCard => ({
      key: title,
      kind: "question",
      status: "ready",
      title,
      place: { x: 0, y: 0, width: 1, height: 1 },
      click: { ...click, works: true },
    });
    const to = (id: string): CardClick => ({
      kind: "dashboard",
      dashboard_id: id,
      values: [{ column: "a", filter_id: "x" }],
    });
    const cards: EditedCard[] = [
      card("Here", to("here")),
      card("Deleted", to("gone")),
      card("Private", to("private")),
      card("Changed", { kind: "question", question_id: "asked", values: [{ column: "a", parameter: "land" }] }),
      { ...card("Hidden", noClick), click: { kind: "question", hidden: true } },
    ];
    const { cards: fitting, note } = await fitAll(testClient(), cards, [], "u1");
    expect(fitting.map(({ newClick }) => newClick?.kind)).toEqual([undefined, "steps", "steps", "steps", "steps"]);
    expect(note).toBe(
      " A click does what every click does to begin with, because it led to something that is gone or not yours to see: Deleted, Private, Changed, Hidden.",
    );
    // Nobody knows whether it is gone if the server does not answer.
    routes["GET /api/dashboards/here"] = () => new Response("Bad gateway", { status: 502 });
    await expect(fitAll(testClient(), cards, [], "u1")).rejects.toThrow();
  });
});

describe("a filter that gets another name or goes", () => {
  const card = (click: CardClick): EditedCard => ({
    key: "a",
    id: "a",
    kind: "question",
    status: "ready",
    place: { x: 0, y: 0, width: 1, height: 1 },
    click,
  });
  const sentOf = (edited: EditedCard): CardClick | undefined => {
    const [sent] = toDashboardInput({ name: "", description: "", refresh_seconds: null, tags: [] }, [edited], 1).cards;
    return sent !== undefined && "click" in sent ? sent.click : undefined;
  };
  const known = { column: "a", filter: "land", filter_id: "f1" };

  it("sends nothing for a new name, which the server follows itself", () => {
    const renamed = withFilterNamed(card({ kind: "filter", values: [known] }), "land", "country");
    expect([sentOf(renamed), renamed.click?.values?.[0]?.filter]).toEqual([undefined, "country"]);
    expect(sentOf(withFilterNamed(renamed, "country", undefined))).toEqual({ kind: "steps", values: [] });
  });

  it("never sends what this person cannot see", () => {
    const half = card({ kind: "filter", values: [known, { column: "b" }] });
    expect(sentOf(withFilterNamed(half, "land", "country"))).toBeUndefined();
    expect(sentOf(withFilterNamed(half, "land", undefined))).toBeUndefined();
  });
});
