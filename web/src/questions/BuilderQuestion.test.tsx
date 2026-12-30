import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { AccessLevel, Question } from "../api/types";
import { topFolder } from "../app/folders";
import type { Choices } from "../builder/choices";
import type { SentDefinition } from "../builder/definition";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { BuilderQuestion } from "./BuilderQuestion";
import { toBuilderDraft } from "./draft";
import { plainColumn } from "./tableColumns";
import type { QuestionEditorProps } from "./useQuestionDraft";
import { tableVisualization } from "./visualization";

const operators = [
  { operator: "equals", operands: "one", parameter_types: ["text"] },
  { operator: "contains", operands: "one", parameter_types: ["text"] },
  { operator: "in", operands: "many", parameter_types: ["text"], several: true },
  { operator: "is_empty", operands: "none" },
];
const types = {
  1: {
    operators: [
      { operator: "equals", operands: "one", parameter_types: ["number"] },
      { operator: "less", operands: "one", parameter_types: ["number"] },
    ],
    aggregates: [{ aggregate: "count" }, { aggregate: "sum", window_functions: ["running_total"] }],
    sortable: true,
  },
  2: { operators, aggregates: [{ aggregate: "count" }], sortable: true },
  3: { operators: [{ operator: "in", operands: "many" }], aggregates: [{ aggregate: "count" }], sortable: true },
  5: {
    operators: [
      { operator: "in_period", operands: "one", parameter_types: ["period"] },
      { operator: "equals", operands: "one", parameter_types: ["date"] },
    ],
    aggregates: [{ aggregate: "count" }],
    sortable: true,
  },
  4: { operators: [{ operator: "is_empty", operands: "none" }], aggregates: [{ aggregate: "count" }], json_path: true },
};
const jsonTypes = {
  text: { operators, aggregates: [{ aggregate: "count" }, { aggregate: "minimum" }], sortable: true },
  number: {
    operators: [],
    aggregates: [{ aggregate: "count" }, { aggregate: "sum" }, { aggregate: "minimum", window_functions: ["change"] }],
    sortable: true,
  },
};
const catalog = {
  loaded_at: "1",
  schemas: [
    {
      name: "public",
      tables: [
        {
          name: "orders",
          kind: "table",
          primary_key: ["id"],
          columns: [
            ["id", "integer", 1],
            ["city", "text", 2],
            ["state", "state", 3],
            ["place", "text", 2],
            ["details", "jsonb", 4],
            ["at", "date", 5],
          ].map(([name, type, type_oid], index) => ({ name, type, type_oid, position: index + 1 })),
        },
        { name: "customers", kind: "table", columns: [] },
      ],
    },
  ],
  types: {
    1: { category: "number" },
    2: { category: "text" },
    3: { category: "enum", values: ["new", "paid"] },
    4: { category: "jsonb" },
    5: { category: "date" },
  },
};
const chooses = (changes: Partial<Choices> = {}) =>
  Response.json({
    joins: [],
    multiplying_joins: [],
    types,
    json_types: jsonTypes,
    rows: [{ aggregate: "count", window_functions: [] }],
    ...changes,
  });
const choose = "POST /api/connections/c1/builder/choices";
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
    "POST /api/connections/c1/builder/choices": () => chooses(),
    [compile]: () => works(),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
    [run]: () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function open(question?: Question, access: AccessLevel = "explore", props: Partial<QuestionEditorProps> = {}) {
  const connections = [{ id: "c1", name: "Shop", access }];
  const element = (
    <BuilderQuestion
      connections={connections}
      {...(question === undefined ? {} : { question })}
      onCreated={vi.fn()}
      {...props}
    />
  );
  const router = createMemoryRouter([{ path: "*", element }], { initialEntries: ["/questions/x"] });
  const { unmount } = render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <RouterProvider router={router} />
      </SessionContext>
    </ToastProvider>,
  );
  return Object.assign(router, { unmount });
}

const built = (changes: Partial<SentDefinition> = {}) =>
  testQuestion({
    kind: "builder",
    access: "explore",
    definition: {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ aggregate: "count" }],
      ...changes,
    },
  });
const press = (name: string | RegExp) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
/** The answer and what the server says about the definition. */
async function settled() {
  await screen.findByText(/^1 row in/);
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(1);
  });
}
async function pick(button: string, option: RegExp) {
  await waitFor(() => {
    expect(server.sent("POST /api/connections/c1/builder/choices")).not.toEqual([]);
  });
  press(button);
  fireEvent.click(await screen.findByRole("option", { name: option }));
}
const ran = () => server.sent(run).map(definitionOf);
/** What a toast says, not its announcement. */
const toast = (text: RegExp | string) => screen.findByText(text, { selector: "div:not(.visually-hidden) > p" });

it("joins a lookup table, and keeps only what is in one", async () => {
  const lists = [
    {
      name: "vip",
      table: {
        name: "vip",
        kind: "view" as const,
        columns: [{ name: "town", position: 1, type: "text", type_oid: 25 }],
      },
      types: { 25: { category: "text" as const } },
    },
  ];
  server.routes[choose] = () => chooses({ lists });
  open(built());
  await settled();
  await pick("Add a filter", /^city/);
  fireEvent.change(await screen.findByLabelText("Condition"), { target: { value: "list in" } });
  expect(screen.getByLabelText<HTMLSelectElement>("List").value).toBe("vip");
  expect(screen.getByLabelText<HTMLSelectElement>("Column of the list").value).toBe("town");
  await waitFor(() => {
    expect(ran().at(-1)?.filters).toMatchObject([{ column: "city", operator: "in", list: "vip", list_column: "town" }]);
  });
  expect(screen.getByRole("button", { name: /^city is in the list vip \(town\)/ })).toBeDefined();
  await pick("Add a table", /^vip.*lookup table/);
  fireEvent.change(await screen.findByLabelText("Where orders"), { target: { value: "city" } });
  fireEvent.change(screen.getByLabelText("is the same as vip"), { target: { value: "town" } });
  await waitFor(() => {
    expect(ran().at(-1)?.joins).toEqual([
      {
        alias: "vip",
        schema: "",
        table: "",
        list: "vip",
        type: "left",
        left_alias: "orders",
        left_columns: ["city"],
        right_columns: ["town"],
      },
    ]);
  });

  press(/^orders\.city is in the list vip/);
  fireEvent.change(await screen.findByLabelText("Condition"), { target: { value: "contains" } });
  expect(screen.queryByLabelText("List")).toBeNull();
});

it("shows the rows of a table as soon as it is chosen, with the keyboard", async () => {
  open();
  const search = await screen.findByRole("combobox", { name: "Search tables" });
  await waitFor(() => {
    expect(document.activeElement).toBe(search);
  });
  fireEvent.change(search, { target: { value: "ORD" } });
  expect(within(screen.getByRole("listbox")).getAllByRole("option")).toHaveLength(1);
  fireEvent.keyDown(search, { key: "Enter" });
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Add a filter" }));
  expect(await screen.findByText("1 row in 0.01 s")).toBeDefined();
  expect(ran()).toEqual([
    expect.objectContaining({
      source: { alias: "orders", schema: "public", table: "orders", question_id: "" },
      row_limit: 1000,
    }),
  ]);
});

it("shows the answer of a saved question at once, and once", async () => {
  open(built());
  expect(await screen.findByText("1 row in 0.01 s")).toBeDefined();
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(1);
  });
  expect(await screen.findByText("Number of rows")).toBeDefined();
  expect(ran()).toHaveLength(1);
  expect(screen.queryByText("Not saved")).toBeNull();
});

it("leaves out a filter without a value, and then follows what is chosen", async () => {
  open(built());
  await settled();
  await pick("Add a filter", /^state/);
  // The rows are those of the question without it, and say so themselves.
  expect(await screen.findByText("Not applied: enter a value.")).toBeDefined();
  expect(screen.getByRole("note").textContent).toContain(
    "Not applied: the filter on state, which needs a value. These rows are not filtered by it.",
  );
  expect(screen.queryByText("Rows of an earlier query")).toBeNull();
  // Everything else goes on.
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(ran()[1]).toMatchObject({ filters: [], columns: [{ column: "city" }, { aggregate: "count" }] });
  expect(definitionOf(server.sent(compile).at(-1)).filters).toEqual([]);
  press("Run");
  await waitFor(() => {
    expect(ran()).toHaveLength(3);
  });

  // It is not saved without a word.
  press("Save");
  expect(
    await toast("Enter a value for the filter on state, or remove it. Then you can save the question."),
  ).toBeDefined();
  expect(server.sent("PUT /api/questions/q1")).toEqual([]);
  const paid = screen.getByRole("checkbox", { name: "paid" });
  expect(document.activeElement).toBe(screen.getByRole("checkbox", { name: "new" }));
  fireEvent.click(paid);
  await waitFor(() => {
    expect(ran()).toHaveLength(4);
  });
  expect(ran()[3]?.filters).toMatchObject([{ column: "state", operator: "in", operands: ["paid"] }]);
  expect(screen.queryByText(/Not applied/)).toBeNull();
});

it("offers the values of a check like those of an enum, and asks no database for them", async () => {
  const [schema] = catalog.schemas;
  const [orders, customers] = schema?.tables ?? [];
  server.routes["GET /api/connections/c1/schema"] = () =>
    Response.json({
      ...catalog,
      schemas: [
        {
          ...schema,
          tables: [
            {
              ...orders,
              columns: orders?.columns.map((column) =>
                column.name === "place" ? { ...column, allowed: ["shop", "market", ""] } : column,
              ),
            },
            customers,
          ],
        },
      ],
    });
  server.routes["POST /api/choices"] = () => Response.json({ choices: [], selected: [], more: false });
  open(built());
  await settled();
  await pick("Add a filter", /^place/);
  fireEvent.click(await screen.findByRole("checkbox", { name: "market" }));
  await waitFor(() => {
    expect(ran()[1]?.filters).toMatchObject([{ column: "place", operator: "in", operands: ["market"] }]);
  });
  fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "equals" } });
  expect(
    within(screen.getByLabelText("Value"))
      .getAllByRole("option")
      .map(({ textContent }) => textContent),
  ).toEqual(["shop", "market"]);
  // The empty text is a value only in a list.
  fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "in" } });
  fireEvent.click(screen.getByRole("checkbox", { name: "market" }));
  fireEvent.click(screen.getByRole("checkbox", { name: "(empty)" }));
  expect(await screen.findByRole("button", { name: /^place is any of \(empty\)/ })).toBeDefined();
  fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "equals" } });
  expect(await screen.findByText("Not applied: enter a value.")).toBeDefined();
  // A part of a value can be anything.
  fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "contains" } });
  expect(screen.getByLabelText("Value").tagName).toBe("INPUT");
  expect(server.sent("POST /api/choices")).toEqual([]);
});

/** Without a layout, the table shows no cells. */
function layout() {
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
}

it("sorts in the database what was sorted on the screen, only if somebody wants it", async () => {
  layout();
  server.routes[compile] = () => works({ columns: ["city", "count"] });
  server.routes[run] = () =>
    ndjson([
      columnsLine(["city", "text"], ["count", "bigint"]),
      ["Rome", "1"],
      ["Bari", "2"],
      { ...lastLine, row_count: 2, truncated: true },
    ]);
  open(built({ columns: [{ alias: "orders", column: "city" }, { aggregate: "count" }], sorts: [{ column: 0 }] }));
  fireEvent.click(await screen.findByRole("columnheader", { name: /^count/ }));
  expect(screen.queryByText("Not saved")).toBeNull();
  expect(ran()).toHaveLength(1);
  press("Sort all rows in the database");
  expect(ran()).toHaveLength(1);
  expect(screen.getByText(/the database can choose others than those that you see now/)).toBeDefined();
  press("Sort in the question");
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(ran()[1]?.sorts).toEqual([
    { column: 1, descending: false },
    { column: 0, descending: false },
  ]);
  expect(screen.getByText("Not saved")).toBeDefined();
});

it("does not offer to sort the question by what has no order there", async () => {
  server.routes[compile] = () => works({ columns: ["details", "city"] });
  server.routes[run] = () =>
    ndjson([
      columnsLine(["details", "jsonb"], ["city", "text"]),
      ["{}", "1"],
      ["[]", "2"],
      { ...lastLine, row_count: 2 },
    ]);
  layout();
  open(
    built({
      columns: [
        { alias: "orders", column: "details" },
        { alias: "orders", column: "city" },
      ],
    }),
  );
  fireEvent.click(await screen.findByRole("columnheader", { name: /^city/ }));
  expect(await screen.findByRole("button", { name: "Keep this order in the question" })).toBeDefined();
  fireEvent.click(screen.getByRole("columnheader", { name: /^details/ }));
  expect(screen.queryByRole("button", { name: "Keep this order in the question" })).toBeNull();
});

const inRome = { filters: [{ alias: "orders", column: "city", operator: "equals" as const, operands: ["Rome"] }] };

it("keeps the rows while the value of their filter is typed again", async () => {
  open(built({ filters: [{ ...inRome.filters[0], operator: "contains" }] }), "sql");
  await settled();
  press(/^city contains Rome/);
  const field = screen.getByLabelText("Value");
  fireEvent.change(field, { target: { value: "" } });
  press("Hide the question"); // Also without the panel.
  expect((await screen.findByRole("note")).textContent).toContain(
    "Not applied: the filter on city, which needs a value. These rows are from before.",
  );
  expect(screen.getByText("Rows of an earlier query")).toBeDefined();
  await waitFor(() => {
    expect(server.sent(compile).length).toBeGreaterThan(1);
  });
  await act(
    () =>
      new Promise((resolve) => {
        setTimeout(resolve, 50);
      }),
  );
  expect(ran()).toHaveLength(1);
  // Nothing without the filter leaves the page.
  press("Export as CSV");
  expect(
    await toast("Enter a value for the filter on city, or remove it. Then you can export the rows."),
  ).toBeDefined();
  fireEvent.click(screen.getByRole("tab", { name: "SQL" }));
  fireEvent.click(await screen.findByRole("button", { name: "Continue in SQL" }));
  expect(
    await toast("Enter a value for the filter on city, or remove it. Then you can continue in SQL."),
  ).toBeDefined();
  expect(server.sent("POST /api/connections/c1/builder/export")).toEqual([]);

  fireEvent.change(await screen.findByLabelText("Value"), { target: { value: "Oslo" } });
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(ran()[1]?.filters).toMatchObject([{ operands: ["Oslo"] }]);
  expect(screen.queryByRole("note")).toBeNull();
  // Whoever asks for the rows without it gets them, and reads what they are.
  fireEvent.change(screen.getByLabelText("Value"), { target: { value: "" } });
  press("Run");
  await waitFor(() => {
    expect(ran()).toHaveLength(3);
  });
  expect(ran()[2]?.filters).toEqual([]);
  expect((await screen.findByRole("note")).textContent).toContain("These rows are not filtered by it.");
});

it("keeps the rows while a list or a period has no value, and names them", async () => {
  server.routes["POST /api/choices"] = () =>
    Response.json({ choices: [{ value: "Oslo", label: "Oslo" }], selected: [], more: false });
  open(
    built({
      filters: [
        { ...inRome.filters[0], operator: "in" },
        { alias: "orders", column: "at", operator: "in_period", operands: ["last-7-days"] },
      ],
    }),
  );
  await settled();
  press(/^city is any of Rome/);
  press("Values: Rome");
  press("Clear the value");
  expect((await screen.findByRole("note")).textContent).toContain(
    "Not applied: the filter on city, which needs a value. These rows are from before.",
  );
  press(/^at is within last 7 days/);
  fireEvent.change(screen.getAllByLabelText("Condition").at(-1) ?? document.body, { target: { value: "equals" } });
  await waitFor(() => {
    expect(screen.getByRole("note").textContent).toContain(
      "the filter on city, which needs a value, and the filter on at, which needs a value.",
    );
  });
  expect(ran()).toHaveLength(1);
  press("Export as CSV");
  expect(await toast(/^Enter a value for the filter on city, or remove it/)).toBeDefined();
});

it("shows other rows when a filter is removed while another one waits", async () => {
  open(built(inRome));
  await settled();
  await pick("Add a filter", /^state/);
  expect((await screen.findByRole("note")).textContent).toContain("These rows are not filtered by it.");
  press(/^Remove city is Rome/);
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(ran()[1]?.filters).toEqual([]);
  expect(screen.getByRole("note").textContent).toContain("These rows are not filtered by it.");
});

it("keeps the list of columns open after the settings of one were closed", async () => {
  open(
    built({
      columns: [
        { alias: "orders", column: "id" },
        { alias: "orders", column: "city" },
      ],
    }),
  );
  await settled();
  const list = () => screen.getByText("2 columns").closest("details");
  expect(list()?.open).toBe(false);
  fireEvent.click(screen.getByText("2 columns"));
  await waitFor(() => {
    expect(list()?.open).toBe(true);
  });
  press(/^city$/);
  await screen.findByLabelText(/^Heading/);
  press(/^city$/);
  expect(screen.queryByLabelText(/^Heading/)).toBeNull();
  expect(list()?.open).toBe(true);
  fireEvent.click(screen.getByText("2 columns"));
  await waitFor(() => {
    expect(list()?.open).toBe(false);
  });
});

it("names what keeps a question from running, and leads to it", async () => {
  server.routes[compile] = (body) =>
    works(
      definitionOf(body).filters?.length === 1
        ? {
            problems: [{ part: "filters[0].operands[0]", message: "The value must be a number." }],
            columns: [],
            sql: null,
          }
        : {},
    );
  open(built({ filters: [{ alias: "orders", column: "id", operator: "equals", operands: ["1"] }] }));
  await screen.findByText(/^1 row in/);
  await pick("Add a filter", /^state/); // It waits, so the server knows of one filter only.
  // The first one is at the second place now.
  press(/^Remove id is 1/);
  await pick("Add a filter", /^id/);
  fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "less" } });
  fireEvent.change(screen.getByLabelText("Value"), { target: { value: "x" } });
  const problem = await screen.findByText("The value must be a number.", { selector: "li p" });
  expect(problem.closest("li")?.textContent).toContain("id is less than x");
  press(/^id is less than x/); // It closes.
  expect(screen.queryByLabelText("Value")).toBeNull();
  press("Run");
  expect(await toast("The question does not work yet. The filter on id: the value must be a number.")).toBeDefined();
  await waitFor(() => {
    expect(document.activeElement).toBe(screen.getByLabelText("Value"));
  });
});

it("says in place of an answer what is wrong, and goes there", async () => {
  sessionStorage.clear();
  server.routes[compile] = () => wrong("columns[0].aggregate", "The calculation does not fit the type of the column.");
  open(undefined);
  const search = await screen.findByRole("combobox", { name: "Search tables" });
  fireEvent.change(search, { target: { value: "ORD" } });
  fireEvent.keyDown(search, { key: "Enter" });
  expect(await screen.findByText(/^“id”: the calculation does not fit/)).toBeDefined();
  press("Go to it");
  await waitFor(() => {
    expect(screen.getByRole("group", { name: /^Settings of id/ }).contains(document.activeElement)).toBe(true);
  });
});

it("shows a problem at the part it is about, and does not ask", async () => {
  server.routes[compile] = () => wrong("columns[0].column", 'The column "orders.gone" does not exist.');
  let refuse: (response: Response) => void = () => undefined;
  server.routes[run] = () =>
    new Promise((resolve) => {
      refuse = resolve;
    });
  open(built({ columns: [{ alias: "orders", column: "gone", aggregate: "sum" }] }));
  server.routes["POST /api/connections/c1/schema/refresh"] = () => Response.json({ ...catalog, loaded_at: "2" });
  const problem = await screen.findByText('The column "orders.gone" does not exist.', { selector: "li p" });
  refuse(Response.json({ error: { code: "invalid_definition", message: "It does not work." } }, { status: 422 }));
  // The answer told that the database changed, so the tables are read again.
  await waitFor(() => {
    expect(server.sent("POST /api/connections/c1/schema/refresh")).toHaveLength(1);
  });
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(2);
  });
  expect(within(problem.closest("li") ?? document.body).getByText("Sum of gone")).toBeDefined();
  press(/^Sum of gone/);
  fireEvent.change(screen.getByLabelText("Use another column"), { target: { value: "id" } });
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(3);
  });
  // Another try is still possible.
  expect(screen.getByLabelText("Use another column")).toBeDefined();
  expect(definitionOf(server.sent(compile)[2]).columns?.[0]).toMatchObject({ column: "id", aggregate: "sum" });
  expect(ran()).toHaveLength(1);
});

it("keeps the condition, the value and the parameter of a filter whose column is replaced", async () => {
  open(
    testQuestion({
      ...built({
        filters: [
          { alias: "orders", column: "town", operator: "equals", operands: ["Rome"] },
          { alias: "orders", column: "town", operator: "equals", parameter: "town" },
        ],
      }),
      parameters: [{ name: "town", label: "Town", type: "text", default_value: "Rome", required: false }],
    }),
  );
  await settled();
  for (const name of [/^town is Rome/, /^town is \(asks for Town\)/]) {
    press(name);
    fireEvent.change(screen.getByLabelText("Use another column"), { target: { value: "place" } });
  }
  await waitFor(() => {
    expect(ran().at(-1)?.filters).toMatchObject([
      { column: "place", operator: "equals", operands: ["Rome"] },
      { column: "place", operator: "equals", parameter: "town" },
    ]);
  });
});

it("says that a join repeats rows also while something else is wrong, and nothing while it does not know", async () => {
  const join = {
    alias: "customers",
    schema: "public",
    table: "customers",
    type: "left",
    left_alias: "orders",
    left_columns: ["id"],
    right_columns: ["id"],
  } as const;
  server.routes[compile] = () =>
    wrong("filters[0].operands[0]", "The value must be valid text without null characters.");
  let answer: (response: Response) => void = () => undefined;
  server.routes["POST /api/connections/c1/builder/choices"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  open(built({ joins: [join], filters: [{ alias: "orders", column: "city", operator: "equals", operands: ["x"] }] }));
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(1);
  });
  expect(screen.queryByText(/one for each row|Several rows/)).toBeNull();
  answer(Response.json({ joins: [], multiplying_joins: [0], types, json_types: {}, rows: [] }));
  expect(await screen.findByText(/Several rows can match each row of orders/)).toBeDefined();
});

it("does not ask with the first letter of a required value", async () => {
  open(
    testQuestion({
      ...built({ filters: [{ alias: "orders", column: "city", operator: "equals", parameter: "city" }] }),
      parameters: [{ name: "city", label: "City", type: "text", default_value: null, required: true }],
    }),
  );
  const field = await screen.findByLabelText("City");
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(1);
  });
  fireEvent.change(field, { target: { value: "R" } });
  fireEvent.change(field, { target: { value: "Rome" } });
  expect(ran()).toEqual([]);
  press("Run");
  await waitFor(() => {
    expect(server.sent(run)).toMatchObject([{ values: { city: "Rome" } }]);
  });
});

it("tells when it does not know what can be added, and tries again", async () => {
  const { "POST /api/connections/c1/builder/choices": works = () => Response.json({}) } = server.routes;
  server.routes["POST /api/connections/c1/builder/choices"] = () =>
    Response.json({ error: { code: "busy", message: "Too busy." } }, { status: 503 });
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
  const limit = screen.getByRole("button", { name: "Remove the row limit" });
  limit.focus();
  fireEvent.click(limit);
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Add sort rule" }));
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
  press("Values: Rome");
  const field = await screen.findByRole("combobox", { name: /for Values$/ });
  fireEvent.change(field, { target: { value: "Oslo" } });
  fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
  await waitFor(() => {
    expect(ran()[1]?.filters).toMatchObject([{ operands: ["Rome", "Oslo"] }]);
  });
});

it("filters by a period, and asks for it", async () => {
  open(built());
  await settled();
  await pick("Add a filter", /^at/);
  expect(await screen.findByText("Not applied: enter a period.")).toBeDefined();
  press("Period: No value");
  press("Last 7 days");
  await waitFor(() => {
    expect(ran().at(-1)?.filters).toMatchObject([{ column: "at", operator: "in_period", operands: ["last-7-days"] }]);
  });
  expect(screen.getByRole("button", { name: /^at is within last 7 days/ })).toBeDefined();
  fireEvent.click(screen.getByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => {
    expect(ran().at(-1)?.filters).toMatchObject([{ operator: "in_period", parameter: "at" }]);
  });
  expect(server.sent(run).at(-1)).toMatchObject({
    parameters: [{ name: "at", type: "period", default_value: "last-7-days" }],
    values: { at: "last-7-days" },
  });
});

it("asks for several values of a column", async () => {
  server.routes["POST /api/choices"] = () =>
    Response.json({
      choices: [
        { value: "Oslo", label: "Oslo" },
        { value: "Rome", label: "Rome" },
      ],
      selected: [],
      more: false,
    });
  open(built({ filters: [{ alias: "orders", column: "city", operator: "in", operands: ["Rome"] }] }));
  await settled();
  press(/^city is any of Rome/);
  press("Values: Rome");
  fireEvent.click(await screen.findByRole("option", { name: "Oslo" }));
  press("Done");
  await waitFor(() => {
    expect(ran().at(-1)?.filters).toMatchObject([{ operands: ["Rome", "Oslo"] }]);
  });
  expect(server.sent("POST /api/choices")[0]).toMatchObject({
    parameters: [{ choices: { from: "column", connection_id: "c1", table: "orders", value_column: "city" } }],
  });
  fireEvent.click(screen.getByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => {
    expect(server.sent(run).at(-1)).toMatchObject({
      parameters: [{ name: "city", multiple: true, default_values: ["Rome", "Oslo"] }],
      values: { city: ["Rome", "Oslo"] },
    });
  });
  // Another condition with one value cannot take a list, so the first default stays as a value.
  fireEvent.change(screen.getByLabelText("Condition"), { target: { value: "equals" } });
  await waitFor(() => {
    expect(ran().at(-1)?.filters).toMatchObject([{ operator: "equals", operands: ["Rome"] }]);
  });
});

it("does not take an answer about an earlier definition for one about this", async () => {
  const waiting: ((response: Response) => void)[] = [];
  open(built());
  await settled();
  server.routes[compile] = () =>
    new Promise((resolve) => {
      waiting.push(resolve);
    });
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(waiting).toHaveLength(1);
  });
  await pick("Add a group", /^state/);
  await waitFor(() => {
    expect(waiting).toHaveLength(2);
  });
  await act(async () => {
    waiting[0]?.(works());
    await Promise.resolve();
  });
  expect(ran()).toHaveLength(1);
  waiting[1]?.(works());
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(ran()[1]?.columns?.map(({ column }) => column)).toEqual(["city", "state", ""]);
});

it("waits for Run after a slow answer", async () => {
  server.routes[run] = () => ndjson([columnsLine(["n", "integer"]), ["1"], { ...lastLine, duration_ms: 9000 }]);
  open(built());
  await settled();
  await pick("Add a group", /^city/);
  expect(await screen.findByText(/changes do not run until you press Run/)).toBeDefined();
  expect(ran()).toHaveLength(1);
  press("Run");
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
});

it("asks for a value with the present one as its default", async () => {
  open(built({ filters: [{ alias: "orders", column: "city", operator: "equals", operands: ["Rome"] }] }));
  await screen.findByText("1 row in 0.01 s");
  press(/^city is Rome/);
  fireEvent.click(await screen.findByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(server.sent(run)[1]).toMatchObject({
    definition: { filters: [{ parameter: "city", operands: [] }] },
    parameters: [{ name: "city", type: "text", default_value: "Rome", required: false }],
    values: { city: "Rome" },
  });
  fireEvent.click(screen.getByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => {
    expect(ran()).toHaveLength(3);
  });
  expect(server.sent(run)[2]).toMatchObject({
    definition: { filters: [{ parameter: "", operands: ["Rome"] }] },
    parameters: [],
  });
});

it("offers to continue in SQL only to people who may write it, as another question", async () => {
  open(built());
  fireEvent.click(await screen.findByRole("tab", { name: "SQL" }));
  expect((await screen.findByRole("group", { name: "SQL" })).textContent).toBe("SELECT n");
  expect(screen.getByText("SELECT").dataset.kind).toBe("keyword");
  expect(screen.queryByRole("button", { name: "Continue in SQL" })).toBeNull();
});

it("keeps the question when it continues in SQL", async () => {
  const router = open(built(), "sql");
  fireEvent.click(await screen.findByRole("tab", { name: "SQL" }));
  fireEvent.click(await screen.findByRole("button", { name: "Continue in SQL" }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/questions/new");
  });
  const name = new URLSearchParams(router.state.location.search).get("draft") ?? "";
  expect(JSON.parse(sessionStorage.getItem(`plotgres.draft.u1.${name}`) ?? "")).toMatchObject({
    kind: "sql",
    sql: "SELECT n",
    name: "Orders (SQL)",
  });
  expect(server.sent("PUT /api/questions/q1")).toEqual([]);
});

it("saves with Ctrl+S, and tells what the server refuses", async () => {
  server.routes["PUT /api/questions/q1"] = () =>
    Response.json(
      { error: { code: "invalid_definition", message: "Filter 1: The value must be a date." } },
      { status: 422 },
    );
  open(built());
  await settled();
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(screen.getByText("Not saved")).toBeDefined();
  });
  fireEvent.keyDown(screen.getByRole("button", { name: "Add a group" }), { key: "s", ctrlKey: true });
  expect(
    await screen.findAllByText(/The question was not saved. Filter 1: The value must be a date./),
  ).not.toHaveLength(0);
  expect(server.sent("PUT /api/questions/q1")).toMatchObject([
    { kind: "builder", version: 3, definition: { columns: [{ column: "city" }, { aggregate: "count" }] } },
  ]);
});

it("does not ask another connection than the one that unsaved work was made on, also after a reload", async () => {
  const props = {
    connections: [
      { id: "c1", name: "Shop", access: "explore" as const },
      { id: "c2", name: "Staging", access: "explore" as const },
    ],
    connectionId: "c1",
  };
  const made = toBuilderDraft(
    built({ filters: [{ alias: "orders", column: "city", operator: "equals", operands: ["Rome"] }] }),
  );
  sessionStorage.setItem(
    "plotgres.draft.u1.build",
    JSON.stringify({ ...made, version: undefined, connectionId: "c2" }),
  );
  server.routes[compile] = () => works({ warnings: [{ part: "columns[0]", message: "Now it is known to work." }] });
  for (let visit = 0; visit < 2; visit++) {
    const { unmount } = open(undefined, "explore", props);
    expect(
      await toast(
        "Your unsaved changes are back. They were made on another connection, so nothing runs until you press Run.",
      ),
    ).toBeDefined();
    await screen.findByText("Now it is known to work.", { selector: "li p" });
    expect(screen.getByText("Press Run to see the result.")).toBeDefined();
    expect(ran()).toEqual([]);
    if (visit === 0) {
      unmount();
    }
  }
  press("Run");
  await waitFor(() => {
    expect(ran()).toHaveLength(1);
  });
  // From here on the answer follows again.
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
});

it("asks at once with unsaved work of the same connection", async () => {
  sessionStorage.setItem("plotgres.draft.u1.build", JSON.stringify({ ...toBuilderDraft(built()), version: undefined }));
  open(undefined, "explore", { connectionId: "c1" });
  expect(await toast("Your unsaved changes are back.")).toBeDefined();
  await waitFor(() => {
    expect(ran()).toHaveLength(1);
  });
});

const chartOf = (column: string) => ({
  ...tableVisualization,
  type: "bar" as const,
  x_column: "city",
  series: [{ column, label: "", color: null }],
});
const byCity = {
  columns: [
    { alias: "orders", column: "city" },
    { aggregate: "count", label: "Sales" },
  ],
} as const;

const never = () => new Promise<Response>(() => undefined);
const put = "PUT /api/questions/q1";
const charted = () => ({ ...built(byCity), visualization: chartOf("Sales") });
const rename = (heading: string) => {
  const field = screen.getByLabelText("Heading (optional)");
  fireEvent.change(field, { target: { value: heading } });
  return field;
};
const more = async (item: string) => {
  press("More for this question");
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
};

it("saves what is on the screen in the moment when somebody saves, also while it is being checked", async () => {
  server.routes[compile] = never;
  let answer: (response: Response) => void = () => undefined;
  server.routes[put] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  // The heading changes before anything is known about the question.
  open(charted());
  fireEvent.click(await screen.findByRole("button", { name: /^Number of rows/ }));
  fireEvent.keyDown(rename("Orders"), { key: "s", ctrlKey: true });
  await waitFor(() => {
    expect(server.sent(put)).toHaveLength(1);
  });
  fireEvent.keyDown(rename("Orders of today"), { key: "s", ctrlKey: true });
  expect(await toast(/An earlier save is still running/)).toBeDefined();
  const saved = {
    definition: {
      columns: [
        { alias: "orders", column: "city" },
        { aggregate: "count" as const, label: "Orders" },
      ],
    },
    visualization: chartOf("Orders"),
  };
  expect(server.sent(put)).toMatchObject([saved]);
  answer(Response.json({ ...charted(), ...built(saved.definition), visualization: saved.visualization, version: 4 }));
  expect(await toast(/was saved/)).toBeDefined();
  // What came after it is still there, and not saved.
  expect(screen.getByText("Not saved")).toBeDefined();
  press("Save");
  await waitFor(() => {
    expect(server.sent(put)).toHaveLength(2);
  });
  expect(server.sent(put)[1]).toMatchObject({
    version: 4,
    definition: { columns: [{}, { label: "Orders of today" }] },
    visualization: chartOf("Orders of today"),
  });
});

it("saves nothing later because of an earlier key, after the changes were given up", async () => {
  open();
  fireEvent.keyDown(await screen.findByRole("combobox", { name: "Search tables" }), { key: "Enter" });
  await screen.findByText("1 row in 0.01 s");
  server.routes[compile] = never;
  await pick("Add a group", /^city/);
  fireEvent.keyDown(screen.getByRole("button", { name: "Add a group" }), { key: "s", ctrlKey: true });
  // It asks for a name at once.
  expect(await screen.findByRole("dialog", { name: "Save as a new question" })).toBeDefined();
  press("Cancel");
  await more("Start again");
  expect(await screen.findByRole("combobox", { name: "Search tables" })).toBeDefined();
  expect(screen.queryByText("Choose a table first.")).toBeNull();
});

it("saves a copy with the headings of the moment", async () => {
  server.routes["POST /api/questions"] = () => Response.json({ ...charted(), id: "q2" }, { status: 201 });
  open(charted());
  await settled();
  server.routes[compile] = never;
  press(/^Number of rows/);
  rename("Orders");
  await more("Save as a new question");
  fireEvent.click(await screen.findByRole("button", { name: "Save question" }));
  await waitFor(() => {
    expect(server.sent("POST /api/questions")).toMatchObject([
      { definition: { columns: [{}, { label: "Orders" }] }, visualization: chartOf("Orders") },
    ]);
  });
});

it("leaves it to the server whether a question can be saved that could not be checked here", async () => {
  server.routes[compile] = () => Response.json({ error: { code: "busy", message: "Too busy." } }, { status: 503 });
  server.routes[put] = () => Response.json({ ...charted(), name: "Other", version: 4 });
  open(charted());
  await screen.findByText(/The question could not be checked/);
  await more("Name and description");
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "Other" } });
  fireEvent.click(screen.getByRole("button", { name: "Save question" }));
  await waitFor(() => {
    expect(server.sent(put)).toMatchObject([{ name: "Other" }]);
  });
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
  await pick("Add a group", /^state/);
  press("Save");
  await waitFor(() => {
    expect(server.sent(put)).toHaveLength(2);
  });
});

it("goes on drawing the rows of an earlier query after a heading changed", async () => {
  server.routes[run] = () => ndjson([columnsLine(["city", "text"], ["Sales", "bigint"]), ["Rome", "1"], lastLine]);
  open(charted());
  await settled();
  server.routes[compile] = never;
  press(/^Number of rows/);
  rename("Orders");
  expect(await screen.findByText("Rows of an earlier query")).toBeDefined();
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: "Sales" }).checked).toBe(true);
  expect(screen.queryByRole("checkbox", { name: "Orders" })).toBeNull();
  // Also after another change.
  await pick("Add a group", /^state/);
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: "Sales" }).checked).toBe(true);
  // What is chosen for these rows is meant for the columns of now.
  fireEvent.click(screen.getByRole("radio", { name: "Line chart" }));
  press("Save");
  await waitFor(() => {
    expect(server.sent(put)).toMatchObject([{ visualization: { ...chartOf("Orders"), type: "line" } }]);
  });
});

it("groups by the same column after its heading changed", async () => {
  const byState = {
    columns: [
      { alias: "orders", column: "city" },
      { alias: "orders", column: "state" },
      { aggregate: "count", label: "Sales" },
    ],
  } as const;
  server.routes[run] = () =>
    ndjson([columnsLine(["city", "text"], ["state", "text"], ["Sales", "bigint"]), ["Rome", "new", "1"], lastLine]);
  open({ ...built(byState), visualization: { ...chartOf("Sales"), group_column: "state", combine: "sum" } });
  await settled();
  server.routes[compile] = never;
  press(/^state/);
  rename("Status");
  // These rows still have the name of before.
  expect(await screen.findByText("Rows of an earlier query")).toBeDefined();
  expect(screen.getByRole<HTMLSelectElement>("combobox", { name: "Group by" }).value).toBe("state");
  press("Save");
  await waitFor(() => {
    expect(server.sent(put)).toMatchObject([{ visualization: { group_column: "Status", combine: "sum" } }]);
  });
});

it("keeps the settings of a column of a box after its group with the same name became another one", async () => {
  layout();
  const boxes = [
    ["median_2", "text"],
    ["low", "numeric"],
    ["q1", "numeric"],
    ["median", "numeric"],
    ["q3", "numeric"],
    ["high", "numeric"],
    ["outliers", "numeric[]"],
    ["outlier_count", "bigint"],
    ["value_count", "bigint"],
  ] as const;
  server.routes[run] = () =>
    ndjson([
      columnsLine(...boxes.map(([name, type]): [string, string] => [name, type])),
      ["Rome", "1", "2", "3", "4", "5", "{}", "0", "9"],
      lastLine,
    ]);
  const question = built({
    columns: [{ alias: "orders", column: "city", label: "median" }],
    box: { alias: "orders", column: "id" },
  });
  open({
    ...question,
    visualization: { ...tableVisualization, columns: [{ ...plainColumn("median"), label: "Middle" }] },
  });
  await settled();
  const headers = () => screen.getAllByRole("columnheader").map(({ textContent }) => textContent);
  await waitFor(() => {
    expect(headers()[4]).toBe("Middlenumeric");
  });
  server.routes[compile] = never;
  const group = await screen.findByRole<HTMLSelectElement>("combobox", { name: "A box for each" });
  const state = await waitFor(() => within(group).getByRole<HTMLOptionElement>("option", { name: "state" }));
  fireEvent.change(group, { target: { value: state.value } });
  expect(await screen.findByText("Rows of an earlier query")).toBeDefined();
  expect(headers().slice(1, 5)).toEqual(["median_2text", "lownumeric", "q1numeric", "Middlenumeric"]);
  press("Save");
  await waitFor(() => {
    expect(server.sent(put)).toMatchObject([{ visualization: { columns: [{ column: "median", label: "Middle" }] } }]);
  });
});

const twoSums = {
  columns: [
    { alias: "orders", column: "city" },
    { aggregate: "count", label: "A" },
    { alias: "orders", column: "id", aggregate: "sum", label: "B" },
  ],
} as const;
/** A is drawn. Then it is called C, and B is called A. */
async function swapHeadings() {
  server.routes[run] = () =>
    ndjson([columnsLine(["city", "text"], ["A", "bigint"], ["B", "bigint"]), ["Rome", "1", "2"], lastLine]);
  open({ ...built(twoSums), visualization: chartOf("A") });
  await settled();
  server.routes[compile] = never;
  press(/^Number of rows/);
  rename("C");
  press(/^Sum of id/);
  rename("A");
}
const drawn = () => ["A", "B"].filter((name) => screen.getByRole<HTMLInputElement>("checkbox", { name }).checked);

it("draws the same column after the changes were given up", async () => {
  await swapHeadings();
  expect(drawn()).toEqual(["A"]);
  await more("Discard changes");
  await waitFor(() => {
    expect(screen.queryByText("Not saved")).toBeNull();
  });
  expect(drawn()).toEqual(["A"]);
});

it("draws the same column after the changes were undone by hand", async () => {
  await swapHeadings();
  rename("B");
  press(/^Number of rows/);
  rename("A");
  expect(screen.queryByText("Not saved")).toBeNull();
  expect(drawn()).toEqual(["A"]);
});

it("asks for another column after the only one that is drawn is gone and another got its heading", async () => {
  server.routes[run] = (body) => {
    const names = (definitionOf(body).columns ?? []).map(({ column, label }) => label ?? column ?? "");
    return ndjson([
      columnsLine(
        ...names.map((name): [string, string] => [
          name === "" ? "city" : name,
          name === "A" || name === "B" ? "bigint" : "text",
        ]),
      ),
      ["Rome", "1", "2"].slice(0, names.length),
      lastLine,
    ]);
  };
  open({ ...built(twoSums), visualization: chartOf("A") });
  await settled();
  press(/^Remove Number of rows/);
  press(/^Sum of id/);
  rename("A");
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toHaveLength(2);
  });
  expect(await screen.findByText("Choose at least one column with numbers to draw.")).toBeDefined();
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: "A" }).checked).toBe(false);
});

it("forgets the values of a question that was given up", async () => {
  open(undefined, "explore", { connectionId: "c1" });
  const ask = async () => {
    fireEvent.keyDown(await screen.findByRole("combobox", { name: "Search tables" }), { key: "Enter" });
    await screen.findByText("1 row in 0.01 s");
    await pick("Add a filter", /^city/);
    fireEvent.click(await screen.findByRole("checkbox", { name: "Ask for this value each time" }));
    return screen.findByRole<HTMLInputElement>("textbox", { name: /^city/ });
  };
  fireEvent.change(await ask(), { target: { value: "Rome" } });
  await more("Start again");
  expect((await ask()).value).toBe("");
});

it("offers what belongs together only if that is about the tables of now", async () => {
  const join = {
    alias: "customers",
    schema: "public",
    table: "customers",
    type: "left",
    left_alias: "orders",
    left_columns: ["id"],
    right_columns: ["id"],
  } as const;
  server.routes[choose] = () => chooses({ joins: [{ join, foreign_key: "fk", multiplies_rows: true }] });
  open(built());
  await settled();
  press("Add a table");
  const suggestion = await screen.findByRole("option", { name: /can be several for each row of orders/ });
  let answer: (response: Response) => void = () => undefined;
  server.routes[choose] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  fireEvent.click(suggestion);
  await waitFor(() => {
    expect(server.sent(choose)).toHaveLength(2);
  });
  press("Add a table");
  expect(await screen.findAllByRole("option", { name: /^customers/ })).toHaveLength(1);
  expect(screen.queryByRole("option", { name: /for each row of orders/ })).toBeNull();
  answer(chooses({ joins: [{ join: { ...join, alias: "customers_2" }, foreign_key: "fk", multiplies_rows: true }] }));
  expect(await screen.findByRole("option", { name: /for each row of orders/ })).toBeDefined();
});

it("lets a person confirm a join that is only a guess", async () => {
  const join = {
    alias: "customers",
    schema: "public",
    table: "customers",
    type: "left",
    left_alias: "orders",
    left_columns: ["id"],
    right_columns: ["id"],
  } as const;
  server.routes[choose] = () => chooses({ joins: [{ join, foreign_key: "", multiplies_rows: true }] });
  open(built());
  await settled();
  press("Add a table");
  expect(await screen.findByText("Could belong together")).toBeDefined();
  expect(screen.queryByText("Belongs together")).toBeNull();
  fireEvent.click(
    screen.getByRole("option", {
      name: /can be several for each row of orders, by the names orders\.id and id\. Check that they mean the same/,
    }),
  );
  // The columns are open, so that they can be read and corrected.
  expect(await screen.findByLabelText("is the same as customers")).toBeDefined();
});

it("offers to count each row once only where the key belongs to one row", async () => {
  const warned = () => works({ warnings: [{ part: "columns[0]", message: "Rows can count more than once." }] });
  server.routes[compile] = warned;
  const { unmount } = open(built());
  expect(await screen.findByRole("button", { name: "Count each row of orders once" })).toBeDefined();
  unmount();
  // Rows of a table that inherits from this one can have the same key.
  const [schema] = catalog.schemas;
  const inherited = {
    ...catalog,
    schemas: [{ ...schema, tables: schema?.tables.map((table) => ({ ...table, has_children: true })) }],
  };
  server.routes["GET /api/connections/c1/schema"] = () => Response.json(inherited);
  open(built());
  expect(await screen.findByText("Rows can count more than once.", { selector: "li p" })).toBeDefined();
  expect(screen.queryByRole("button", { name: /^Count each row/ })).toBeNull();
});

const inside = { alias: "orders", column: "details", json_path: ["size"], json_type: "number" } as const;
const keys = "POST /api/connections/c1/builder/json-keys";

it("takes away a comparison that another type does not have", async () => {
  server.routes[keys] = () => Response.json({ keys: [] });
  open(built({ columns: [{ ...inside, aggregate: "minimum", window_function: "change" }] }));
  await settled();
  press(/^Smallest of details › size, change/);
  fireEvent.change(screen.getByLabelText("Read it as"), { target: { value: "text" } });
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  expect(ran()[1]?.columns).toMatchObject([{ json_type: "text", aggregate: "minimum", window_function: "" }]);
});

it("goes further into JSON where something can be inside, also if no key is known there", async () => {
  server.routes[keys] = (body) =>
    Response.json({
      keys:
        (body as { path: string[] }).path.length > 0
          ? []
          : [
              { key: "lines", types: ["array"] },
              { key: "size", types: ["number", "null"] },
              { key: "meta", types: ["null"] },
            ],
    });
  open(built({ filters: [{ alias: "orders", column: "details", operator: "is_empty" }] }));
  await settled();
  press(/^details has no value/);
  fireEvent.click(await screen.findByRole("button", { name: "Choose a value inside" }));
  fireEvent.click(await screen.findByRole("option", { name: /^size/ }));
  await waitFor(() => {
    expect(server.sent(keys)).toHaveLength(2);
  });
  await screen.findByText("details › size", { selector: "p span" });
  expect(screen.queryByPlaceholderText("Name of the value")).toBeNull();
  press("Remove size");
  fireEvent.click(await screen.findByRole("button", { name: "Choose a value inside" }));
  fireEvent.click(await screen.findByRole("option", { name: /^meta/ }));
  expect(await screen.findByLabelText("Value inside")).toBeDefined();
  press("Remove meta");
  fireEvent.click(await screen.findByRole("button", { name: "Choose a value inside" }));
  fireEvent.click(await screen.findByRole("option", { name: /^lines/ }));
  const field = await screen.findByLabelText("Position in the list, from 0");
  fireEvent.change(field, { target: { value: "0" } });
  press("Use");
  expect(await screen.findByText("details › lines › 0", { selector: "p span" })).toBeDefined();
  // Nothing is known about this one, so it can have values inside too.
  fireEvent.change(await screen.findByLabelText("Value inside"), { target: { value: "sku" } });
  press("Use");
  fireEvent.change(screen.getByLabelText("Value"), { target: { value: "a" } });
  await waitFor(() => {
    expect(definitionOf(server.sent(compile).at(-1)).filters).toMatchObject([{ json_path: ["lines", "0", "sku"] }]);
  });
});

it("says how a value inside JSON will be read, and how many do not fit", async () => {
  const unfit = { number: 100, boolean: 100, date: 100, timestamp: 100 };
  server.routes[keys] = () =>
    Response.json({
      rows: 100,
      keys: [
        {
          key: "at",
          types: ["string"],
          rows: 100,
          read_as: "timestamp",
          values: 100,
          unfit: { ...unfit, date: 0, timestamp: 3 },
        },
        { key: "nearly", types: ["string"], rows: 100, read_as: "text", values: 100, unfit: { ...unfit, date: 40 } },
        {
          key: "price",
          types: ["number", "object"],
          rows: 50,
          read_as: "number",
          values: 50,
          unfit: { ...unfit, number: 1 },
        },
      ],
    });
  open(built({ filters: [{ alias: "orders", column: "details", operator: "is_empty" }] }));
  await settled();
  press(/^details has no value/);
  fireEvent.click(await screen.findByRole("button", { name: "Choose a value inside" }));
  expect((await screen.findByRole("option", { name: /^at/ })).textContent).toContain(
    "date and time, 3 of 100 do not fit, in 100 %",
  );
  expect(screen.getByRole("option", { name: /^nearly/ }).textContent).toContain("text, in 100 %");
  expect(screen.getByRole("option", { name: /^price/ }).textContent).toContain("number, 1 of 50 do not fit, in 50 %");
  fireEvent.click(screen.getByRole("option", { name: /^nearly/ }));
  const type = await screen.findByLabelText("Read it as");
  expect(type).toHaveProperty("value", "text");
  // Also for a type that nobody suggested.
  fireEvent.change(type, { target: { value: "date" } });
  expect(await screen.findByText("40 of 100 values that were looked at are not.")).toBeDefined();
});

it("goes into a key without a name", async () => {
  server.routes[keys] = (body) =>
    Response.json({ keys: (body as { path: string[] }).path.length > 0 ? [] : [{ key: "", types: ["string"] }] });
  open(built({ filters: [{ alias: "orders", column: "details", operator: "is_empty" }] }));
  await settled();
  press(/^details has no value/);
  fireEvent.click(await screen.findByRole("button", { name: "Choose a value inside" }));
  fireEvent.click(await screen.findByRole("option", { name: /^\(empty\)/ }));
  fireEvent.change(await screen.findByLabelText("Value"), { target: { value: "a" } });
  await waitFor(() => {
    expect(definitionOf(server.sent(compile).at(-1)).filters).toMatchObject([{ json_path: [""] }]);
  });
  expect(screen.getByText("details › (empty)", { selector: "p span" })).toBeDefined();
  expect(screen.getByRole("button", { name: "Remove (empty)" })).toBeDefined();
  expect(screen.getByRole("button", { name: /^details › \(empty\) contains/ })).toBeDefined();
});

it("tells apart tables of another schema, and a table under another name", async () => {
  const join = {
    alias: "customers",
    schema: "crm",
    table: "customers",
    type: "left",
    left_alias: "orders",
    left_columns: ["id"],
    right_columns: ["id"],
  } as const;
  server.routes[choose] = () =>
    chooses({
      joins: [
        { join, foreign_key: "fk", multiplies_rows: false },
        { join: { ...join, schema: "public" }, foreign_key: "fk2", multiplies_rows: false },
      ],
    });
  open(built({ source: { alias: "orders_2", schema: "public", table: "orders" } }));
  await settled();
  expect(screen.getByText("orders_2", { selector: "small" })).toBeDefined();
  await waitFor(() => {
    expect(server.sent(choose)).not.toEqual([]);
  });
  press("Add a table");
  await waitFor(() => {
    expect(
      screen
        .getAllByRole("option", { name: /each row|belongs/ })
        .filter(({ textContent }) => textContent.includes("crm")),
    ).toHaveLength(1);
  });
});

it("asks for a moment if the value has a time, however that is written", async () => {
  server.routes[choose] = () =>
    chooses({
      types: {
        2: {
          aggregates: [],
          operators: [{ operator: "less", operands: "one", parameter_types: ["date", "timestamp"] }],
        },
      },
    });
  open(built({ filters: [{ alias: "orders", column: "city", operator: "less", operands: ["2026-01-31 10:00"] }] }));
  await settled();
  press(/^city is less than/);
  fireEvent.click(await screen.findByRole("checkbox", { name: "Ask for this value each time" }));
  await waitFor(() => {
    expect(server.sent(compile).at(-1)).toMatchObject({
      parameters: [{ type: "timestamp", default_value: "2026-01-31 10:00" }],
    });
  });
});

it("lets people continue a path that was saved", async () => {
  server.routes[keys] = () => Response.json({ keys: [] });
  open(
    built({
      filters: [{ alias: "orders", column: "details", json_path: ["lines"], json_type: "text", operator: "is_empty" }],
    }),
  );
  await settled();
  press(/^details › lines has no value/);
  expect(await screen.findByLabelText("Value inside")).toBeDefined();
});

it("does not show a JSON column as chosen because of a value inside of it", async () => {
  open(built({ columns: [inside] }));
  await settled();
  press("Choose columns");
  const option = await screen.findByRole("option", { name: /^details/ });
  expect(option.getAttribute("aria-selected")).toBe("false");
  fireEvent.click(option);
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toMatchObject([{ json_path: ["size"] }, { column: "details", json_path: [] }]);
  });
  expect(screen.getByRole("option", { name: /^details/ }).getAttribute("aria-selected")).toBe("true");
});

const asksForCity = () =>
  testQuestion({
    ...built({ filters: [{ alias: "orders", column: "city", operator: "equals", parameter: "city" }] }),
    parameters: [{ name: "city", label: "City", type: "text", default_value: "Rome", required: false }],
  });

it("asks again when the default of a parameter changes, and not for its label", async () => {
  open(asksForCity());
  await settled();
  press(/^city is \(asks for City\)/);
  fireEvent.change(screen.getByLabelText("Label (optional)"), { target: { value: "Town" } });
  await waitFor(() => {
    expect(server.sent(compile)).toHaveLength(2);
  });
  fireEvent.change(screen.getByLabelText(/^Default/), { target: { value: "Oslo" } });
  await waitFor(() => {
    expect(server.sent(run)).toHaveLength(2);
  });
  expect(server.sent(run)[1]).toMatchObject({
    parameters: [{ label: "Town", default_value: "Oslo" }],
    values: { city: "Oslo" },
  });
});

it("lets a slow query end instead of starting another one with each change", async () => {
  let now = 1000;
  vi.spyOn(performance, "now").mockImplementation(() => now);
  const answers: ((response: Response) => void)[] = [];
  server.routes[run] = () =>
    new Promise((resolve) => {
      answers.push(resolve);
    });
  const known = (text: string) => screen.findByText(text, { selector: "li p" });
  server.routes[compile] = (body) =>
    works({ warnings: [{ part: "columns[0]", message: `${String(definitionOf(body).columns?.length)} are known.` }] });
  open(built());
  await known("1 are known.");
  expect(ran()).toHaveLength(1);
  // It is not slow yet, so the change replaces it.
  now += 3000;
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(ran()).toHaveLength(2);
  });
  // The two together already took too long.
  now += 3000;
  await pick("Add a group", /^state/);
  await known("3 are known.");
  expect(ran()).toHaveLength(2);
  await act(async () => {
    answers[1]?.(ndjson([columnsLine(["n", "integer"]), ["1"], { ...lastLine, duration_ms: 9000 }]));
    await Promise.resolve();
  });
  expect(await screen.findByText(/changes do not run until you press Run/)).toBeDefined();
  expect(ran()).toHaveLength(2);
});

it("reads a value inside of JSON as what it looks like, and leaves out what does not fit", async () => {
  server.routes[keys] = (body) =>
    Response.json({
      rows: 200,
      keys:
        (body as { path: string[] }).path.length > 0
          ? []
          : [
              { key: "size", types: ["number"], rows: 199, read_as: "number" },
              { key: "sent", types: ["null", "string"], rows: 1, read_as: "date" },
            ],
    });
  open(built({ columns: [{ alias: "orders", column: "id" }] }));
  await settled();
  await pick("Choose columns", /^A value inside details/);
  fireEvent.click(await screen.findByRole("button", { name: "Choose a value inside" }));
  expect(await screen.findByRole("option", { name: /^size.*number, in 99 %/ })).toBeDefined();
  fireEvent.click(screen.getByRole("option", { name: /^sent.*date, in 1 %/ }));
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toMatchObject([
      { column: "id" },
      { json_path: ["sent"], json_type: "date", json_lenient: true },
    ]);
  });
  fireEvent.click(screen.getByRole("checkbox", { name: "Leave a value empty if it is not a date" }));
  await waitFor(() => {
    expect(ran().at(-1)?.columns?.[1]?.json_lenient).toBe(false);
  });
  expect(screen.getByText("Such a value now stops the query with an error.")).toBeDefined();
});

it("keeps how a saved question reads JSON", async () => {
  server.routes[keys] = () => Response.json({ keys: [] });
  open(built({ columns: [inside] }));
  await settled();
  expect(ran()[0]?.columns).toMatchObject([{ json_type: "number", json_lenient: false }]);
  expect(screen.queryByText("Not saved")).toBeNull();
});

it("makes a group for each value of a list", async () => {
  server.routes[choose] = () =>
    chooses({
      types: { 2: { operators: [], aggregates: [{ aggregate: "count" }], sortable: true, each_element: true } },
    });
  open(built());
  await settled();
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toMatchObject([{ column: "city", each_element: true }, { aggregate: "count" }]);
  });
  expect(screen.getByRole("button", { name: /^each value of city/ })).toBeDefined();
  fireEvent.change(screen.getByLabelText("A group for"), { target: { value: "whole" } });
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toMatchObject([{ each_element: false }, {}]);
  });
  // Only one list can be taken apart, so the second one starts whole.
  fireEvent.change(screen.getByLabelText("A group for"), { target: { value: "each" } });
  await pick("Add a group", /^place/);
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toMatchObject([{ each_element: true }, { column: "place", each_element: false }, {}]);
  });
});

it("fills in periods without rows for a change, and says so", async () => {
  server.routes[choose] = () =>
    chooses({
      types: {
        2: { operators: [], aggregates: [{ aggregate: "count" }], sortable: true, time_buckets: ["day", "month"] },
      },
      rows: [{ aggregate: "count", window_functions: ["change", "percent_of_period", "rank"] }],
    });
  open(built());
  await settled();
  await pick("Add a group", /^city/);
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ fill_periods: false });
  });
  press(/^Number of rows/);
  expect(screen.queryByRole("option", { name: "Percent of the period" })).toBeNull();
  fireEvent.change(await screen.findByLabelText("Show it as"), { target: { value: "change" } });
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ fill_periods: true });
  });
  expect(screen.getByText("Compares with the month right before. A month without rows counts as 0.")).toBeDefined();
  press(/^city by month/);
  fireEvent.click(await screen.findByRole("checkbox", { name: "Show every month, even without rows" }));
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ fill_periods: false });
  });
  fireEvent.click(screen.getByRole("checkbox", { name: "Show every month, even without rows" }));
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ fill_periods: true });
  });
  // A passing edit does not turn it off.
  fireEvent.change(screen.getByLabelText("Each"), { target: { value: "" } });
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ columns: [{ time_bucket: "" }, { window_function: "change" }] });
  });
  expect(screen.queryByRole("checkbox", { name: /even without rows/ })).toBeNull();
  fireEvent.change(screen.getByLabelText("Each"), { target: { value: "day" } });
  expect(await screen.findByRole("checkbox", { name: "Show every day, even without rows" })).toHaveProperty(
    "checked",
    true,
  );
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({
      fill_periods: true,
      columns: [{ time_bucket: "day" }, { window_function: "change" }],
    });
  });
});

it("warns of a materialized view that is not filled, in place of an error", async () => {
  const [schema] = catalog.schemas;
  server.routes["GET /api/connections/c1/schema"] = () =>
    Response.json({
      ...catalog,
      schemas: [{ ...schema, tables: schema?.tables.map((table) => ({ ...table, kind: "materialized_view" })) }],
    });
  server.routes["GET /api/connections/c1/materialized-view?schema=public&name=orders"] = () =>
    Response.json({ size_bytes: 0, populated: false });
  server.routes[run] = () =>
    ndjson([{ error: { code: "view_not_filled", message: "This reads a materialized view that has no data yet." } }]);
  open(built());
  expect(await screen.findByText(/^orders has no data yet, so it cannot be asked/)).toBeDefined();
  expect(await screen.findByText("No data yet")).toBeDefined();
  expect(screen.queryByText("The query failed")).toBeNull();
});

it("says so while it is not known whether its table is public", async () => {
  let answer: (response: Response) => void = () => undefined;
  server = serve({
    "GET /api/connections/c1/schema": () => Response.json(catalog),
    "GET /api/connections/c1/public-tables": () =>
      new Promise<Response>((resolve) => {
        answer = resolve;
      }),
    [choose]: () => chooses(),
    [compile]: () => works(),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
    [run]: () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
  });
  open(built());
  await settled();
  expect(await screen.findByText("Looking for tables that public links use.")).toBeDefined();
  await act(async () => {
    answer(
      Response.json({
        tables: [{ schema: "public", name: "orders", places: [0] }],
        places: [{ dashboard: null, question: null, links: 1, paused: false, doubt: "" }],
      }),
    );
    await Promise.resolve();
  });
  expect(await screen.findByText(", used by a public link")).toBeDefined();
  expect(screen.queryByText("Looking for tables that public links use.")).toBeNull();
});

it("calculates between columns once somebody asks for it", async () => {
  open(built());
  await settled();
  expect(screen.queryByText("Formulas")).toBeNull();
  await pick("Add a calculation", /^New formula/);
  // The table has only its key as a number, so the first guess is a fixed one.
  const first = await screen.findByRole("combobox", { name: "Value 1" });
  await waitFor(() => {
    expect(document.activeElement).toBe(first);
  });
  fireEvent.change(first, {
    target: { value: within(first).getByRole<HTMLOptionElement>("option", { name: "id" }).value },
  });
  fireEvent.change(screen.getByRole("textbox", { name: "Number of value 2" }), { target: { value: "1,19" } });
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({
      formulas: [
        {
          name: "id_times_1_19",
          operands: [
            { alias: "orders", column: "id", operator: "" },
            { operator: "times", number: "1.19" },
          ],
        },
      ],
      columns: [{ aggregate: "count" }, { formula: "id_times_1_19", aggregate: "sum" }],
    });
  });
  const name = screen.getByRole("textbox", { name: "Name" });
  fireEvent.change(name, { target: { value: "" } });
  expect(screen.getByText("Enter a name that no other formula has. Until then it is id_times_1_19.")).toBeDefined();
  fireEvent.change(name, { target: { value: "gross" } });
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({
      formulas: [{ name: "gross", operands: [{ column: "id", formula: "" }, {}] }],
      columns: [{ formula: "" }, { formula: "gross" }],
    });
  });
  press("Remove the formula gross");
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ formulas: [], columns: [{ aggregate: "count" }] });
  });
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Add a filter" }));
});

it("joins filters with or, and changes how the rest is joined", async () => {
  open(
    built({
      filters: [
        { alias: "orders", column: "city", operator: "equals", operands: ["Rome"] },
        { alias: "orders", column: "place", operator: "is_empty" },
      ],
    }),
  );
  await settled();
  fireEvent.click(screen.getByRole("button", { name: /^city is Rome/ }));
  press("Or another filter");
  fireEvent.click(within(await screen.findByRole("listbox")).getByRole("option", { name: /^place/ }));
  const group = await screen.findByRole("group", { name: "Filters joined with or" });
  fireEvent.change(within(group).getByRole("textbox", { name: "Value" }), { target: { value: "x" } });
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({
      match_any: false,
      filters: [
        { column: "city", group: 1 },
        { column: "place", group: 1 },
        { column: "place", group: 0 },
      ],
    });
  });
  fireEvent.change(screen.getByRole("combobox", { name: "Rows have to match" }), { target: { value: "any" } });
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({ match_any: true });
  });
  expect(screen.getByRole("group", { name: "Filters joined with and" })).toBeDefined();
});

const totals = {
  name: "Totals by city",
  table: {
    name: "q7",
    kind: "view",
    columns: [
      { name: "city", type: "text", type_oid: 2, position: 1 },
      { name: "sum_total", type: "numeric", type_oid: 1700, position: 2 },
    ],
  },
  types: { 2: { category: "text" }, 1700: { category: "number" } },
};
const summary = (id: string, changes: object = {}) => ({
  ...testQuestion({ kind: "builder", ...changes }),
  id,
  visualization_type: "table",
  favourite: false,
});

it("starts from another question, whose columns come from the server", async () => {
  server = serve({
    "GET /api/connections/c1/schema": () => Response.json(catalog),
    "GET /api/questions": () =>
      Response.json({
        questions: [
          summary("q7", { name: "Totals by city", connection: { id: "c1", name: "Shop" } }),
          summary("q8", { name: "Totals in SQL", kind: "sql", connection: { id: "c1", name: "Shop" } }),
          summary("q9", { name: "Totals elsewhere", connection: { id: "c2", name: "Other" } }),
        ],
      }),
    [choose]: () =>
      chooses({
        source: totals as unknown as NonNullable<Choices["source"]>,
        types: { ...types, 1700: types[1] } as unknown as Choices["types"],
      }),
    [compile]: () => works({ warnings: [{ part: "source", message: "Totals by city returns at most 1000 rows." }] }),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
    [run]: () => ndjson([columnsLine(["city", "text"]), ["Rome"], lastLine]),
  });
  open();
  const search = await screen.findByRole("combobox", { name: "Search tables" });
  fireEvent.change(search, { target: { value: "totals" } });
  const listed = () => within(screen.getByRole("listbox", { name: "Search tables" })).queryAllByRole("option");
  await waitFor(() => {
    expect(listed()).not.toEqual([]);
  });
  expect(listed().map((option) => option.textContent)).toEqual(["Totals by cityquestion"]);
  fireEvent.click(listed()[0] ?? search);
  await waitFor(() => {
    expect(ran().at(-1)).toMatchObject({
      source: { alias: "totals_by_city", schema: "", table: "", question_id: "q7" },
      columns: [
        { alias: "totals_by_city", column: "city" },
        { alias: "totals_by_city", column: "sum_total" },
      ],
    });
  });
  expect(await screen.findByText("Totals by city", { selector: "strong" })).toBeDefined();
  expect(await screen.findByText("Totals by city returns at most 1000 rows.", { selector: "li p" })).toBeDefined();
  await pick("Add a calculation", /^sum_total/);
  await waitFor(() => {
    expect(ran().at(-1)?.columns).toMatchObject([{ column: "sum_total", aggregate: "sum" }]);
  });
});

it("says why a question cannot be read, and changes nothing", async () => {
  server = serve({
    "GET /api/connections/c1/schema": () => Response.json(catalog),
    "GET /api/questions": () =>
      Response.json({ questions: [summary("q7", { name: "Totals by city", connection: { id: "c1", name: "Shop" } })] }),
    [choose]: () => chooses({ source: null }),
    [compile]: () =>
      wrong("source.question_id", 'The question "Totals by city" asks for "from", which has no default value.'),
  });
  open();
  fireEvent.change(await screen.findByRole("combobox", { name: "Search tables" }), { target: { value: "totals" } });
  fireEvent.click(await screen.findByRole("option", { name: /^Totals by city/ }));
  expect(await toast(/asks for "from", which has no default value/)).toBeDefined();
  expect(screen.getByRole("combobox", { name: "Search tables" })).toBeDefined();
  expect(ran()).toEqual([]);
});

it("leads from the note about the row limit to its field", async () => {
  server.routes[run] = () =>
    ndjson([
      columnsLine(["id", "integer"]),
      ["1"],
      ["2"],
      { ...lastLine, row_count: 2, limited: true, unsorted: true },
    ]);
  open(built({ columns: [{ alias: "orders", column: "id" }], row_limit: 2 }));
  expect(await screen.findByText(/^First 2 rows in/)).toBeDefined();
  press("Hide the question");
  press("Row limit reached, more rows can exist");
  const field = screen.getByLabelText("Row limit");
  await waitFor(() => {
    expect(document.activeElement).toBe(field);
  });
  expect(screen.getByText("Without a sort rule, the database decides which rows you get.")).toBeDefined();
});

it("leads from rows that nobody summarized to the first calculation", async () => {
  server.routes[run] = () =>
    ndjson([
      columnsLine(["id", "integer"], ["at", "date"]),
      ["1", "2026-01-01"],
      ["2", "2026-01-02"],
      { ...lastLine, row_count: 2 },
    ]);
  open(
    built({
      columns: [
        { alias: "orders", column: "id" },
        { alias: "orders", column: "at" },
      ],
    }),
  );
  await screen.findByText(/^2 rows in/);
  fireEvent.click(screen.getByRole("tab", { name: "Chart" }));
  const pane = screen.getByRole("tabpanel");
  fireEvent.click(within(pane).getByRole("button", { name: "Add a calculation" }));
  await waitFor(() => {
    expect(document.activeElement).toBe(
      screen.getAllByRole("button", { name: "Add a calculation" }).find((button) => !pane.contains(button)),
    );
  });
});
