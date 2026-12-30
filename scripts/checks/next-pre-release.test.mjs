import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { isForPeople, nextVersion } from "../next-pre-release.mjs";
import { compareVersions, packages } from "../publish-packages.mjs";

test("the next pre-release is higher than all before, and lower than its release", () => {
  for (const [released, proposed, known, expected] of [
    ["0.9.1", "0.9.2", ["0.8.0-beta.1", "0.9.0", "0.9.1"], "0.9.2-beta.1"],
    ["0.9.1", "0.10.0", ["0.9.2-beta.4"], "0.10.0-beta.1"],
    ["0.9.1", "0.10.0", ["0.10.0-beta.9", "0.10.0-beta.10"], "0.10.0-beta.11"],
    ["0.10.0", "0.10.1", ["0.10.0-beta.11"], "0.10.1-beta.1"],
    // Versions that somebody chose.
    ["0.9.1", "0.10.0", ["0.10.0-alpha.3"], "0.10.0-beta.1"],
    ["0.9.1", "0.10.0", ["0.10.0-beta.2", "0.10.0-rc.1"], "0.10.0-rc.2"],
    ["0.9.1", "0.10.0", ["1.0.0-beta.1"], "1.0.0-beta.2"],
    ["0.9.1", "0.10.0", ["0.0.0-stage", "0.11.0-try"], "0.10.0-beta.1"],
  ]) {
    const next = nextVersion(released, proposed, known);
    assert.equal(next, expected);
    assert.ok(compareVersions(next, released) > 0);
    assert.ok(compareVersions(next, next.split("-")[0]) < 0);
  }
});

test("npm is asked for the package that is published first", () => {
  const script = readFileSync(new URL("../pre-release.sh", import.meta.url), "utf8");
  assert.ok(script.includes(`/@plotgres%2f${packages[0]}/`));
});

test("only fixes and features make a pre-release", () => {
  for (const message of ["fix: a", "feat: a", "fix(web): a", "feat!: a", "feat(api)!: a\n\nMore."]) {
    assert.ok(isForPeople(message), message);
  }
  for (const type of ["docs", "test", "ci", "chore", "refactor", "build", "perf", "revert", "chore(master)", "docs!"]) {
    assert.ok(!isForPeople(`${type}: a`), type);
  }
  for (const message of ["feature: a", "fixes: a", "docs: a\n\nfix: b", 'Revert "feat: a"']) {
    assert.ok(!isForPeople(message), message);
  }
});
