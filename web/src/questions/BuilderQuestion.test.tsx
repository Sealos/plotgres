import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { AccessLevel, Question } from "../api/types";
import type { SentDefinition } from "../builder/definition";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { BuilderQuestion } from "./BuilderQuestion";

const operators = [
  { operator: "equals", operands: "one", parameter_types: ["text"] },
  { operator: "contains", operands: "one", parameter_types: ["text"] },
  { operator: "in", operands: "many" },
  { operator: "is_empty", operands: "none" },
];
const types = {
  1: { operators: [{ operator: "equals", operands: "one", parameter_types: ["number"] }], aggregates: [{ aggregate: "count" }, { aggregate: "sum", window_functions: ["running_total"] }], sortable: true },
  2: { operators, aggregates: [{ aggregate: "count" }], sortable: true },
  3: { operators: [{ operator: "in", operands: "many" }], aggregates: [{ aggregate: "count" }], sortable: true },
};
const catalog = {
  loaded_at: "1",
  schemas: [{
    name: "public",
    tables: [
      {
        name: "orders", kind: "table", primary_key: ["id"],
        columns: [["id", "integer", 1], ["city", "text", 2], ["state", "state", 3], ["place", "text", 2]].map(([name, type, type_oid], index) => ({ name, type, type_oid, position: index + 1 })),
      },
      { name: "customers", kind: "table", columns: [] },
    ],
  }],
  types: { 1: { category: "number" }, 2: { category: "text" }, 3: { category: "enum", values: ["new", "paid"] } },
};
const compile = "POST /api/connections/c1/builder/compile";
const run = "POST /api/connections/c1/builder/run";
const works = (changes: object = {}) =>
  Response.json({ problems: [], warnings: [], columns: ["n"], sql: "SELECT n", ...changes });
const wrong = (part: string, message: string) => works({ problems: [{ part, message }], columns: [], sql: null });
const definitionOf = (body: unknown) => (body as { definition: SentDefinition }).definition;

let server: ReturnType<typeof serve>;
beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  server = serve({
    "GET /api/connections/c1/schema": () => Response.json(catalog),
    "POST /api/connections/c1/builder/choices": () => Response.json({ joins: [], multiplying_joins: [], types, json_types: {}, rows: [{ aggregate: "count", window_functions: [] }] }),
    [compile]: () => works(),
    [run]: () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
  });
});
afterEach(() => { vi.unstubAllGlobals(); });

function open(question?: Question, access: AccessLevel = "explore") {
  const connections = [{ id: "c1", name: "Shop", access }];
  const element = <BuilderQuestion connections={connections} {...(question === undefined ? {} : { question })} onCreated={vi.fn()} />;
  const router = createMemoryRouter([{ path: "*", element }], { initialEntries: ["/questions/x"] });
  render(
    <ToastProvider>
      <SessionContext value={testSession()}><RouterProvider router={router} /></SessionContext>
    </ToastProvider>,
  );
  return router;
}

const built = (changes: Partial<SentDefinition> = {}) =>
  testQuestion({
    kind: "builder",
    access: "explore",
    definition: { source: { alias: "orders", schema: "public", table: "orders" }, columns: [{ aggregate: "count" }], ...changes },
  });
const press = (name: string | RegExp) => { fireEvent.click(screen.getByRole("button", { name })); };
/** The answer and what the server says about the definition. */
async function settled() {
  await screen.findByText(/^1 row in/);
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(1); });
}
async function pick(button: string, option: RegExp) {
  await waitFor(() => { expect(server.sent("POST /api/connections/c1/builder/choices")).not.toEqual([]); });
  press(button);
  fireEvent.click(await screen.findByRole("option", { name: option }));
}
const ran = () => server.sent(run).map(definitionOf);

it("shows the rows of a table as soon as it is chosen, with the keyboard", async () => {
  open();
  const search = await screen.findByRole("combobox", { name: "Search tables" });
  expect(document.activeElement).toBe(search);
  fireEvent.change(search, { target: { value: "ORD" } });
  expect(within(screen.getByRole("listbox")).getAllByRole("option")).toHaveLength(1);
  fireEvent.keyDown(search, { key: "Enter" });
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Add a filter" }));
  expect(await screen.findByText("1 row in 0.01 s")).toBeDefined();
  expect(ran()).toEqual([expect.objectContaining({ source: { alias: "orders", schema: "public", table: "orders" }, row_limit: 1000 })]);
});

it("shows the answer of a saved question at once, and once", async () => {
  open(built());
  expect(await screen.findByText("1 row in 0.01 s")).toBeDefined();
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(1); });
  expect(await screen.findByText("Number of rows")).toBeDefined();
  expect(ran()).toHaveLength(1);
  expect(screen.queryByText("Not saved")).toBeNull();
});

it("waits for a value before it asks, and then follows what is chosen", async () => {
  server.routes[compile] = (body) =>
    definitionOf(body).filters?.[0]?.operands?.length === 0 ? wrong("filters[0].operands", "The filter needs at least one value.") : works();
  open(built());
  await settled();
  await pick("Add a filter", /^state/);
  // Nothing is wrong yet: the person has just begun.
  expect(await screen.findByText("Enter a value to apply this filter.")).toBeDefined();
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(2); });
  expect(screen.queryByText(/needs at least one value/)).toBeNull();
  expect(ran()).toHaveLength(1);
  expect(screen.getByText("Rows of an earlier query")).toBeDefined();

  const paid = screen.getByRole("checkbox", { name: "paid" });
  fireEvent.click(paid);
  await waitFor(() => { expect(ran()).toHaveLength(2); });
  expect(ran()[1]?.filters).toMatchObject([{ column: "state", operator: "in", operands: ["paid"] }]);
});

it("shows a problem at the part it is about, and does not ask", async () => {
  server.routes[compile] = () => wrong("columns[0].column", 'The column "orders.gone" does not exist.');
  let refuse: (response: Response) => void = () => undefined;
  server.routes[run] = () => new Promise((resolve) => { refuse = resolve; });
  open(built({ columns: [{ alias: "orders", column: "gone", aggregate: "sum" }] }));
  server.routes["POST /api/connections/c1/schema/refresh"] = () => Response.json({ ...catalog, loaded_at: "2" });
  const problem = await screen.findByText('The column "orders.gone" does not exist.', { selector: "li p" });
  refuse(Response.json({ error: { code: "invalid_definition", message: "It does not work." } }, { status: 422 }));
  // The answer told that the database changed, so the tables are read again.
  await waitFor(() => { expect(server.sent("POST /api/connections/c1/schema/refresh")).toHaveLength(1); });
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(2); });
  expect(within(problem.closest("li") ?? document.body).getByText("Sum of gone")).toBeDefined();
  press(/^Sum of gone/);
  fireEvent.change(screen.getByLabelText("Use another column"), { target: { value: "id" } });
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(3); });
  // Another try is still possible.
  expect(screen.getByLabelText("Use another column")).toBeDefined();
  expect(definitionOf(server.sent(compile)[2]).columns?.[0]).toMatchObject({ column: "id", aggregate: "sum" });
  expect(ran()).toHaveLength(1);
});

it("keeps the condition, the value and the parameter of a filter whose column is replaced", async () => {
  open(testQuestion({
    ...built({ filters: [
      { alias: "orders", column: "town", operator: "equals", operands: ["Rome"] },
      { alias: "orders", column: "town", operator: "equals", parameter: "town" },
    ] }),
    parameters: [{ name: "town", label: "Town", type: "text", default_value: "Rome", required: false }],
  }));
  await settled();
  for (const name of [/^town is Rome/, /^town is \(asks for Town\)/]) {
    press(name);
    fireEvent.change(screen.getByLabelText("Use another column"), { target: { value: "place" } });
  }
  await waitFor(() => { expect(ran().at(-1)?.filters).toMatchObject([
    { column: "place", operator: "equals", operands: ["Rome"] },
    { column: "place", operator: "equals", parameter: "town" },
  ]); });
});

it("says that a join repeats rows also while something else is wrong, and nothing while it does not know", async () => {
  const join = { alias: "customers", schema: "public", table: "customers", type: "left", left_alias: "orders", left_columns: ["id"], right_columns: ["id"] } as const;
  server.routes[compile] = () => wrong("filters[0].operands", "The filter needs one value.");
  let answer: (response: Response) => void = () => undefined;
  server.routes["POST /api/connections/c1/builder/choices"] = () => new Promise((resolve) => { answer = resolve; });
  open(built({ joins: [join], filters: [{ alias: "orders", column: "city", operator: "equals" }] }));
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(1); });
  expect(screen.queryByText(/one for each row|Several rows/)).toBeNull();
  answer(Response.json({ joins: [], multiplying_joins: [0], types, json_types: {}, rows: [] }));
  expect(await screen.findByText(/Several rows can match each row of orders/)).toBeDefined();
});

it("does not ask with the first letter of a required value", async () => {
  open(testQuestion({
    ...built({ filters: [{ alias: "orders", column: "city", operator: "equals", parameter: "city" }] }),
    parameters: [{ name: "city", label: "City", type: "text", default_value: null, required: true }],
  }));
  const field = await screen.findByLabelText("City");
  await waitFor(() => { expect(server.sent(compile)).toHaveLength(1); });
  fireEvent.change(field, { target: { value: "R" } });
  fireEvent.change(field, { target: { value: "Rome" } });
  expect(ran()).toEqual([]);
  press("Run");
  await waitFor(() => { expect(server.sent(run)).toMatchObject([{ values: { city: "Rome" } }]); });
});

it("tells when it does not know what can be added, and tries again", async () => {
  const { "POST /api/connections/c1/builder/choices": works = () => Response.json({}) } = server.routes;
  server.routes["POST /api/connections/c1/builder/choices"] = () => Response.json({ error: { code: "busy", message: "Too busy." } }, { status: 503 });
  open(built());
  expect(await screen.findByText(/Too busy/)).toBeDefined();
  press("Add a group");
  expect(await screen.findByText("What can be added is not known yet.")).toBeDefined();
  server.routes["POST /api/connections/c1/builder/choices"] = works;
  press("Try again");
  expect(await screen.findByRole("option", { name: /^city/ })).toBeDefined();
});

it("keeps the focus where a control goes away or moves", async () => {
  open(built({ columns: [{ aggregate: "count" }, { alias: "orders", column: "id", aggregate: "sum" }], row_limit: 5 }));
  await settled();
  press(/^Sum of id/);
  const up = screen.getByRole("button", { name: "Move up" });
  up.focus();
  fireEvent.click(up);
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Move up" }));
  const limit = screen.getByRole("button", { name: "Remove the limit" });
  limit.focus();
  fireEvent.click(limit);
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Add an order" }));
});

it("keeps what is open while the panel is hidden", async () => {
  open(built());
  await settled();
  press(/^Number of rows/);
  expect(screen.getByLabelText("Heading (optional)")).toBeDefined();
  press("Hide the question");
  expect(screen.queryByLabelText("Heading (optional)")).toBeNull();
  press("Show the question");
  expect(screen.getByLabelText("Heading (optional)")).toBeDefined();
});

it("saves and runs with a value that is still being typed", async () => {
  open(built({ filters: [{ alias: "orders", column: "city", operator: "in", operands: ["Rome"] }] }));
  await settled();
  press(/^city is any of Rome/);
  const field = screen.getByLabelText("Values");
  fireEvent.change(field, { target: { value: "Oslo" } });
  fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
  await waitFor(() => { expect(ran()[1]?.filters).toMatchObject([{ operands: ["Rome", "Oslo"] }]); });
});

it("does not take an answer about an earlier definition for one about this", async () => {
  const waiting: ((response: Response) => void)[] = [];
  open(built());
  await settled();
  server.routes[compile] = () => new Promise((resolve) => { waiting.push(resolve); });
  await pick("Add a group", /^city/);
  await waitFor(() => { expect(waiting).toHaveLength(1); });
  await pick("Add a group", /^state/);
  await waitFor(() => { expect(waiting).toHaveLength(2); });
  await act(async () => {
    waiting[0]?.(works());
    await Promise.resolve();
  });
  expect(ran()).toHaveLength(1);
  waiting[1]?.(works());
  await waitFor(() => { expect(ran()).toHaveLength(2); });
  expect(ran()[1]?.columns?.map(({ column }) => column)).toEqual(["city", "state", ""]);
});

it("waits for Run after a slow answer", async () => {
  server.routes[run] = () => ndjson([columnsLine(["n", "integer"]), ["1"], { ...lastLine, duration_ms: 9000 }]);
  open(built());
  await settled();
  await pick("Add a group", /^city/);
  expect(await screen.findByText(/changes wait until you press Run/)).toBeDefined();
  expect(ran()).toHaveLength(1);
  press("Run");
  await waitFor(() => { expect(ran()).toHaveLength(2); });
});

it("asks for a value with the present one as its default", async () => {
  open(built({ filters: [{ alias: "orders", column: "city", operator: "equals", operands: ["Rome"] }] }));
  await screen.findByText("1 row in 0.01 s");
  press(/^city is Rome/);
  fireEvent.click(await screen.findByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => { expect(ran()).toHaveLength(2); });
  expect(server.sent(run)[1]).toMatchObject({
    definition: { filters: [{ parameter: "city", operands: [] }] },
    parameters: [{ name: "city", type: "text", default_value: "Rome", required: false }],
    values: { city: "Rome" },
  });
  fireEvent.click(screen.getByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => { expect(ran()).toHaveLength(3); });
  expect(server.sent(run)[2]).toMatchObject({ definition: { filters: [{ parameter: "", operands: ["Rome"] }] }, parameters: [] });
});

it("offers to continue in SQL only to people who may write it, as another question", async () => {
  open(built());
  fireEvent.click(await screen.findByRole("tab", { name: "SQL" }));
  expect(await screen.findByText("SELECT n")).toBeDefined();
  expect(screen.queryByRole("button", { name: "Continue in SQL" })).toBeNull();
});

it("keeps the question when it continues in SQL", async () => {
  const router = open(built(), "sql");
  fireEvent.click(await screen.findByRole("tab", { name: "SQL" }));
  fireEvent.click(await screen.findByRole("button", { name: "Continue in SQL" }));
  await waitFor(() => { expect(router.state.location.pathname).toBe("/questions/new"); });
  const name = new URLSearchParams(router.state.location.search).get("draft") ?? "";
  expect(JSON.parse(sessionStorage.getItem(`plotgres.draft.u1.${name}`) ?? "")).toMatchObject({ kind: "sql", sql: "SELECT n", name: "Orders (SQL)" });
  expect(server.sent("PUT /api/questions/q1")).toEqual([]);
});

it("saves with Ctrl+S, and tells what the server refuses", async () => {
  server.routes["PUT /api/questions/q1"] = () =>
    Response.json({ error: { code: "invalid_definition", message: "Filter 1: The value must be a date." } }, { status: 422 });
  open(built());
  await settled();
  await pick("Add a group", /^city/);
  await waitFor(() => { expect(screen.getByText("Not saved")).toBeDefined(); });
  fireEvent.keyDown(screen.getByRole("button", { name: "Add a group" }), { key: "s", ctrlKey: true });
  expect(await screen.findAllByText(/The question was not saved. Filter 1: The value must be a date./)).not.toHaveLength(0);
  expect(server.sent("PUT /api/questions/q1")).toMatchObject([{ kind: "builder", version: 3, definition: { columns: [{ column: "city" }, { aggregate: "count" }] } }]);
});
