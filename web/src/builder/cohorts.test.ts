import { describe, expect, it } from "vitest";

import { compareQuestions } from "../versions/question";
import { cohortChart, cohortsAs, tableVisualization, toVisualization } from "../questions/visualization";
import { emptyBuilderDraft, redefine } from "../questions/draft";
import type { Catalog } from "../sql/catalog";
import {
  changeSource,
  type Cohort,
  type Definition,
  fromSent,
  guessCohort,
  removeJoin,
  startCohort,
  startWith,
  stopCohort,
  type Tables,
  tablesOf,
} from "./definition";
import { stepsOf } from "./words";

const column = (name: string, type: string, oid: number) => ({ name, type, type_oid: oid, nullable: false });
const catalog = {
  schemas: [
    {
      name: "shop",
      tables: [
        {
          name: "orders",
          kind: "table",
          columns: [
            column("id", "integer", 23),
            column("customer_id", "integer", 23),
            column("ordered_at", "timestamp", 1114),
            column("country", "text", 25),
          ],
          primary_key: ["id"],
        },
        {
          name: "purchases",
          kind: "table",
          columns: [column("customer_id", "integer", 23), column("ordered_at", "timestamp", 1114)],
        },
        { name: "countries", kind: "table", columns: [column("name", "text", 25)] },
      ],
    },
  ],
  types: { 23: { category: "number" }, 1114: { category: "timestamp" }, 25: { category: "text" } },
} as unknown as Catalog;
const [orders, purchases, countries] = catalog.schemas[0]?.tables ?? [];
if (orders === undefined || purchases === undefined || countries === undefined) {
  throw new Error("The tables are above");
}
const tables = (definition: Definition): Tables => tablesOf(catalog, definition);
const guess = (definition: Definition) =>
  guessCohort(definition, tables(definition), (field) => ({
    sortable: true,
    ...(tables(definition).category(field) === "timestamp" ? { time_buckets: ["week", "month"] } : {}),
  }));
const list = startWith("shop", orders);
const cohort: Cohort = {
  who: { alias: "orders", column: "customer_id" },
  time: { alias: "orders", column: "ordered_at" },
  period: "month",
  periods: 12,
};
const asked = startCohort(list, cohort);

describe("cohorts in the builder", () => {
  it("start with the columns that most likely say who and when", () => {
    expect(guess(list)).toEqual(cohort);
    expect(guess(startWith("shop", countries))).toBeUndefined();
  });

  it("have no columns, and the rows come back after them", () => {
    expect(asked).toMatchObject({ columns: [], sorts: [], row_limit: 0, cohort });
    expect(fromSent(JSON.parse(JSON.stringify(asked)) as Definition)).toEqual(asked);
    const back = stopCohort(asked, tables(asked));
    expect(back).toEqual(list);
    expect(JSON.stringify(back)).toBe(JSON.stringify(list));
  });

  it("work with a list in place of a table and in a filter", () => {
    const withList = {
      ...asked,
      joins: [
        {
          type: "inner",
          left_alias: "orders",
          alias: "vip",
          schema: "",
          table: "",
          list: "vip",
          left_columns: ["customer_id"],
          right_columns: ["id"],
        },
      ],
      filters: [
        { alias: "orders", column: "ordered_at", operator: "in", values: [], list: "days", list_column: "day" },
      ],
    } as unknown as Definition;
    const back = fromSent(JSON.parse(JSON.stringify(withList)) as Definition);
    expect(back.joins[0]?.list).toBe("vip");
    expect(back.filters[0]).toMatchObject({ list: "days", list_column: "day" });
    expect(back.cohort).toEqual(cohort);
    expect(removeJoin(withList, 0, tables(withList)).cohort).toEqual(cohort);
    const fromList = { ...withList, cohort: { ...cohort, who: { alias: "vip", column: "id" } } };
    expect(removeJoin(fromList, 0, tables(fromList)).cohort).toBeUndefined();
  });

  it("follow another table that has the same columns, and end with the table of who or when", () => {
    expect(changeSource(asked, "shop", purchases, tables(asked)).cohort).toMatchObject({
      who: { alias: "purchases" },
      time: { alias: "purchases" },
    });
    expect(changeSource(asked, "shop", countries, tables(asked)).cohort).toBeUndefined();
    const joined: Definition = {
      ...asked,
      joins: [
        {
          alias: "countries",
          schema: "shop",
          table: "countries",
          type: "left",
          left_alias: "orders",
          left_columns: ["country"],
          right_columns: ["name"],
        },
      ],
    };
    expect(removeJoin(joined, 0, tables(joined)).cohort).toEqual(cohort);
    const byCountry = { ...joined, cohort: { ...cohort, who: { alias: "countries", column: "name" } } };
    expect(removeJoin(byCountry, 0, tables(byCountry))).toEqual(list);
  });

  it("change the chart with them", () => {
    const draft = { ...emptyBuilderDraft, definition: list };
    const drawn = redefine(draft, asked);
    expect(drawn).toMatchObject({ chart: cohortChart, showAs: "chart" });
    expect(redefine({ ...draft, ...drawn }, { ...asked, cohort: { ...cohort, period: "week" } }).chart).toEqual(
      cohortChart,
    );
    expect(redefine({ ...draft, ...drawn }, list)).toMatchObject({ chart: undefined, showAs: "table" });
  });

  it("become a pivot table that adds no percents up", () => {
    expect(toVisualization(cohortsAs("pivot"), tableVisualization)).toMatchObject({
      x_column: "cohort",
      group_column: "periods_later",
      show_totals: false,
    });
  });

  it("have words for people", () => {
    expect(stepsOf(asked)).toEqual([
      { step: "Table", does: "orders" },
      { step: "Retention (cohorts)", does: "customer_id, by the month of ordered_at, 12 months" },
    ]);
    const content = (definition: Definition) =>
      ({ definition, parameters: [], visualization: tableVisualization }) as unknown as Parameters<
        typeof compareQuestions
      >[0];
    expect(compareQuestions(content(asked), content({ ...asked, cohort: { ...cohort, period: "week" } }))).toEqual([
      "Retention (cohorts) changed from “customer_id, by the month of ordered_at, 12 months” to “customer_id, by the week of ordered_at, 12 weeks”",
    ]);
  });
});
