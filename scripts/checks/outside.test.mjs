import assert from "node:assert/strict";
import { test } from "node:test";

import { judgeAnswer, linksIn, lookAtVersions } from "./outside.mjs";

const known = [
  { major: "9.6", firstRelDate: "2016-09-29", eolDate: "2021-11-11" },
  { major: "17", firstRelDate: "2024-09-26", eolDate: "2029-11-08" },
  { major: "18", firstRelDate: "2025-09-25", eolDate: "2030-11-14" },
];

test("says which versions of PostgreSQL are new or at their end", () => {
  const at = (date, ours, kept = []) => lookAtVersions(known, ours, Date.parse(date), kept);
  assert.deepEqual(at("2027-01-01", [17, 18]), []);
  assert.match(at("2027-01-01", [17]).join(), /\*\*PostgreSQL 18\*\* came out on 2025-09-25/);
  assert.deepEqual(at("2029-09-01", [17, 18]), []);
  assert.match(at("2029-10-01", [17, 18]).join(), /\*\*PostgreSQL 17\*\* ends on 2029-11-08/);
  assert.match(at("2029-11-09", [17, 18]).join(), /\*\*PostgreSQL 17\*\* ended on 2029-11-08/);
  assert.deepEqual(at("2029-11-09", [17, 18], [17]), []);
  assert.throws(() => lookAtVersions([{ version: 18 }], [18], 0), /another form/);
  assert.throws(() => lookAtVersions([{ major: "18" }], [18], 0), /when PostgreSQL 18 ends/);
});

test("finds the links of a text, and neither examples nor code", () => {
  const text = [
    "[a](https://a.dev/x#part), [b](https://b.dev/wiki/Name_(thing)) and <https://c.dev>. [a again](https://a.dev/x)",
    "[ours](installation.md), [example](https://plotgres.example.com/a), [here](http://localhost:8080), [ip](http://127.0.0.1:1/)",
    "`[code](https://code.dev)`",
    "```sh",
    "curl <https://code.dev>",
    "```",
    '<a href="https://d.dev/y">d</a>',
    "  ```yaml",
    "  [z](https://code.dev)",
    "  ```",
    "[last](https://e.dev/)",
  ].join("\n");
  assert.deepEqual(linksIn(text).sort(), [
    "https://a.dev/x",
    "https://b.dev/wiki/Name_(thing)",
    "https://c.dev",
    "https://d.dev/y",
    "https://e.dev/",
  ]);
});

test("only calls a link broken if a reader would see it too", () => {
  for (const answer of [{ status: 404 }, { status: 410 }, { code: "ENOTFOUND" }, { code: "CERT_HAS_EXPIRED" }])
    assert.ok(judgeAnswer(answer));
  for (const answer of [{ status: 200 }, { status: 403 }, { status: 429 }, { status: 503 }, { code: "TimeoutError" }])
    assert.equal(judgeAnswer(answer), undefined);
});
