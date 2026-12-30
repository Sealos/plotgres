// Run it with `node --test e2e/benchmark/`.
import assert from "node:assert/strict";
import { test } from "node:test";

import { judge, median, quantile } from "./metrics.ts";
import { report, type Results } from "./report.ts";

const pairs = (before: number[], after: number[]) =>
  before.map((value, index) => ({ before: value, after: after[index] ?? NaN }));
const idle = [22, 23, 22, 24, 22, 23, 22];

void test("a median and a quantile", () => {
  assert.equal(median([3, 1, 2]), 2);
  assert.equal(median([4, 1, 2, 3]), 2.5);
  assert.equal(quantile([0, 10], 0.95), 9.5);
  assert.ok(Number.isNaN(median([])));
});

void test("noise is no difference", () => {
  assert.equal(judge("idleMemory", pairs(idle, [23, 22, 23, 22, 24, 22, 23])).verdict, "same");
});

void test("a clear difference counts, and only a steady metric fails", () => {
  assert.equal(
    judge(
      "idleMemory",
      pairs(
        idle,
        idle.map((value) => value * 1.2),
      ),
    ).verdict,
    "worse",
  );
  assert.equal(
    judge(
      "idleMemory",
      pairs(
        idle,
        idle.map((value) => value * 1.5),
      ),
    ).verdict,
    "fails",
  );
  assert.equal(
    judge(
      "card",
      pairs(
        idle,
        idle.map((value) => value * 3),
      ),
    ).verdict,
    "worse",
  );
  assert.equal(
    judge(
      "idleMemory",
      pairs(
        idle,
        idle.map((value) => value * 0.5),
      ),
    ).verdict,
    "better",
  );
});

void test("more is better for the throughput", () => {
  assert.equal(
    judge(
      "throughput",
      pairs(
        idle,
        idle.map((value) => value * 2),
      ),
    ).verdict,
    "better",
  );
  assert.equal(
    judge(
      "throughput",
      pairs(
        idle,
        idle.map((value) => value / 2),
      ),
    ).verdict,
    "worse",
  );
});

void test("one round may disagree, two may not", () => {
  assert.equal(judge("card", pairs([10, 10, 10, 10, 10, 10, 10], [20, 20, 20, 20, 20, 20, 9])).verdict, "worse");
  assert.equal(judge("card", pairs([10, 10, 10, 10, 10, 10, 10], [20, 20, 20, 20, 20, 9, 9])).verdict, "same");
});

void test("a small number needs more than a large percentage", () => {
  assert.equal(
    judge("idleProcessor", pairs([0.02, 0.02, 0.02, 0.02, 0.02], [0.06, 0.06, 0.06, 0.06, 0.06])).verdict,
    "same",
  );
});

void test("few rounds say nothing, except about sizes", () => {
  assert.equal(judge("idleMemory", pairs([20, 20], [90, 90])).verdict, "unknown");
  assert.equal(judge("disk", pairs([20], [30])).verdict, "fails");
});

const results = (after: number, rounds = 7): Results => ({
  set: "versions",
  machine: "team",
  description: "",
  host: "",
  started: "",
  commit: "",
  ref: "",
  checksum: "",
  isTrial: false,
  products: [22, after].map((idleMemory, index) => ({
    name: ["before", "plotgres"][index] ?? "",
    image: "",
    containers: [],
    rounds: Array.from({ length: rounds }, () => ({ idleMemory, failures: 0 })),
    problems: [],
  })),
});

void test("the report names a missed target and fails", () => {
  const { text, problems } = report(results(120));
  assert.match(text, /100 MB/);
  assert.equal(problems.length, 2);
  assert.equal(report(results(22)).problems.length, 0);
});

void test("a product without a round fails", () => {
  assert.equal(report(results(22, 0)).problems.length, 2);
});
