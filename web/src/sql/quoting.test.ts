import { describe, expect, it } from "vitest";

import { shop } from "../test/catalog";
import { type Catalog, indexCatalog } from "./catalog";
import { quoteName, quoteTable } from "./quoting";
import { nameOf, tokenize } from "./tokens";

const names = (...schemas: [string, ...string[]][]): Catalog => ({
  loaded_at: "2026-01-31T12:00:00Z",
  schemas: schemas.map(([name, ...tables]) => ({
    name,
    tables: tables.map((table) => ({ name: table, kind: "table", columns: [] })),
  })),
});

describe("quoteTable", () => {
  it("leaves out only the schema public, and only where no other schema has the name", () => {
    const index = indexCatalog(names(["archive", "orders"], ["public", "orders", "customers"], ["sales", "bins"]));
    expect(quoteTable("public", "customers", index)).toBe("customers");
    expect(quoteTable("public", "orders", index)).toBe("public.orders");
    expect(quoteTable("archive", "orders", index)).toBe("archive.orders");
    expect(quoteTable("sales", "bins", index)).toBe("sales.bins");
  });

  it("keeps the schema if others may have the name", () => {
    expect(quoteTable("public", "orders", indexCatalog({ ...shop, truncated: true }))).toBe("public.orders");
    // PostgreSQL looks into pg_catalog first.
    expect(quoteTable("public", "pg_class", indexCatalog(names(["public", "pg_class"])))).toBe("public.pg_class");
  });
});

describe("quoteName", () => {
  it.each([
    ["orders", "orders"],
    ["Order Date", '"Order Date"'],
    ['a"b', '"a""b"'],
    ["a\nb", '"a\nb"'],
    // An editor turns every carriage return into a line feed, so it is written as an escape.
    ["a\rb", String.raw`U&"a\000Db"`],
    ['C:\\x\r\n"é"', String.raw`U&"C:\\x\000D` + '\n""é"""'],
  ])("writes %j as %j", (name, quoted) => {
    expect(quoteName(name)).toBe(quoted);
    const tokens = tokenize(quoted);
    expect(tokens).toHaveLength(1);
    expect(nameOf(tokens[0])).toBe(name);
  });

  it("reads every escape of a name", () => {
    expect(nameOf(tokenize(String.raw`u&"d\0061t\+01F600"`)[0])).toBe("dat😀");
  });
});
