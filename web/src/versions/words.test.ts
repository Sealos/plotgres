import { expect, it } from "vitest";

import type { TableColumn, Visualization } from "../api/types";
import type { SentDefinition } from "../builder/definition";
import { tableVisualization } from "../questions/visualization";
import { compareDashboards } from "./dashboard";
import { compareQuestions } from "./question";
import type { DashboardContent, QuestionContent, VersionCard } from "./types";

const parameter = { name: "city", label: "City", type: "text" as const, default_value: null, required: false };
const written: QuestionContent = {
  name: "Orders",
  description: "",
  kind: "sql",
  connection_id: "c1",
  connection: { id: "c1", name: "Shop" },
  sql: "select 1",
  parameters: [],
  visualization: tableVisualization,
  tags: [],
};
const definition: SentDefinition = {
  source: { alias: "orders", schema: "public", table: "orders" },
  columns: [
    { alias: "orders", column: "paid_at", time_bucket: "month" },
    { alias: "orders", column: "total", aggregate: "sum" },
  ],
};
const built: QuestionContent = { ...written, kind: "builder", definition };
delete built.sql;
const chart: Visualization = {
  ...tableVisualization,
  type: "bar",
  x_column: "month",
  series: [{ column: "total", label: "", color: null }],
};

const changed = (base: QuestionContent, changes: Partial<QuestionContent>) =>
  compareQuestions(base, { ...base, ...changes });
const asked = (changes: Partial<SentDefinition>, before: Partial<SentDefinition> = {}) =>
  compareQuestions(
    { ...built, parameters: [parameter], definition: { ...definition, ...before } },
    { ...built, parameters: [parameter], definition: { ...definition, ...before, ...changes } },
  );
const country = { alias: "orders", column: "country", operator: "equals" as const, operands: ["IT"] };

it("says what changed about a question", () => {
  expect(changed(written, {})).toEqual([]);
  expect(changed(written, { name: "Sales", description: "All", tags: ["b", "a"] })).toEqual([
    "Name changed from “Orders” to “Sales”",
    "Description added",
    "Tag “b” added",
    "Tag “a” added",
  ]);
  expect(changed(written, { sql: "select 1\nfrom t\nwhere x" })).toEqual(["SQL changed: 2 lines added, 0 removed"]);
  expect(changed(written, { sql: "select 1\r" })).toEqual(["SQL changed: 1 line added, 1 removed"]);
  expect(changed(written, { connection_id: "c2", connection: { id: "c2", name: "Support" } })).toEqual([
    "Connection changed from “Shop” to “Support”",
  ]);
});

it("says what changed about parameters", () => {
  const having = (
    before: Partial<QuestionContent["parameters"][number]>,
    after: Partial<QuestionContent["parameters"][number]>,
  ) =>
    compareQuestions(
      { ...written, parameters: [{ ...parameter, ...before }] },
      { ...written, parameters: [{ ...parameter, ...after }] },
    );
  expect(changed(written, { parameters: [parameter] })).toEqual(["Parameter city added"]);
  expect(having({}, { name: "town" })).toEqual(["Parameter town added", "Parameter city removed"]);
  expect(having({}, { type: "period", default_value: "last-7-days", required: true })).toEqual([
    "Parameter city: type changed from text to period",
    "Parameter city: default value set to Last 7 days",
    "Parameter city: now needs a value",
  ]);
  expect(having({ default_value: "Rome" }, { multiple: true, default_values: ["Rome", "Oslo"] })).toEqual([
    "Parameter city: default value removed, which was “Rome”",
    "Parameter city: several values at once allowed",
    "Parameter city: default values set to “Rome”, “Oslo”",
  ]);
  expect(having({}, { choices: { from: "values", values: [{ value: "Rome", label: "Rome" }] } })).toEqual([
    "Parameter city: list of values added",
  ]);
  const second = { ...parameter, name: "land" };
  expect(
    compareQuestions({ ...written, parameters: [parameter, second] }, { ...written, parameters: [second, parameter] }),
  ).toEqual(["Order of the parameters changed"]);
});

it("says what changed about a chart", () => {
  const drawn = (before: Visualization, changes: Partial<Visualization>) =>
    compareQuestions({ ...written, visualization: before }, { ...written, visualization: { ...before, ...changes } });
  expect(drawn(tableVisualization, chart)).toEqual([
    "Shown as Bar chart instead of Table",
    "Horizontal axis set to “month”",
    "Values of “total” added",
  ]);
  expect(
    drawn(chart, {
      stacked: true,
      y_min: 0,
      decimals: 2,
      number_style: "percent",
      combine: "sum",
      number_suffix: " €",
    }),
  ).toEqual([
    "How rows are combined changed from not combined to added up",
    "Stacking turned on",
    "Lowest value of the axis set to 0",
    "Style of numbers changed from automatic to percent",
    "Decimals set to 2",
    "Text after numbers set to “€”",
  ]);
  expect(drawn(chart, { series: [{ column: "total", label: "Sales", color: 3 }] })).toEqual([
    "Values of “total”: name set to “Sales”",
    "Values of “total”: colour set to gold",
  ]);
});

it("says what changed about what a built question asks", () => {
  expect(asked({ filters: [country] })).toEqual(["Filter on country added: is IT"]);
  expect(asked({ filters: [] }, { filters: [country] })).toEqual(["Filter on country removed: is IT"]);
  expect(asked({ filters: [{ ...country, operator: "in", operands: ["IT", "DE"] }] }, { filters: [country] })).toEqual([
    "Filter on country changed from “is IT” to “is any of IT, DE”",
  ]);
  expect(
    asked(
      { filters: [{ alias: "orders", column: "country", operator: "equals", parameter: "city" }] },
      { filters: [country] },
    ),
  ).toEqual(["Filter on country changed from “is IT” to “is (asks for City)”"]);
  const second = { ...country, column: "state", operands: ["new"] };
  expect(asked({ filters: [second, country] }, { filters: [country, second] })).toEqual([
    "Order of the filters changed",
  ]);
  expect(asked({ columns: [...(definition.columns ?? []), { alias: "", column: "", aggregate: "count" }] })).toEqual([
    "Column “Number of rows” added",
  ]);
  expect(
    asked({
      columns: [
        { alias: "orders", column: "paid_at", time_bucket: "week" },
        { alias: "orders", column: "total", aggregate: "sum", label: "Sales" },
      ],
    }),
  ).toEqual(["Column “paid_at by month” changed to “paid_at by week”", "Column “Sum of total”: name set to “Sales”"]);
  expect(asked({ columns: [...(definition.columns ?? [])].reverse() })).toEqual(["Order of the columns changed"]);
  expect(
    asked({
      columns: [
        { alias: "orders", column: "total", aggregate: "sum", label: "Sales" },
        { alias: "orders", column: "paid_at", time_bucket: "month" },
      ],
    }),
  ).toEqual(["Column “Sum of total”: name set to “Sales”", "Order of the columns changed"]);
  expect(asked({ filters: [{ ...second, operands: ["old"] }, country] }, { filters: [country, second] })).toEqual([
    "Filter on state changed from “is new” to “is old”",
    "Order of the filters changed",
  ]);
  expect(asked({ sorts: [{ column: 1, descending: true }], row_limit: 1000, fill_periods: true })).toEqual([
    "Sorted by “Sum of total”, descending",
    "Limited to 1,000 rows",
    "Periods without rows are shown",
  ]);
  const join = {
    type: "left" as const,
    left_alias: "orders",
    alias: "customers",
    schema: "crm",
    table: "customers",
    left_columns: ["customer_id"],
    right_columns: ["id"],
  };
  expect(asked({ joins: [join] })).toEqual(["Table “crm.customers” added"]);
  expect(asked({ joins: [{ ...join, type: "inner" }] }, { joins: [join] })).toEqual([
    "How the table “crm.customers” is joined changed",
  ]);
});

const place = { x: 0, y: 0, width: 6, height: 4 };
const card = (id: string, changes: Partial<VersionCard> = {}): VersionCard => ({
  ...place,
  id,
  kind: "question",
  status: "ready",
  title: "",
  question: { id: "q1", name: "Orders" },
  mappings: [],
  ...changes,
});
const board: DashboardContent = {
  name: "Board",
  description: "",
  refresh_seconds: null,
  tags: [],
  filters: [],
  cards: [card("a")],
};
const filter = { id: "f", name: "city", label: "City", type: "text" as const, default_value: null, locked: false };
const arranged = (before: Partial<DashboardContent>, after: Partial<DashboardContent>) =>
  compareDashboards({ ...board, ...before }, { ...board, ...after });

it("says what changed about a dashboard", () => {
  expect(arranged({}, {})).toEqual([]);
  expect(arranged({}, { refresh_seconds: 60, filters: [filter] })).toEqual([
    "Automatic refresh set to every 60 seconds",
    "Filter City added",
  ]);
  expect(arranged({ filters: [filter] }, { filters: [{ ...filter, default_value: "Rome", locked: true }] })).toEqual([
    "Filter City: default value set to “Rome”",
  ]);
  expect(
    arranged({}, { cards: [card("a", { x: 6, width: 3 }), card("b", { kind: "text", title: "", body: "Hello" })] }),
  ).toEqual(["Card “Orders” moved and resized", "Text “Hello” added"]);
  expect(
    arranged({}, { cards: [card("a", { title: "Mine", mappings: [{ parameter: "town", filter: "city" }] })] }),
  ).toEqual(["Card “Orders”: title set to “Mine”", "Card “Orders”: filter city for town added"]);
  expect(arranged({}, { cards: [] })).toEqual(["Card “Orders” removed"]);
});

it("knows a filter that got another name", () => {
  const mapped = (name: string) => ({
    filters: [{ ...filter, name }],
    cards: [card("a", { mappings: [{ parameter: "town", filter: name }] })],
  });
  expect(arranged(mapped("city"), mapped("place"))).toEqual([
    "Filter City: name in the address changed from “city” to “place”",
  ]);
});

it("tells only the place of a card that somebody cannot see", () => {
  const hidden = { ...place, id: "a", kind: "question", status: "no_access" } as const;
  expect(arranged({ cards: [hidden] }, { cards: [{ ...hidden, y: 9 }] })).toEqual(["A card that you cannot see moved"]);
  expect(arranged({ cards: [hidden] }, { cards: [] })).toEqual(["A card that you cannot see removed"]);
});

const tab = (id: string, name: string) => ({ id, name });

it("says what changed about tabs and texts", () => {
  const text = (changes: Partial<VersionCard>): VersionCard => ({
    ...place,
    id: "t",
    kind: "text",
    status: "ready",
    title: "Note",
    body: "x",
    format: "plain",
    tab_id: "1",
    ...changes,
  });
  const [one, two] = [tab("1", "Sales"), tab("2", "Costs")];
  expect(arranged({}, { tabs: [] })).toEqual([]);
  expect(arranged({ tabs: [one, two] }, { tabs: [{ ...one, name: "Income" }] })).toEqual([
    "Tab “Sales”: name changed from “Sales” to “Income”",
    "Tab “Costs” removed",
  ]);
  expect(arranged({ tabs: [one, two] }, { tabs: [two, one] })).toEqual(["Order of the tabs changed"]);
  expect(
    arranged(
      { tabs: [one, two], cards: [text({})] },
      { tabs: [one, two], cards: [text({ tab_id: "2", format: "markdown" })] },
    ),
  ).toEqual(["Card “Note”: formatting turned on", "Card “Note”: moved to the tab “Costs”"]);
  expect(arranged({ tabs: [one], cards: [text({})] }, { tabs: [], cards: [text({ tab_id: null })] })).toEqual([
    "Tab “Sales” removed",
    "Card “Note”: taken off the tab “Sales”",
  ]);
  // The tab of a hidden card is a part of its place.
  const hidden = { ...place, id: "a", kind: "question", status: "no_access", tab_id: "1" } as const;
  expect(
    arranged({ tabs: [one, two], cards: [hidden] }, { tabs: [one, two], cards: [{ ...hidden, tab_id: "2" }] }),
  ).toEqual(["A card that you cannot see: moved to the tab “Costs”"]);
});

it("says what changed about axes, goals and maps", () => {
  const drawn = (changes: Partial<Visualization>, before: Partial<Visualization> = {}) =>
    compareQuestions(
      { ...written, visualization: { ...chart, ...before } },
      { ...written, visualization: { ...chart, ...before, ...changes } },
    );
  expect(
    drawn({
      series: [{ column: "total", label: "", color: null, as_line: true, right_axis: true }],
      right_title: "Euro",
      right_number_style: "compact",
      right_decimals: 1,
      right_number_prefix: "€",
      right_number_suffix: "k",
      show_shading: true,
    }),
  ).toEqual([
    "Values of “total”: drawn as a line",
    "Values of “total”: moved to the right axis",
    "Title of the right axis set to “Euro”",
    "Style of numbers on the right axis changed from automatic to short",
    "Decimals on the right axis set to 1",
    "Text before numbers on the right axis set to “€”",
    "Text after numbers on the right axis set to “k”",
    "Shading of the cells turned on",
  ]);
  expect(
    drawn({
      goals: [
        { label: "Plan", value: 5, column: null, right_axis: false },
        { label: "", value: null, column: "limit", right_axis: true },
      ],
    }),
  ).toEqual(["Goals set to “Plan” at 5, the column “limit” on the right axis"]);
  expect(drawn({ level_columns: ["city", "shop"] })).toEqual(["Outer rings set to “city”, “shop”"]);
  expect(drawn({ latitude_column: "lat", longitude_column: "lon", size_column: "n" })).toEqual([
    "Latitude set to “lat”",
    "Longitude set to “lon”",
    "Size of the points set to “n”",
  ]);
});

it("says what changed about the columns of a table", () => {
  const column: TableColumn = {
    column: "id",
    label: "",
    hidden: false,
    width: null,
    number_style: "auto",
    decimals: null,
    number_prefix: "",
    number_suffix: "",
    date_style: "auto",
    link: null,
    colors: [],
  };
  const shown = (before: readonly TableColumn[], after: readonly TableColumn[]) =>
    compareQuestions(
      { ...written, visualization: { ...tableVisualization, columns: before } },
      { ...written, visualization: { ...tableVisualization, columns: after } },
    );
  const said = (changes: Partial<TableColumn>) => shown([], [{ ...column, ...changes }]);
  expect(said({ label: "Number", hidden: true, width: 90, decimals: 2 })).toEqual([
    "Column “id” of the table: name set to “Number”",
    "Column “id” of the table: hidden",
    "Column “id” of the table: width set to 90 pixels",
    "Column “id” of the table: decimals set to 2",
  ]);
  expect(
    said({
      colors: [
        { operator: "less", value: "0", color: "red" },
        { operator: "is_empty", value: "", color: "gray" },
      ],
    }),
  ).toEqual(["Column “id” of the table: colours set to red if less than 0, gray if is empty"]);
  expect(shown([column, { ...column, column: "n" }], [{ ...column, column: "n" }, column])).toEqual([
    "Order of the columns in the table changed",
  ]);
  expect(shown([column, { ...column, column: "n" }], [{ ...column, column: "n", hidden: true }, column])).toEqual([
    "Column “n” of the table: hidden",
    "Order of the columns in the table changed",
  ]);
  const link = {
    kind: "dashboard" as const,
    url: "",
    dashboard_id: "d1",
    dashboard_name: "Orders" as string | null,
    filters: [{ filter_id: "f", column: "id", name: "order" }],
  };
  expect(said({ link })).toEqual([
    "Column “id” of the table: link set to the dashboard “Orders”, which sets order from “id”",
  ]);
  expect(
    said({ link: { ...link, dashboard_id: null, dashboard_name: null, filters: [{ filter_id: null, column: "id" }] } }),
  ).toEqual([
    "Column “id” of the table: link set to a dashboard that is gone, which sets a filter that is gone from “id”",
  ]);
  const closed = { ...link, dashboard_name: null, filters: [] };
  expect(shown([{ ...column, link: closed }], [{ ...column, link: { ...closed, dashboard_id: "d2" } }])).toEqual([
    "Column “id” of the table: link changed",
  ]);
});

it("says what changed about formulas, groups and the source", () => {
  const formula = {
    name: "worth",
    operands: [
      { alias: "orders", column: "price" },
      { operator: "times" as const, number: "2" },
    ],
  };
  expect(asked({ formulas: [formula] })).toEqual(["Formula “worth” added"]);
  expect(
    asked(
      {
        formulas: [
          {
            ...formula,
            operands: [...formula.operands, { operator: "plus" as const, alias: "orders", column: "tax" }],
          },
        ],
      },
      { formulas: [formula] },
    ),
  ).toEqual(["Formula “worth” changed from “price × 2” to “price × 2 + tax”"]);
  const [state, city] = [
    { ...country, column: "state" },
    { ...country, column: "city" },
  ];
  expect(asked({ match_any: true }, { filters: [country, state] })).toEqual(["One of the filters is enough"]);
  expect(
    asked(
      {
        filters: [
          { ...country, group: 1 },
          { ...state, group: 1 },
        ],
      },
      { filters: [country, state] },
    ),
  ).toEqual(["Groups of the filters changed"]);
  // Another number for the same group is no change, and neither is another filter beside it.
  expect(
    asked(
      { filters: [{ ...country, group: 2 }, { ...state, group: 2 }, city] },
      {
        filters: [
          { ...country, group: 1 },
          { ...state, group: 1 },
        ],
      },
    ),
  ).toEqual(["Filter on city added: is IT"]);

  const reads = (id: string, source_question?: { id: string; name: string }): QuestionContent => ({
    ...built,
    definition: { ...definition, source: { alias: "orders", question_id: id } },
    ...(source_question && { source_question }),
  });
  expect(compareQuestions(built, reads("q1", { id: "q1", name: "Paid" }))).toEqual([
    "Starts from the question “Paid” instead of the table “orders”",
  ]);
  expect(compareQuestions(reads("q1"), reads("q2"))).toEqual(["Starts from another question"]);
  expect(compareQuestions(reads(""), reads("q2"))).toEqual([
    "Starts from a question that you cannot see instead of a question that is gone",
  ]);
});

it("names a setting that it has no words for", () => {
  expect(compareQuestions(written, { ...written, goal_line: 5 } as QuestionContent)).toEqual([
    "Setting “goal line” changed",
  ]);
  expect(arranged({}, { cards: [{ ...card("a"), border_color: "red" } as VersionCard] })).toEqual([
    "Card “Orders”: setting “border color” changed",
  ]);
});
