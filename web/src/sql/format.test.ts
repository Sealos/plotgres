import { describe, expect, it, onTestFinished, vi } from "vitest";

import { cursorAfterFormat, formatSql } from "./format";
import cases from "./parameter-cases.json";
import { findParameters } from "./parameters";

async function format(sql: string): Promise<string> {
  const result = await formatSql(sql);
  if (!result.ok) {
    throw new Error(result.message);
  }
  return result.sql;
}

describe("formatSql", () => {
  it("lays out a query", async () => {
    expect(await format("select id,total from orders where total>{{ minimum }} order by id")).toBe(
      "select\n  id,\n  total\nfrom\n  orders\nwhere\n  total > {{ minimum }}\norder by\n  id",
    );
  });

  it.each([
    "select $f$ begin  {{x}};\n   end $f$, $$it's$$",
    "select 'a  b', E'it\\'s  {{no}}', U&'\\0041' /* a  /* nested */ comment */",
    "select 1 -- why  {{not}}\n, 2",
    'select "Order  Date", o."{{x}}"::date from orders o',
    "select a->'b'->>'c', d #>> '{e,f}', g @> '[1]', h ? 'i', j ?| array['k'] from t",
    "select {{a}}::int, {{ b }} between {{c}} and {{a}}",
    "select a::int from t where a=-1 or b*-1>=+2",
    "select 1 from t where true [[ and a = {{a}} ]] [[and b[1] = any({{b}}) -- why\n]] order by array[[1,{{a}}]] [[, {{a}}]]",
    "select a[1:2], b || c, d !~* 'e', 1.5e-3 from t",
    "with x as materialized (select 1) select count(*) filter (where a) over (partition by b) from x",
  ])("changes only space in %j", async (sql) => {
    const formatted = await format(sql);
    const bare = (text: string) => text.replace(/\s/g, "");
    expect(bare(formatted)).toBe(bare(sql));
    expect(await format(formatted)).toBe(formatted);
  });

  it.each(["$f$ begin  {{x}};\n   end $f$", "'a  b\n  c'", '"a  b"'])("keeps the space inside of %j", async (text) => {
    expect(await format(`select ${text} from t`)).toContain(text);
  });

  it.each(["select (1", "select 'abc", "select * from t where )", "select {{a.b}}"])(
    "refuses %j with a reason",
    async (sql) => {
      expect(await formatSql(sql)).toMatchObject({
        ok: false,
        message: expect.stringContaining("Not formatted") as string,
      });
    },
  );

  it("lays out what is in an optional part like the rest", async () => {
    expect(await format("select id from orders where paid [[ and total>{{minimum}} ]] order by id")).toMatch(
      /^select\n {2}id\nfrom\n {2}orders\nwhere\n {2}paid\s+\[\[\s+and total > \{\{minimum\}\}\s+\]\]\s+order by\n {2}id$/,
    );
  });

  it("does not take a comment for an optional part", async () => {
    expect(await formatSql("select 1 /*[[*/ [[ , {{a}} ]]")).toMatchObject({ ok: false });
  });

  it("keeps strings that continue on the next line apart", async () => {
    expect(await formatSql("select 'a'\n'b'")).toMatchObject({ ok: false });
  });

  it("says so if the formatter cannot be loaded", async () => {
    onTestFinished(() => {
      vi.doUnmock("./formatter");
    });
    vi.resetModules();
    vi.doMock("./formatter", () => {
      throw new Error("Failed to fetch dynamically imported module");
    });
    const { formatSql: formatOffline } = await import("./format");
    expect(await formatOffline("select 1")).toMatchObject({
      ok: false,
      message: expect.stringContaining("could not be loaded") as string,
    });
  });

  it("never changes the parameters of a query", async () => {
    for (const { sql } of cases.cases) {
      const result = await formatSql(sql);
      if (result.ok) {
        const names = (text: string) => findParameters(text).uses.map(({ name }) => name);
        expect(names(result.sql)).toEqual(names(sql));
        const parts = (text: string) => findParameters(text).parts.map((part) => part.names);
        expect(parts(result.sql)).toEqual(parts(sql));
      }
    }
  });
});

it("keeps the cursor behind the same characters", () => {
  const before = "select a,b from t";
  const after = "select\n  a,\n  b\nfrom\n  t";
  expect(after.slice(0, cursorAfterFormat(before, before.indexOf(" from"), after))).toBe("select\n  a,\n  b");
  expect(cursorAfterFormat(before, 0, after)).toBe(0);
});
