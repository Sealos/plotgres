import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { isShipped, nextVersion } from "../next-pre-release.mjs";
import { compareVersions } from "../publish-packages.mjs";

const root = fileURLToPath(new URL("../../", import.meta.url));

test("the next pre-release is higher than all before, and lower than its release", () => {
  for (const [released, proposed, known, expected] of [
    ["0.9.1", undefined, ["0.8.0-beta.1", "0.9.0", "0.9.1"], "0.9.2-beta.1"],
    ["0.9.1", "0.10.0", ["0.9.2-beta.4"], "0.10.0-beta.1"],
    ["0.9.1", "0.10.0", ["0.10.0-beta.9", "0.10.0-beta.10"], "0.10.0-beta.11"],
    ["0.10.0", undefined, ["0.10.0-beta.11"], "0.10.1-beta.1"],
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

test("what people get counts, and what nobody wrote down", () => {
  for (const file of [
    "Dockerfile",
    "LICENSE",
    "go.sum",
    "cmd/plotgres/README.txt",
    "web/src/app/App.tsx",
    "node/packages/core/README.md",
    "charts/plotgres/values.yaml",
    "terraform/main.tf",
    "scripts/build-packages.sh",
    "scripts/go-licences.sh",
    "go/plotgres.go",
    "new-folder/file",
  ]) {
    assert.ok(isShipped(["docs/writing.md", file]), file);
  }
  for (const file of [
    "docs/writing.md",
    "README.md",
    "Makefile",
    ".github/workflows/ci.yml",
    "scripts/checks/plan.mjs",
    "internal/auth/auth_test.go",
    "web/src/app/App.test.tsx",
    "node/test/install.ts",
    "compose.test.yaml",
  ]) {
    assert.ok(!isShipped([file]), file);
  }
});

test("whatever the Dockerfile copies counts", () => {
  const tracked = execFileSync("git", ["ls-files", "-z"], { cwd: root, encoding: "utf8" }).split("\0").filter(Boolean);
  const inImage = tracked.filter((file) =>
    /^(cmd|internal|web|node)\/|^scripts\/(build-node-server|go-licences)/.test(file),
  );
  const others = inImage.filter((file) => !isShipped([file]));
  for (const file of others) {
    assert.match(file, /test|^web\/demo\/|oxlint|layers\.js$/, `${file} is in what people get`);
  }
});
