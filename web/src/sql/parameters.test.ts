import { describe, expect, it } from "vitest";

import { growth, linear } from "../test/growth";
import cases from "./parameter-cases.json";
import required from "./requiredCases.json";
import {
  declarationsFor,
  findParameters,
  nullsIn,
  type ParameterDeclaration,
  problemWithValue,
  resolveParameters,
} from "./parameters";
import { charactersBefore, tokenize } from "./tokens";

/** What the server does before it runs a query, if these parameters have no value. */
function bind(sql: string, without: readonly string[] = []) {
  const { uses, parts } = findParameters(sql);
  const left = parts.filter((part) => part.names.some((name) => without.includes(name)));
  const names: string[] = [];
  const edits = [
    ...left.map(({ from, to }) => ({ from, to, text: () => " " })),
    ...parts
      .filter((part) => !left.includes(part))
      .flatMap(({ from, to }) => [
        { from, to: from + 2, text: () => "  " },
        { from: to - 2, to, text: () => "  " },
      ]),
    ...uses
      .filter(({ from }) => !left.some((part) => part.from < from && from < part.to))
      .map(({ name, side, from, to }) => ({
        from,
        to,
        text: () => {
          const key = side === undefined ? name : `${name}.${side}`;
          if (!names.includes(key)) {
            names.push(key);
          }
          return `$${String(names.indexOf(key) + 1)}`;
        },
      })),
  ].sort((a, b) => a.from - b.from);
  let bound = "";
  let end = 0;
  for (const { from, to, text } of edits) {
    bound += sql.slice(end, from) + text();
    end = to;
  }
  return { bound: bound + sql.slice(end), parameters: names };
}

describe("the grammar of parameters", () => {
  it.each(cases.cases)("$name", ({ sql, bound, parameters, malformed, optional = [], without = [], lists = [] }) => {
    const found = findParameters(sql);
    expect(found.malformed.map(({ from }) => charactersBefore(sql, from))).toEqual(malformed ?? []);
    if (malformed === undefined) {
      expect(bind(sql)).toEqual({ bound, parameters });
      expect([...new Set(found.lists.map(({ name }) => name))]).toEqual(lists);
      expect(found.parts.map(({ from, to }) => [charactersBefore(sql, from), charactersBefore(sql, to)])).toEqual(
        optional,
      );
      for (const { names, ...left } of without) {
        expect(bind(sql, names)).toEqual(left);
      }
    }
  });
});

it("knows which parameters are NULL in what runs", () => {
  const sql = "select {{a}} [[ , {{b}} ]] [[ , {{c}} ]], {{c}}, {{d}}";
  expect(nullsIn(sql, { a: null, b: null, c: null, d: "x" })).toEqual(["a", "c"]);
});

it("reads a string before a long comment without trying it in many ways", () => {
  for (const dash of ["-", "-- "]) {
    const comment = dash.repeat(5000);
    expect(findParameters(`select E'a' ${comment}\nfrom t {{a}}`).uses).toHaveLength(1);
    expect(findParameters(`select {{a}}, E'a' ${comment}`).uses).toHaveLength(1);
    expect(growth((size) => () => findParameters(`select {{a}}, E'a' ${dash.repeat(size)}`))).toBeLessThan(linear);
  }
});

it.each([
  "+",
  "+-",
  "=",
  "@",
  "<+",
  "{",
  "{{",
  "{{ ",
  "{{a",
  "}}",
  "[",
  "[[",
  "]",
  "]]",
  "[[{{a}}]]",
  "array[[",
  "$",
  "$a",
  "$a ",
  "'",
  '"',
  '""',
  "\\",
  "E'a' ",
  "E'a'\n",
  "E'a'\n--",
  "/*",
  "*/",
  "-- \n",
  ".",
  "1.",
  "1e",
  "_",
  "é",
  " ",
  "\n",
  "(",
  "::",
])("reads many %j in a time that grows with their number", (part) => {
  expect(
    growth((size) => {
      const sql = `select ${part.repeat(size)}`;
      return () => findParameters(`${sql} {{a}}`);
    }),
  ).toBeLessThan(linear);
});

it("reads the signs at the end of an operator one by one, however many they are", () => {
  const signs = (sql: string) => tokenize(sql).map(({ text }) => text);
  expect(signs("1*++2")).toEqual(["1", "*", "+", "+", "2"]);
  expect(signs("1 @-+ 2")).toEqual(["1", "@-+", "2"]);
  expect(signs("+-+/* - */+")).toEqual(["+", "-", "+", "/* - */", "+"]);
  expect(signs(`${"+".repeat(100)}@`)).toHaveLength(1);
  expect(signs("+".repeat(100))).toEqual(Array.from({ length: 100 }, () => "+"));
});

const declaration = (name: string, changes: Partial<ParameterDeclaration> = {}): ParameterDeclaration => ({
  name,
  label: "",
  type: "text",
  defaultValue: null,
  required: false,
  ...changes,
});

describe("declarationsFor", () => {
  it("follows the text and keeps what was declared", () => {
    const since = declaration("since", { type: "date", label: "Since" });
    expect(declarationsFor("select {{status}}, {{since}}, {{status}}", [since, declaration("old")])).toEqual([
      declaration("status"),
      since,
    ]);
  });
});

// TestRelax in internal/parameters reads the same cases.
it.each(required)("requires no parameter that is only in optional parts: $sql", ({ sql, required: names }) => {
  const declared = declarationsFor(
    sql,
    ["a", "b"].map((name) => declaration(name, { required: true })),
  );
  expect(declared.filter((each) => each.required).map(({ name }) => name)).toEqual(names);
  expect(declared).toEqual(declared.map(({ name }) => declaration(name, { required: names.includes(name) })));
});

it("takes a parameter with two sides for a period", () => {
  expect(declarationsFor("select {{day.start}}, {{other}}", [])).toEqual([
    declaration("day", { type: "period" }),
    declaration("other"),
  ]);
});

describe("problemWithValue", () => {
  it.each([
    ["number", "12345678901234567890.123"],
    ["number", "-1e-5"],
    ["boolean", "false"],
    ["date", "2024-02-29"],
    ["timestamp", "2026-01-31T18:00"],
    ["timestamp", "2026-01-31 18:00:59.123456"],
    ["text", "anything ' at all"],
    ["number", ""],
  ] as const)("accepts the %s %j", (type, text) => {
    expect(problemWithValue(type, text)).toBeUndefined();
  });

  it.each([
    ["number", "1,5"],
    ["number", "0x10"],
    ["number", "1; drop table orders"],
    ["boolean", "maybe"],
    ["date", "2026-02-29"],
    ["date", "31.01.2026"],
    ["timestamp", "2026-01-31"],
    ["timestamp", "2026-01-31 24:00"],
    ["timestamp", "2026-01-31 18:00 nonsense"],
    ["timestamp", "2026-01-31T18:00T"],
  ] as const)("refuses the %s %j", (type, text) => {
    expect(problemWithValue(type, text)).toBeTypeOf("string");
  });
});

it.each([
  ["number", ""],
  ["number", "1."],
  ["date", ""],
  ["timestamp", "2026-01-31 18:00:00."],
] as const)("checks a long %s that starts with %j in a time that grows with its length", (type, start) => {
  const text = (size: number) => `${start}${"1".repeat(size)}x`;
  expect(problemWithValue(type, text(100))).toBeTypeOf("string");
  expect(
    growth((size) => {
      const long = text(size);
      return () => problemWithValue(type, long);
    }),
  ).toBeLessThan(linear);
});

describe("resolveParameters", () => {
  const declarations = [
    declaration("status", { defaultValue: "paid" }),
    declaration("minimum", { type: "number" }),
    declaration("since", { type: "date", required: true }),
  ];

  it("uses what was entered, then the default, then null", () => {
    expect(resolveParameters(declarations, { since: "2026-01-31" })).toEqual({
      ok: true,
      values: { status: "paid", minimum: null, since: "2026-01-31" },
    });
  });

  it("reports missing and wrong values together", () => {
    const resolved = resolveParameters(declarations, { minimum: "many" });
    expect(resolved.ok ? [] : Object.keys(resolved.problems)).toEqual(["minimum", "since"]);
  });

  it("is not confused by names that every object has", () => {
    expect(resolveParameters([declaration("constructor")], {})).toEqual({ ok: true, values: { constructor: null } });
  });
});
