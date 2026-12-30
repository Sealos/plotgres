import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";

import { publish } from "./publish.ts";
import type { Results } from "./report.ts";

const work = mkdtempSync(join(tmpdir(), "benchmark-"));
after(() => {
  rmSync(work, { recursive: true });
});

const results = (set: Results["set"], machine: string, changes: Partial<Results> = {}): Results => ({
  set,
  machine,
  description: "2 processors",
  host: "A processor with 4 processors and 16 GB",
  started: "2026-12-28T03:11:00.000Z",
  commit: "0123456789abcdef",
  ref: "master",
  checksum: "-1",
  isTrial: false,
  products: ["before", "plotgres"].map((name) => ({
    name,
    image: "ghcr.io/sealos/plotgres:0.3.0",
    containers: [],
    rounds: Array.from({ length: 7 }, () => ({ idleMemory: 23, card: 12, failures: 0 })),
    problems: [],
  })),
  ...changes,
});

/** A folder with one file for each part, as the artifacts of a run are downloaded. */
function run(name: string, all: readonly Results[]): string {
  const folder = join(work, name);
  for (const part of all) {
    const file = `${part.set}-${part.machine}`;
    mkdirSync(join(folder, `benchmark-${file}`), { recursive: true });
    writeFileSync(join(folder, `benchmark-${file}`, `${file}.json`), JSON.stringify(part));
  }
  return folder;
}

void test("a second run is added to the first", () => {
  const to = join(work, "folder");
  publish(run("first", [results("versions", "team"), results("versions", "small")]), to);
  const later = { started: "2027-01-04T03:11:00.000Z", commit: "fedcba9876543210", ref: "v0.4.0" };
  publish(
    run(
      "second",
      (["versions", "products"] as const).flatMap((set) =>
        ["team", "small"].map((machine) => results(set, machine, later)),
      ),
    ),
    to,
  );
  assert.deepEqual(readdirSync(join(to, "runs")).sort(), ["2026-12-28T0311-0123456", "2027-01-04T0311-fedcba9"]);
  const text = readFileSync(join(to, "README.md"), "utf8");
  assert.match(text, /2027-01-04[^\n]*v0\.4\.0[^\n]*\n[^\n]*2026-12-28[^\n]*master 0123456/);
  assert.match(text, /Metabase and Redash, server for a team/);
});

void test("a run never replaces another one", () => {
  const to = join(work, "same minute");
  const first = [results("versions", "team"), results("versions", "small")];
  publish(run("one", first), to);
  publish(run("the same again", first), to);
  assert.throws(() => {
    publish(
      run("another", [results("versions", "team", { host: "Another processor" }), results("versions", "small")]),
      to,
    );
  }, /another run already/);
  assert.doesNotMatch(readFileSync(join(to, "README.md"), "utf8"), /Another processor/);
});

void test("an error of another product is only text", () => {
  const to = join(work, "broken");
  const broken = results("products", "small", {
    products: [
      {
        name: "plotgres",
        image: "plotgres:dev",
        containers: [],
        rounds: [{ idleMemory: 23, failures: 0 }],
        problems: [],
      },
      {
        name: "metabase",
        image: "metabase/metabase:v1",
        containers: [],
        rounds: [],
        problems: ['metabase: 500 <html>\n<img src="https://example.com/a.png">'],
      },
    ],
  });
  publish(
    run("broken run", [results("versions", "team"), results("versions", "small"), results("products", "team"), broken]),
    to,
  );
  const text = readFileSync(join(to, "README.md"), "utf8");
  assert.match(text, /metabase: 500 html img src/);
  assert.doesNotMatch(text, /<img|<html/);
  const [folder = ""] = readdirSync(join(to, "runs"));
  const kept = readFileSync(join(to, "runs", folder, "products-small.json"), "utf8");
  assert.match(kept, /metabase: 500 html img src/);
  assert.doesNotMatch(kept, /[<>]/);
});

const refused: [string, RegExp, Results[]][] = [
  ["nothing", /incomplete/, []],
  ["half of a run", /incomplete/, [results("versions", "team")]],
  [
    "a run without one of the products' parts",
    /incomplete/,
    [results("versions", "team"), results("versions", "small"), results("products", "team")],
  ],
  ["a trial", /trial/, [results("versions", "team"), results("versions", "small", { isTrial: true })]],
  [
    "a run with a problem",
    /problems/,
    [
      results("versions", "team"),
      results("versions", "small", {
        products: results("versions", "small").products.map((product) => ({ ...product, rounds: [] })),
      }),
    ],
  ],
  [
    "a field that nobody knows, with such a text",
    /unusual characters/,
    [results("versions", "team"), results("versions", "small", { more: { "<b>": 1 } } as Partial<Results>)],
  ],
  [
    "text that could be more than text",
    /unusual characters/,
    [results("versions", "team"), results("versions", "small", { host: "<script>" })],
  ],
];
for (const [what, reason, parts] of refused) {
  void test(`${what} changes nothing`, () => {
    const to = join(work, `to ${what}`);
    assert.throws(() => {
      publish(run(what, parts), to);
    }, reason);
    assert.throws(() => readdirSync(to));
  });
}
