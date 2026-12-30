import { describe, expect, it } from "vitest";

import { hugeCatalog } from "../test/catalog";
import { growth, linear } from "../test/growth";
import type { Catalog, CatalogColumn, CatalogType } from "./catalog";
import { endOfStringAt, suggest, suggestCommon } from "./completion";

const types = {
  "1": { category: "enum", values: ["sad", "it's ok", "happy"] },
  "2": { category: "boolean" },
  "3": { category: "text", allowed: ["ch", "de"] },
  "4": { category: "text" },
  "5": { category: "number" },
  "6": { category: "array", element: "enum", values: ["sad", "it's ok", "happy"] },
  "7": { category: "enum", values: ["a\nb"] },
  "8": { category: "array", element: "text", allowed: ["ch", "de"] },
} satisfies Record<string, CatalogType>;

const names: Record<keyof typeof types, string> = {
  "1": "mood",
  "2": "boolean",
  "3": "country",
  "4": "text",
  "5": "integer",
  "6": "mood[]",
  "7": "lines",
  "8": "country[]",
};
const table = (name: string, columns: Record<string, keyof typeof types | [keyof typeof types, string[]]>) => ({
  name,
  kind: "table" as const,
  columns: Object.entries(columns).map(([column, of], index): CatalogColumn => {
    const [type, allowed] = typeof of === "string" ? [of, undefined] : of;
    return {
      name: column,
      position: index + 1,
      type: names[type],
      type_oid: Number(type),
      ...(allowed && { allowed }),
    };
  }),
});

const catalog: Catalog = {
  loaded_at: "",
  types,
  schemas: [
    {
      name: "public",
      tables: [
        table("orders", {
          status: ["4", ["new", "paid", "sent"]],
          mood: "1",
          active: "2",
          country: "3",
          note: "4",
          priority: ["5", ["1", "2", "-3"]],
          moods: "6",
          lines: "7",
          countries: "8",
          "Ship to": "3",
        }),
        table("people", { id: "5", country: "3", mood: "1", name: "4" }),
      ],
    },
    { name: "Stock", tables: [table("bins", { state: ["4", ["full", "empty"]] })] },
  ],
};

/** Where a text has a "|", which is not the operator "||". */
const cursor = (text: string) => text.search(/(?<!\|)\|(?!\|)/);
const withoutCursor = (text: string) => text.slice(0, cursor(text)) + text.slice(cursor(text) + 1);

/** The values where the text has a "|", or undefined if there is no list at all. */
function at(text: string): string[] | undefined {
  const found = suggest(withoutCursor(text), cursor(text), catalog);
  return found?.items
    .filter(({ kind }) => kind === "value")
    .toSorted((a, b) => (b.boost ?? 0) - (a.boost ?? 0))
    .map(({ label }) => label);
}

/** The text after accepting a value where it has a "|". */
function accept(text: string, label: string): string | undefined {
  const sql = text.replace("|", "");
  const found = suggest(sql, text.indexOf("|"), catalog);
  const item = found?.items.find((each) => each.label === label);
  return (
    found && item && sql.slice(0, found.from) + (item.prefix ?? "") + label + (item.suffix ?? "") + sql.slice(found.to)
  );
}

const statuses = ["new", "paid", "sent"];

describe("inside of quotes", () => {
  it.each([
    "select * from orders where status = '|'",
    "select * from orders where status = '|",
    "select * from orders where status = 'pa|'",
    "select * from orders where status = 'pa|id'",
    "select * from orders where status='|'",
    "select * from orders where status <> '|'",
    "select * from orders where status != '|'",
    "select * from orders where not status = '|'",
    "select * from orders where note = 'x' and (active or status = '|')",
    "select * from orders where status is distinct from '|'",
    "select * from orders where (status is not distinct from '|')",
    "select * from orders where status in ('|')",
    "select * from orders where status in ('|",
    "select * from orders where status not in ('|')",
    "select * from orders where status = any (array['|'])",
    "select * from orders where status <> all(array['|'])",
    "select case status when '|' then 1 end from orders",
    "select case when active then case status when '|' then 1 end end from orders",
    "select '|' = status from orders",
    "select * from orders where '|' = status and active",
    "select * from orders where ('|' = orders.status)",
    "select status = '|' from orders",
    "select count(*) filter (where status = '|') from orders",
    "select status, count(*) from orders group by status having status = '|'",
    "update orders set status = '|'",
    "update orders set note = 'x', status = '|' where active",
    "delete from orders where status = '|'",
    "select 1; select * from orders where status = '|'; select 2",
    "select * from orders -- it's\nwhere /* ' */ status = '|'",
    "select * from orders where \"status\" = '|'",
    "SELECT * FROM ORDERS WHERE STATUS = '|'",
    "select * from orders where note = E'it\\'s' and status = '|'",
  ])("are suggested in %j", (text) => {
    expect(at(text)).toEqual(statuses);
  });

  it.each([
    ["an alias", "select * from orders o where o.status = '|'"],
    ["a schema", "select * from public.orders where public.orders.status = '|'"],
    ["a join", "select * from people p join orders o on o.note = p.name and o.status = '|'"],
    ["the condition of a join", "select * from people p join orders o on o.status = '|'"],
    ["the query around", "select * from orders o where exists (select from people p where o.status = '|')"],
    ["a subquery", "select * from (select status from orders) x where status = '|'"],
    ["another name in a subquery", "select * from (select o.status as state from orders o) x where x.state = '|'"],
    ["every column of a subquery", "select * from (select * from orders) x where x.status = '|'"],
    ["WITH", "with recent as (select o.*, 1 as one from orders o) select * from recent where status = '|'"],
    [
      "the names of WITH",
      "with recent (a, b) as (select note, status from orders) select * from recent r where r.b = '|'",
    ],
    [
      "two queries of WITH",
      "with a as (select status from orders), b as (select status as s from a) select * from b where s = '|'",
    ],
    ["the names of an alias", "select * from orders o (state) where state = '|'"],
  ])("follow %s", (_, text) => {
    expect(at(text)).toEqual(statuses);
  });

  it.each([
    "select * from orders where note = '|'",
    "select * from orders where status like '|'",
    "select * from orders where status ilike '|%'",
    "select * from orders where status > '|'",
    "select * from orders where status ~ '|'",
    "select * from orders where status || '|'",
    "select * from orders where note || status = '|'",
    "select * from orders where lower(status) = '|'",
    "select * from orders where status::text = '|'",
    "select * from orders where status = 'new' or '|'",
    "select * from orders where status = '' || '|'",
    "select * from orders where status = lower('|')",
    "select * from orders where status = any ('|')",
    "select * from orders where status in (select '|')",
    "select * from orders where status in ('new' '|')",
    "select * from orders where (status, note) = ('|')",
    "select * from orders where status between '|' and 'b'",
    "select case when active then '|' end from orders",
    "select case status when 'new' then '|' end from orders",
    "select case when '|' then 1 end from orders",
    "select '|' as status from orders",
    "select '|' || status from orders",
    "select '|' = status || note from orders",
    "select '|' = status::text from orders",
    "select '|' = lower(status) from orders",
    "select * from orders where status = 'new'|",
    "select * from orders where status = ''|",
    "select * from orders where status = E'|'",
    "select * from orders where status = U&'|'",
    "select * from orders where status = $$|$$",
    "select * from orders where status = $a$|$a$",
    "select * from orders -- status = '|'",
    "select * from orders where active = '|'",
    "select * from orders where priority = '|'",
    "select * from orders where lines = '|'",
    "select * from orders where nothing = '|'",
    "select * from nowhere where status = '|'",
    "select * from people where status = '|'",
    "select status = '|'",
    "insert into orders (status) values ('|')",
    // The values of the other part are not known.
    "select * from (select status from orders union select note from orders) x where status = '|'",
    "select * from (select max(status) as status from orders) x where status = '|'",
    "select * from (select lower(status) status from orders) x where status = '|'",
  ])("are not suggested in %j", (text) => {
    expect(at(text) ?? []).toEqual([]);
  });

  it("have those of the type in their order, and only once a doubled quote", () => {
    expect(at("select * from orders where mood = '|'")).toEqual(["sad", "it''s ok", "happy"]);
    expect(at("select * from people where country = '|'")).toEqual(["ch", "de"]);
    expect(at("select * from orders where \"Ship to\" = '|'")).toEqual(["ch", "de"]);
    expect(at("select * from \"Stock\".bins where state = '|'")).toEqual(["full", "empty"]);
  });

  it("are the elements of an array", () => {
    const moods = ["sad", "it''s ok", "happy"];
    expect(at("select * from orders where '|' = any (moods)")).toEqual(moods);
    expect(at("select * from orders where moods @> array['|']::mood[]")).toEqual(moods);
    expect(at("select * from orders where moods && array['sad', '|']::mood[]")).toEqual(["it''s ok", "happy", "sad"]);
    expect(at("select * from orders where moods = '|'")).toBeUndefined();
    expect(at("select * from orders where '|' = any (countries)")).toEqual(["ch", "de"]);
    expect(at("select * from orders where countries = '|'")).toBeUndefined();
    expect(at("select * from orders where countries = |")).toEqual([]);
    expect(at("select * from orders where '|' = any (status)")).toBeUndefined();
  });

  it("come last if the list has them already", () => {
    expect(at("select * from orders where status in ('new', '|')")).toEqual(["paid", "sent", "new"]);
    expect(at("select * from orders where status in ('|', 'paid', 'sent')")).toEqual(["new", "paid", "sent"]);
    expect(at("select * from orders where status = any (array['sent', '|', 'new'])")).toEqual(["paid", "new", "sent"]);
    expect(at("select * from orders where mood in ('it''s ok', '|')")).toEqual(["sad", "happy", "it''s ok"]);
    expect(at("select * from orders where status = 'new' or status = '|'")).toEqual(statuses);
  });

  it("get the quote that ends them, but not twice", () => {
    expect(accept("select * from orders where status = '|'", "paid")).toBe(
      "select * from orders where status = 'paid'",
    );
    expect(accept("select * from orders where status = '|", "paid")).toBe("select * from orders where status = 'paid'");
    expect(accept("select * from orders where status = 'p|ai' and active", "paid")).toBe(
      "select * from orders where status = 'paid' and active",
    );
    expect(accept("select * from orders where mood = 'it|'", "it''s ok")).toBe(
      "select * from orders where mood = 'it''s ok'",
    );
    expect(accept("select * from orders where mood = 'it''|s'", "it''s ok")).toBe(
      "select * from orders where mood = 'it''s ok'",
    );
  });

  it("leave what follows a quote that is still open", () => {
    expect(accept("select * from orders where status = '| and note = 'x'", "paid")).toBe(
      "select * from orders where status = 'paid' and note = 'x'",
    );
    expect(accept("select * from orders where status in ('new', '|)", "paid")).toBe(
      "select * from orders where status in ('new', 'paid')",
    );
    expect(accept("select case when status = '| then 'a' else 'b' end from orders", "paid")).toBe(
      "select case when status = 'paid' then 'a' else 'b' end from orders",
    );
    expect(accept("select * from orders where status = 'pa|id' and note = 'it", "sent")).toBe(
      "select * from orders where status = 'sent' and note = 'it",
    );
  });

  it.each([
    // The apostrophe in the comment makes the quotes even, so the string seems to end in front of bob.
    [
      "on the next line",
      "select * from orders where status = '|\nand note = 'bob' -- it's",
      "\nand note = 'bob' -- it's",
    ],
    [
      "with another line break",
      "select * from orders where status = '|\r\nand note = 'bob' -- it's",
      "\r\nand note = 'bob' -- it's",
    ],
    [
      "on the next line, without a comment",
      "select * from orders where status = '|\nand note = 'bob'",
      "\nand note = 'bob'",
    ],
    ["in the lines of a string", "select * from orders where status = '|one\ntwo'", "one\ntwo'"],
    [
      "on the same line",
      "select * from orders where status = '| and note = 'bob' -- it's",
      " and note = 'bob' -- it's",
    ],
    [
      "behind a type",
      "select * from orders where status = '| and note > text 'bob' -- it's",
      " and note > text 'bob' -- it's",
    ],
    [
      "behind a word",
      "select * from orders where status = '| or note like 'b' or note = 'it",
      " or note like 'b' or note = 'it",
    ],
    [
      "with a second open quote",
      "select * from orders where status = '| or note = 'bob' or note = 'it",
      " or note = 'bob' or note = 'it",
    ],
    ["in the same list", "select * from orders where status in ('|,'b') -- it's", ",'b') -- it's"],
    ["without spaces", "select * from orders where status='|)or(note='b' -- it's", ")or(note='b' -- it's"],
  ])("keep the SQL that follows an open quote %s", (_, text, rest) => {
    const before = text.slice(0, text.indexOf("|"));
    expect(accept(text, "paid")).toBe(`${before}paid'${rest}`);
    expect(endOfStringAt(before + rest, before.length)).toBe(before.length);
  });

  it.each([
    "'not| in'",
    "'100| %' and active",
    "'a| +'",
    "'new| york' -- Bob's shop",
    "'new| york'\n-- it's",
    "'new| york' and note = 'it",
    "'pa|id' -- it's",
    "'|a.' or active",
  ])("replace all of a string that is closed: %s", (string) => {
    const [start = "", rest = ""] = string.split("|");
    const text = `select * from orders where status = ${start}`;
    const end = text.length + rest.lastIndexOf("'", rest.search(/' |'\n|'$/) + 1) + 1;
    expect(endOfStringAt(text + rest, text.length)).toBe(end);
  });

  it("replace a value with spaces", () => {
    expect(accept("select * from orders where status = '|not yet' and note = 'x'", "paid")).toBe(
      "select * from orders where status = 'paid' and note = 'x'",
    );
    expect(accept("select * from orders where status = 'not| yet'", "paid")).toBe(
      "select * from orders where status = 'paid'",
    );
  });

  it("are not those of a column in another line", () => {
    expect(at("select * from orders where status = 'new\nand note = '|")).toBeUndefined();
    expect(at("select * from orders where status = 'new\nand note = |'x' -- it's")).toBeUndefined();
  });

  it("say where they come from", () => {
    const info = (text: string) => suggest(withoutCursor(text), cursor(text), catalog)?.items[0]?.info;
    expect(info("select * from orders where status = '|'")).toBe("Allowed by a check of the table orders");
    expect(info("select * from orders where mood = '|'")).toBe("Allowed by the type mood");
    expect(info("select * from orders where country = '|'")).toBe("Allowed by the type country");
  });
});

describe("before a quote", () => {
  it.each([
    "select * from orders where status = |",
    "select * from orders where status = pa|",
    "select * from orders where status is distinct from |",
    "select * from orders where status in (|)",
    "select * from orders where status = any (array[|])",
    "select case status when | then 1 end from orders",
  ])("are written with quotes in %j", (text) => {
    expect(at(text)).toEqual(["'new'", "'paid'", "'sent'"]);
  });

  it("keep everything else that can be there", () => {
    const sql = "select * from orders where status = ";
    const kinds = new Set(suggest(sql, sql.length, catalog)?.items.map(({ kind }) => kind));
    expect([...kinds]).toEqual(["value", "keyword", "function", "column", "source"]);
  });

  it("are true and false without quotes, once and in the case of the query", () => {
    const all = (text: string) =>
      suggest(text, text.length, catalog)?.items.filter(({ label }) => /^(true|false)$/i.test(label));
    expect(all("select * from orders where active = ")?.map(({ label, kind }) => [label, kind])).toEqual([
      ["true", "value"],
      ["false", "value"],
    ]);
    expect(all("SELECT * FROM orders WHERE active IS DISTINCT FROM ")?.map(({ label }) => label)).toEqual([
      "TRUE",
      "FALSE",
    ]);
  });

  it("are numbers without quotes", () => {
    expect(at("select * from orders where priority in (1, |)")).toEqual(["2", "-3", "1"]);
  });

  it.each([
    "select * from orders where note = |",
    "select * from orders where status |",
    "select * from orders where status > |",
    "select * from orders where |",
    "select | from orders",
    "select * from orders where status = 'new' and |",
    'select * from orders where status = "p|',
  ])("are not suggested in %j", (text) => {
    expect(at(text) ?? []).toEqual([]);
  });

  it("do not follow the name of a table", () => {
    expect(at("select * from orders o where o.status = o.|")).toEqual([]);
  });
});

describe("values that only the data has", () => {
  /** What the text becomes with each value that was found for the column, or undefined if nobody looks for them. */
  const common = (text: string, ...values: string[]) => {
    const [sql, position] = [withoutCursor(text), cursor(text)];
    const found = suggest(sql, position, catalog);
    const column = found?.unknown?.origin.column.name;
    const items = found && suggestCommon(found, values, catalog)?.items;
    return column === undefined
      ? undefined
      : [column, ...(items ?? []).map(({ label, suffix = "" }) => label + suffix)];
  };

  it("are looked for where the schema has none", () => {
    expect(common("select * from orders where note = '|'", "a", "it's")).toEqual(["note", "a'", "it''s'"]);
    expect(common("select * from orders where note = |", "a", "it's")).toEqual(["note", "'a'", "'it''s'"]);
    expect(common("select * from people where id in (|)", "1", "2")).toEqual(["id", "1", "2"]);
    expect(common("select * from (select name as n from people) x where n <> '|'", "a")).toEqual(["name", "a'"]);
    expect(common("select * from orders where note = '|'", "a\nb")).toEqual(["note"]);
  });

  it.each([
    "select * from orders where status = '|'",
    "select * from orders where mood = |",
    "select * from orders where active = |",
    "select * from people where id = '|'",
    "select * from orders where note like '|'",
    "select * from orders where note || '|'",
    "select * from orders where '|' = any (moods)",
    "select lower(note), '|' from orders",
  ])("are not looked for in %j", (text) => {
    expect(common(text)).toBeUndefined();
  });

  it("put those of the list last and say where they come from", () => {
    const sql = "select * from orders where note in ('b', '";
    const found = suggest(sql, sql.length, catalog);
    const items = (found && suggestCommon(found, ["a", "b", "c"], catalog)?.items) ?? [];
    expect(items.toSorted((a, b) => (b.boost ?? 0) - (a.boost ?? 0)).map(({ label }) => label)).toEqual([
      "a",
      "c",
      "b",
    ]);
    expect(items[0]?.info).toMatch(/^One of the most common values/);
  });
});

it("suggests nothing without a catalog", () => {
  expect(suggest("select * from orders where status = ''", 37)).toBeUndefined();
});

it("suggests values in a time that grows with the size of the schema and of the query", () => {
  const inHuge = (tables: number, conditions: number) => {
    const huge = hugeCatalog(tables);
    const valued: Catalog = { ...huge, types: { "25": { category: "text", allowed: ["a", "b"] } } };
    const sql = `select * from table_1 a join table_2 b on a.column_1 = b.column_1 where ${"a.column_2 = 'a' and ".repeat(conditions)} b.column_3 in ('a', '`;
    expect(suggest(sql, sql.length, valued)?.items).toHaveLength(2);
    return () => {
      for (let run = 0; run < 20; run++) {
        suggest(sql, sql.length, valued);
      }
    };
  };
  expect(growth((tables) => inHuge(tables, 10), 100, 400)).toBeLessThan(linear);
  expect(growth((conditions) => inHuge(10, conditions), 100, 400)).toBeLessThan(linear);
});
