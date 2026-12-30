import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { compareVersions, packages, tagFor } from "../publish-packages.mjs";

const root = fileURLToPath(new URL("../../", import.meta.url));

test("versions are in the order of npm", () => {
  const inOrder = [
    "0.0.1",
    "0.8.0-alpha",
    "0.8.0-beta",
    "0.8.0-beta.2",
    "0.8.0-beta.10",
    "0.8.0-rc.1",
    "0.8.0",
    "0.8.1",
    "0.10.0",
    "1.0.0",
  ];
  assert.deepEqual(inOrder.toReversed().sort(compareVersions), inOrder);
  assert.equal(compareVersions("1.2.3-beta.1", "1.2.3-beta.1"), 0);
  assert.throws(() => compareVersions("1.2", "1.2.3"));
});

test("a tag never moves back", () => {
  assert.equal(tagFor("0.8.0-beta.1", ["0.0.0-stage", "0.0.1"]), "next");
  assert.equal(tagFor("0.8.0", ["0.0.1", "0.8.0-beta.1", "0.9.0-beta.1"]), "latest"); // A version before a release is no rival.
  assert.equal(tagFor("0.8.0", ["0.8.0"]), "latest");
  assert.equal(tagFor("1.2.4", ["1.2.3", "2.0.0"]), "release-1.2");
  assert.equal(tagFor("0.8.0-beta.1", ["0.8.0-beta.2"]), "release-0.8");
  assert.equal(tagFor("0.8.0-beta.3", ["0.8.0"]), "release-0.8");
});

test("the packages are those that are built, in their order", () => {
  const source = readFileSync(`${root}node/scripts/pack.ts`, "utf8");
  const systems = [...source.matchAll(/os: "(\w+)",.* cpu: "(\w+)" \}/g)].map(([, os, cpu]) => `${os}-${cpu}`);
  assert.deepEqual(packages.slice(0, systems.length), systems);
  assert.equal(packages[systems.length], "core");
  const others = packages.slice(systems.length + 1);
  assert.deepEqual(others, others.toSorted());
});

test("nothing is published if a package is missing", () => {
  const folder = mkdtempSync(`${tmpdir()}/plotgres-`);
  writeFileSync(`${folder}/plotgres-core-1.2.3.tgz`, "");
  const { status, stderr } = spawnSync(process.execPath, [`${root}scripts/publish-packages.mjs`, "v1.2.3", folder], {
    encoding: "utf8",
  });
  assert.notEqual(status, 0);
  assert.match(stderr, /must have these files and no others/);
});
