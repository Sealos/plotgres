import assert from "node:assert/strict";
import { test } from "node:test";

import { namesPlotgres } from "../lib/debug.js";
import { read, type Settings } from "../lib/options.js";

test("DEBUG names Plotgres as the package debug does it", () => {
  for (const value of [
    "plotgres",
    "plotgres:*",
    "plotgres*",
    "*",
    "express:*,plotgres",
    "express:* plotgres",
    " a, plotgres ",
    "plot*",
    "*,-express:*",
    "**",
  ]) {
    assert.ok(namesPlotgres(value), value);
  }
  for (const value of [
    undefined,
    "",
    "1",
    "true",
    "express:*",
    "*,-plotgres",
    "-plotgres,*",
    "plotgres,-plotgres*",
    "*,-plotgres:*",
    "-*",
    "plotgresql",
    "my-plotgres",
    "Plotgres",
    "plotgres.",
    "(",
    ",",
  ]) {
    assert.ok(!namesPlotgres(value), value);
  }
});

const init = { databaseUrl: "postgres://a@db/bi", encryptionKey: "key", publicUrl: "https://example.com" };
const levelOf = (environment: Record<string, string>, settings: Settings = {}) => {
  const { data, isDebug } = read({ ...init, settings }, environment);
  assert.doesNotMatch(JSON.stringify(data), /"DEBUG"/);
  return [new Map(data.settings).get("PLOTGRES_LOG_LEVEL"), isDebug];
};

test("a level that somebody chose counts more than DEBUG", () => {
  assert.deepEqual(levelOf({}), [undefined, false]);
  assert.deepEqual(levelOf({ DEBUG: "express:*" }), [undefined, false]);
  assert.deepEqual(levelOf({ DEBUG: "plotgres" }), ["debug", true]);
  assert.deepEqual(levelOf({ DEBUG: "*", PLOTGRES_LOG_LEVEL: "" }), ["debug", true]);
  assert.deepEqual(levelOf({ DEBUG: "*", PLOTGRES_LOG_LEVEL: "warn" }), ["warn", false]);
  assert.deepEqual(levelOf({ DEBUG: "*" }, { PLOTGRES_LOG_LEVEL: "info" }), ["info", false]);
  assert.deepEqual(levelOf({ PLOTGRES_LOG_LEVEL: "warn" }, { PLOTGRES_LOG_LEVEL: "debug" }), ["debug", true]);
});
