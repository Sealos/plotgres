import { expect, it } from "vitest";

import type { Visualization } from "../api/types";
import type { SentDefinition } from "../builder/definition";
import { tableVisualization } from "../questions/visualization";
import { compareDashboards, lostCards } from "./dashboard";
import { compareQuestions } from "./question";
import type { DashboardContent, QuestionContent, VersionCard } from "./types";

const parameter = { name: "city", label: "City", type: "text" as const, default_value: null, required: false };
const written: QuestionContent = {
  name: "Orders", description: "", kind: "sql", connection_id: "c1", connection: { id: "c1", name: "Shop" }, sql: "select 1", parameters: [], visualization: tableVisualization, tags: [],
};
const definition: SentDefinition = {
  source: { alias: "orders", schema: "public", table: "orders" },
  columns: [{ alias: "orders", column: "paid_at", time_bucket: "month" }, { alias: "orders", column: "total", aggregate: "sum" }],
};
const built: QuestionContent = { ...written, kind: "builder", definition };
delete built.sql;
const chart: Visualization = { ...tableVisualization, type: "bar", x_column: "month", series: [{ column: "total", label: "", color: null }] };

const changed = (base: QuestionContent, changes: Partial<QuestionContent>) => compareQuestions(base, { ...base, ...changes });
const asked = (changes: Partial<SentDefinition>, before: Partial<SentDefinition> = {}) =>
  compareQuestions({ ...built, parameters: [parameter], definition: { ...definition, ...before } }, { ...built, parameters: [parameter], definition: { ...definition, ...before, ...changes } });
const country = { alias: "orders", column: "country", operator: "equals" as const, operands: ["IT"] };

it("says what changed about a question", () => {
  expect(changed(written, {})).toEqual([]);
  expect(changed(written, { name: "Sales", description: "All", tags: ["b", "a"] })).toEqual(["Name changed from “Orders” to “Sales”", "Description added", "Tag “b” added", "Tag “a” added"]);
  expect(changed(written, { sql: "select 1\nfrom t\nwhere x" })).toEqual(["SQL changed: 2 lines added, 0 removed"]);
  expect(changed(written, { sql: "select 1\r" })).toEqual(["SQL changed: 1 line added, 1 removed"]);
  expect(changed(written, { connection_id: "c2", connection: { id: "c2", name: "Support" } })).toEqual(["Connection changed from “Shop” to “Support”"]);
});

it("says what changed about parameters", () => {
  const having = (before: Partial<QuestionContent["parameters"][number]>, after: Partial<QuestionContent["parameters"][number]>) =>
    compareQuestions({ ...written, parameters: [{ ...parameter, ...before }] }, { ...written, parameters: [{ ...parameter, ...after }] });
  expect(changed(written, { parameters: [parameter] })).toEqual(["Parameter city added"]);
  expect(having({}, { name: "town" })).toEqual(["Parameter town added", "Parameter city removed"]);
  expect(having({}, { type: "period", default_value: "last-7-days", required: true })).toEqual([
    "Parameter city: type changed from text to period", "Parameter city: default value set to Last 7 days", "Parameter city: now needs a value"]);
  expect(having({ default_value: "Rome" }, { multiple: true, default_values: ["Rome", "Oslo"] })).toEqual([
    "Parameter city: default value removed, which was “Rome”", "Parameter city: several values at once allowed", "Parameter city: default values set to “Rome”, “Oslo”"]);
  expect(having({}, { choices: { from: "values", values: [{ value: "Rome", label: "Rome" }] } })).toEqual(["Parameter city: list of values added"]);
  const second = { ...parameter, name: "land" };
  expect(compareQuestions({ ...written, parameters: [parameter, second] }, { ...written, parameters: [second, parameter] })).toEqual(["Order of the parameters changed"]);
});

it("says what changed about a chart", () => {
  const drawn = (before: Visualization, changes: Partial<Visualization>) => compareQuestions({ ...written, visualization: before }, { ...written, visualization: { ...before, ...changes } });
  expect(drawn(tableVisualization, chart)).toEqual(["Shown as Bar chart instead of Table", "Horizontal axis set to “month”", "Values of “total” added"]);
  expect(drawn(chart, { stacked: true, y_min: 0, decimals: 2, number_style: "percent", combine: "sum", number_suffix: " €" })).toEqual([
    "Rows for the same place changed from not combined to added up", "Stacking turned on", "Lowest value of the axis set to 0", "Style of numbers changed from automatic to percent", "Decimals set to 2", "Text after numbers set to “€”"]);
  expect(drawn(chart, { series: [{ column: "total", label: "Sales", color: 3 }] })).toEqual(["Values of “total”: name set to “Sales”", "Values of “total”: colour set to gold"]);
});

it("says what changed about what a built question asks", () => {
  expect(asked({ filters: [country] })).toEqual(["Filter on country added: is IT"]);
  expect(asked({ filters: [] }, { filters: [country] })).toEqual(["Filter on country removed: is IT"]);
  expect(asked({ filters: [{ ...country, operator: "in", operands: ["IT", "DE"] }] }, { filters: [country] })).toEqual(["Filter on country changed from “is IT” to “is any of IT, DE”"]);
  expect(asked({ filters: [{ alias: "orders", column: "country", operator: "equals", parameter: "city" }] }, { filters: [country] })).toEqual(["Filter on country changed from “is IT” to “is (asks for City)”"]);
  const second = { ...country, column: "state", operands: ["new"] };
  expect(asked({ filters: [second, country] }, { filters: [country, second] })).toEqual(["Order of the filters changed"]);
  expect(asked({ columns: [...(definition.columns ?? []), { alias: "", column: "", aggregate: "count" }] })).toEqual(["Column “Number of rows” added"]);
  expect(asked({ columns: [{ alias: "orders", column: "paid_at", time_bucket: "week" }, { alias: "orders", column: "total", aggregate: "sum", label: "Sales" }] })).toEqual([
    "Column “paid_at by month” changed to “paid_at by week”", "Column “Sum of total”: name set to “Sales”"]);
  expect(asked({ columns: [...(definition.columns ?? [])].reverse() })).toEqual(["Order of the columns changed"]);
  expect(asked({ sorts: [{ column: 1, descending: true }], row_limit: 1000, fill_periods: true })).toEqual(["Sorted by “Sum of total”, descending", "Limited to 1,000 rows", "Periods without rows are shown"]);
  const join = { type: "left" as const, left_alias: "orders", alias: "customers", schema: "crm", table: "customers", left_columns: ["customer_id"], right_columns: ["id"] };
  expect(asked({ joins: [join] })).toEqual(["Table “crm.customers” added"]);
  expect(asked({ joins: [{ ...join, type: "inner" }] }, { joins: [join] })).toEqual(["How the table “crm.customers” is joined changed"]);
});

const place = { x: 0, y: 0, width: 6, height: 4 };
const card = (id: string, changes: Partial<VersionCard> = {}): VersionCard => ({ ...place, id, kind: "question", status: "ready", title: "", question: { id: "q1", name: "Orders" }, mappings: [], ...changes });
const board: DashboardContent = { name: "Board", description: "", refresh_seconds: null, tags: [], filters: [], cards: [card("a")] };
const filter = { id: "f", name: "city", label: "City", type: "text" as const, default_value: null, locked: false };
const arranged = (before: Partial<DashboardContent>, after: Partial<DashboardContent>) => compareDashboards({ ...board, ...before }, { ...board, ...after });

it("says what changed about a dashboard", () => {
  expect(arranged({}, {})).toEqual([]);
  expect(arranged({}, { refresh_seconds: 60, filters: [filter] })).toEqual(["Automatic refresh set to every 60 seconds", "Filter City added"]);
  expect(arranged({ filters: [filter] }, { filters: [{ ...filter, default_value: "Rome", locked: true }] })).toEqual(["Filter City: default value set to “Rome”"]);
  expect(arranged({}, { cards: [card("a", { x: 6, width: 3 }), card("b", { kind: "text", title: "", body: "Hello" })] })).toEqual(["Card “Orders” moved and resized", "Text “Hello” added"]);
  expect(arranged({}, { cards: [card("a", { title: "Mine", mappings: [{ parameter: "town", filter: "city" }] })] })).toEqual(["Card “Orders”: title set to “Mine”", "Card “Orders”: filter city for town added"]);
  expect(arranged({}, { cards: [] })).toEqual(["Card “Orders” removed"]);
});

it("knows a filter that got another name", () => {
  const mapped = (name: string) => ({ filters: [{ ...filter, name }], cards: [card("a", { mappings: [{ parameter: "town", filter: name }] })] });
  expect(arranged(mapped("city"), mapped("place"))).toEqual(["Filter City: name in the address changed from “city” to “place”"]);
});

it("tells only the place of a card that somebody cannot see", () => {
  const hidden = { ...place, id: "a", kind: "question", status: "no_access" } as const;
  expect(arranged({ cards: [hidden] }, { cards: [{ ...hidden, y: 9 }] })).toEqual(["A card that you cannot see moved"]);
  expect(arranged({ cards: [hidden] }, { cards: [] })).toEqual(["A card that you cannot see removed"]);
  expect(lostCards({ ...board, cards: [hidden, card("b")] }, { ...board, cards: [] })).toEqual(["A card that you cannot see"]);
  // One that is there is only moved.
  expect(lostCards({ ...board, cards: [hidden] }, { ...board, cards: [hidden] })).toEqual([]);
});

it("names a setting that it has no words for", () => {
  expect(compareQuestions(written, { ...written, goal_line: 5 } as QuestionContent)).toEqual(["Setting “goal line” changed"]);
  expect(arranged({}, { cards: [{ ...card("a"), tab_id: "t" } as VersionCard] })).toEqual(["Card “Orders”: setting “tab id” changed"]);
});
