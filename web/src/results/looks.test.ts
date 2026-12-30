import { describe, expect, it } from "vitest";

import type { RuleColor, RuleOperator, TableColumn, TableLink } from "../api/types";
import { createFormat, type DateStyle } from "../charts/format";
import { plainColumn } from "../questions/tableColumns";
import { addressOf, arrange, arrangement, type Cell, colorOf, isTemplate, viewOf } from "./looks";
import { resultFromColumns, type Value } from "./resultSet";
import saved from "./tableCases.json";

// Reports and Excel files are made by the server. The tests of internal/questions have the same cases.
interface Cases {
  orders: readonly {
    name: string;
    columns: readonly string[];
    settings: readonly { column: string; hidden?: boolean }[];
    shown: readonly string[];
  }[];
  links: readonly { name: string; url: string; type?: string; value: Value; address: string }[];
  filters: readonly {
    name: string;
    filters: readonly { name?: string; type?: "text" | "date" | "boolean"; column: string }[];
    type?: string;
    value: Value;
    address: string;
  }[];
  colors: readonly {
    type: string;
    rule: readonly [RuleOperator, string];
    yes: readonly Value[];
    no: readonly Value[];
  }[];
  dates: readonly { style: DateStyle; text: string; written: string }[];
}
const cases = saved as unknown as Cases;

const link = (changes: Partial<TableLink>): TableLink => ({
  kind: "url",
  url: "",
  dashboard_id: null,
  dashboard_name: null,
  filters: [],
  ...changes,
});
const others =
  (own: Cell) =>
  (name: string): Cell | undefined =>
    ({ v: own, other: { text: "o 1", type: "text" }, nothing: { text: null, type: "text" } })[name];

it.each(cases.orders)("arranges $name", ({ columns, settings, shown }) => {
  expect(
    arrange(
      columns,
      settings.map((each) => ({ ...plainColumn(each.column), ...each })),
    ).map(({ position }) => columns[position]),
  ).toEqual(shown);
});

describe("links", () => {
  it.each(cases.links)("knows where this leads: $name", ({ url, type = "text", value, address }) => {
    const own = { text: value, type };
    expect(addressOf(link({ url }), own, others(own)) ?? "").toBe(address);
  });

  it.each(cases.filters)("gives a filter $name", ({ filters, type = "text", value, address }) => {
    const own = { text: value, type };
    const to = link({
      kind: "dashboard",
      dashboard_id: "7d",
      dashboard_name: "Orders",
      filters: filters.map((filter) => ({ filter_id: "f", ...filter })),
    });
    expect(addressOf(to, own, others(own)) ?? "").toBe(address);
  });

  it("leads to no dashboard that cannot be opened", () => {
    const own = { text: "x", type: "text" };
    expect(addressOf(link({ kind: "dashboard", dashboard_id: "7d" }), own, others(own))).toBeUndefined();
  });

  it.each([
    "{{v}}",
    "javascript:alert(1)",
    "https:{{v}}",
    "https://{{v}}/",
    "https://example.org{{v}}",
    "https://a@example.org/",
    "//example.org",
    "/\\example.org",
    "https://example.org/../a",
    "https://",
  ])("takes no address like %s, also if it was saved", (url) => {
    const own = { text: "example.org", type: "text" };
    expect(isTemplate(url)).toBe(false);
    expect(addressOf(link({ url }), own, others(own))).toBeUndefined();
  });
});

it.each(cases.colors)("colours $type if $rule", ({ type, rule: [operator, value], yes, no }) => {
  const settings: TableColumn = { ...plainColumn("x"), colors: [{ operator, value, color: "red" }] };
  const colors = (values: readonly Value[]): (RuleColor | undefined)[] =>
    values.map((text) => colorOf(settings, { text, type }));
  expect(colors(yes)).toEqual(yes.map(() => "red"));
  expect(colors(no)).toEqual(no.map(() => undefined));
});

it.each(cases.dates)("writes $text as $written", ({ style, text, written }) => {
  expect(createFormat({ dates: style }, "en-GB").date(text, text.includes(":") && !text.includes(" 00:00:00"))).toBe(
    written,
  );
});

it("keeps the values of a row together when it is sorted", () => {
  const result = resultFromColumns(
    [
      { name: "id", type: "integer" },
      { name: "city", type: "text" },
    ],
    [
      ["1", "2"],
      ["Rome", "Bern"],
    ],
  );
  const settings = [
    { ...plainColumn("city"), link: link({ url: "https://example.org/{{id}}" }) },
    { ...plainColumn("id"), hidden: true },
  ];
  const view = viewOf(result, arrangement(result.columns, settings), { column: 1, descending: false });
  expect([view.columns.length, view.value(0, 0), view.link(0, 0), view.value(1, 0), view.link(1, 0)]).toEqual([
    1,
    "Bern",
    "https://example.org/2",
    "Rome",
    "https://example.org/1",
  ]);
});
