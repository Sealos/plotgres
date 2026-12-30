// Tests what decides which checks run. The job "Plan" runs them first: make test-checks.
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { GoOutput } from "./go-output.mjs";
import { least, readTimes, share } from "./parts.mjs";
import { browserMatrix, checks, checksFor, elsewhere, goMatrix, plan, versions } from "./plan.mjs";
import { judge } from "./required.mjs";
import { combine, format, outdated } from "./times.mjs";

const root = fileURLToPath(new URL("../../", import.meta.url));
const read = (file) => readFileSync(root + file, "utf8");
const everything = Object.keys(checks);
/** Without what only master, versions and a few changes need. */
const newest = everything.filter((name) => !["oldest", "between"].includes(name));
const run = (...files) => checksFor(files).run;
const tracked = execFileSync("git", ["ls-files", "-z"], { cwd: root, encoding: "utf8" }).split("\0").filter(Boolean);

test("documents need only the website", () => {
  assert.deepEqual(run("docs/writing.md", "README.md", "benchmark/README.md"), ["website"]);
  assert.deepEqual(run("docs/getting-started.md"), ["website", "pictures"]);
});

test("what nobody wrote down makes everything run", () => {
  for (const file of [
    "new-folder/file",
    "Makefile",
    "Dockerfile",
    "compose.dev.yaml",
    "LICENSE",
    ".github/workflows/ci.yml",
    "scripts/checks/plan.mjs",
    "e2e/new/file.ts",
    "docs-new/a.md",
  ]) {
    assert.deepEqual(run(file, "docs/writing.md"), newest, file);
  }
  assert.deepEqual(run(), newest);
});

test("master and a version run everything, and the website has its own workflow there", () => {
  const without = everything.filter((name) => !["website", "demo", "pictures"].includes(name));
  for (const [event, ref] of [
    ["push", "refs/heads/master"],
    ["push", "refs/tags/v1.2.3"],
    ["workflow_dispatch", "refs/tags/v1.2.3"],
  ]) {
    assert.deepEqual(plan({ event, ref, files: ["docs/writing.md"] }).run, without);
  }
  // A workflow starts CI for the pull request that it made.
  assert.deepEqual(
    plan({ event: "workflow_dispatch", ref: "refs/heads/workflow-benchmark", files: [] }).run,
    everything,
  );
});

test("a pre-release only builds what master has tested", () => {
  const ref = "refs/tags/v1.2.0-beta.3";
  const tested = plan({ event: "workflow_dispatch", ref, files: [], isTested: true });
  assert.deepEqual(tested.jobs, ["programs", "try-programs", "npm", "try-npm-systems"]);
  assert.deepEqual(tested.go, []);
  const complete = plan({ event: "push", ref: "refs/heads/master", files: [] });
  assert.deepEqual(plan({ event: "workflow_dispatch", ref, files: [] }), complete, "without a green run of master");
  assert.deepEqual(
    plan({ event: "workflow_dispatch", ref: "refs/tags/v1.2.0", files: [], isTested: true }),
    complete,
    "a release always runs everything",
  );
});

test("code runs what it can break", () => {
  assert.deepEqual(
    newest.filter((name) => !run("internal/auth/auth.go").includes(name)),
    ["web", "browser-lint", "terraform"],
  );
  assert.ok(!run("web/src/app/App.tsx").includes("api"));
  assert.ok(run("web/src/charts/kinds.json").includes("api"));
  assert.deepEqual(run("terraform/main.tf"), ["terraform", "website"]);
  assert.ok(run("node/package.json").includes("web"), "a new package is looked up in the list of vulnerabilities");
});

test("the settings of the formatter break nothing", () => {
  assert.deepEqual(run(".oxfmtrc.json", ".editorconfig"), []);
});

test("pull requests use the newest PostgreSQL, and master every one that is supported", () => {
  const used = (decided) => [...new Set(goMatrix(decided).map(({ postgres }) => postgres))].sort();
  assert.deepEqual(used(run("internal/auth/auth.go")), [versions.at(-1)]);
  assert.deepEqual(used(run("Makefile")), [versions.at(-1)]);
  assert.deepEqual(used(run("internal/query/access.go")), [versions[0], versions.at(-1)]);
  assert.deepEqual(used(run("compose.test.yaml")), versions);
  assert.deepEqual(used(run("Makefile", "compose.test.yaml")), versions);
  const onMaster = plan({ event: "push", ref: "refs/heads/master", files: [] });
  assert.deepEqual(used(onMaster.run), versions);
  // Foreign tables are between different versions there, and each version is on both sides.
  const kinds = onMaster.go.filter(({ race, other }) => !other || race);
  assert.ok(kinds.every(({ postgres, elsewhere }) => postgres !== elsewhere));
  assert.deepEqual([...new Set(kinds.map(({ elsewhere }) => elsewhere))].sort(), versions);
  for (const version of [14, 15, 16]) assert.notEqual(elsewhere(version, ["between"], [14, 15, 16]), version);
  const servers = read("compose.test.yaml");
  for (const version of versions) {
    assert.match(
      servers,
      new RegExp(`^  tested-${version}:\\n.*\\n    image: postgis/postgis:${version}-[^@]*@sha256:`, "m"),
    );
    assert.match(servers, new RegExp(`^  elsewhere-${version}:\\n.*\\n    image: postgres:${version}-alpine$`, "m"));
  }
});

/** Files elsewhere in the repository that tests name, with what they belong to. */
function* filesInTests(pattern, among) {
  for (const file of tracked.filter((file) => among.test(file) && existsSync(root + file))) {
    for (const [, name] of read(file).matchAll(pattern)) yield { file, name };
  }
}

test("a file that a test in Go reads makes the test run", () => {
  let found = 0;
  for (const { file, name } of filesInTests(
    /"\.\.\/\.\.\/((?:docs|web|charts|e2e|node|terraform|website|benchmark)\/[^"]*)"/g,
    /^(cmd|internal)\/.*_test\.go$/,
  )) {
    if (name.endsWith("/")) continue; // The rest is put together there. All of those are JSON.
    found++;
    const needed = !file.endsWith("_integration_test.go")
      ? "go-unit"
      : file.startsWith("cmd/plotgres/")
        ? "api"
        : "packages";
    assert.ok(run(name).includes(needed), `${file} reads ${name}, so the rules in plan.mjs need it for ${needed}`);
  }
  assert.ok(found > 10);
});

test("the examples of charts make everything run that shows or tries them", () => {
  assert.deepEqual(run("docs/examples/charts/questions/revenue-by-product.yaml"), [
    "go-unit",
    "api",
    "website",
    "demo",
    "pictures",
  ]);
  assert.deepEqual(run("docs/chart-examples.md"), ["website"]);
});

// CI takes new pictures before it checks the website, so nothing there notices that the repository lacks one.
test("each example of a chart has its pictures in the repository", () => {
  for (const file of tracked) {
    const [, id] = /^docs\/examples\/charts\/(?:questions|dashboards)\/(.+)\.yaml$/.exec(file) ?? [];
    for (const theme of id ? ["light", "dark"] : []) {
      assert.ok(
        tracked.includes(`docs/images/charts/${id}-${theme}.webp`),
        `${file} has no picture for the ${theme} theme. Run: make site-images`,
      );
    }
  }
});

test("a document that a test in TypeScript reads makes the test run", () => {
  const documents = /["'`/]docs\/([a-z-]+\.md)["'`]/g;
  const places = [
    [/^node\/.*\.test\.ts$/, "npm"],
    [/^e2e\/tests\/.*\.ts$/, "browser"],
    [/^web\/src\/.*\.test\.tsx?$/, "web"],
  ];
  for (const [among, needed] of places) {
    for (const { file, name } of filesInTests(documents, among)) {
      assert.ok(
        run(`docs/${name}`).includes(needed),
        `${file} reads ${name}, so the rules in plan.mjs need it for ${needed}`,
      );
    }
  }
  for (const { file, name } of filesInTests(/exampleIn\("([a-z-]+\.md)"/g, /^e2e\/tests\/.*\.ts$/)) {
    assert.ok(run(`docs/${name}`).includes("browser"), `${file} reads ${name}`);
  }
});

test("a project that extends the configuration of another is checked with it", () => {
  const needed = { web: "web", e2e: "browser-lint", node: "npm", website: "website" };
  for (const file of tracked.filter((name) => /^[a-z0-9]+\/tsconfig[a-z.]*\.json$/.test(name))) {
    const [, extended] = /"extends": "\.\.\/([^"]+)"/.exec(read(file)) ?? [];
    if (extended) assert.ok(run(extended).includes(needed[file.split("/")[0]]), `${file} extends ${extended}`);
  }
  for (const folder of ["web", "e2e", "node"]) {
    const [, rules] = /from "\.\.?\/(.*oxlint\.rules\.js)"/.exec(read(`${folder}/oxlint.config.ts`)) ?? [];
    assert.ok(rules, folder);
    assert.ok(
      run(folder === "web" ? `web/${rules}` : rules).includes(needed[folder]),
      `the linter of ${folder} uses ${rules}`,
    );
  }
});

const names = Array.from({ length: 101 }, (_, i) => `Test${i}`);

test("every test is in exactly one part", () => {
  const times = Object.fromEntries(names.slice(0, 60).map((name, i) => [name, (i * 37) % 90]));
  for (const count of [1, 2, 3, 7]) {
    const shares = share(names, times, count);
    assert.equal(shares.length, count);
    assert.deepEqual(shares.flatMap((part) => part.names).sort(), [...names].sort());
    // Every part finds the same shares, whatever the order of its list.
    assert.deepEqual(share([...names].reverse(), times, count), shares);
  }
});

test("parts take about the same time, and new tests are spread evenly", () => {
  const shares = share(names, { Test1: 30, Test2: 20, Test3: 10 }, 3);
  const seconds = shares.map((part) => part.seconds);
  assert.ok(Math.max(...seconds) - Math.min(...seconds) <= least, String(seconds));
  const fresh = share(names, {}, 3).map((part) => part.names.length);
  assert.ok(Math.max(...fresh) - Math.min(...fresh) <= 1);
});

test("a release pull request tests the update from the last release", () => {
  const { "extra-files": others } = JSON.parse(read(".github/release-please-config.json")).packages["."];
  const files = [".github/release-please-manifest.json", "CHANGELOG.md", ...others.map(({ path }) => path)];
  assert.ok(run(...files).includes("images"));
  assert.match(read(".github/workflows/ci.yml"), /node scripts\/test-update\.mjs/);
});

test("the parts of the matrices are complete", () => {
  const kinds = Map.groupBy([...goMatrix(everything), ...browserMatrix], ({ name }) =>
    name.replace(/ \(\d+\/\d+\)$/, ""),
  );
  for (const [kind, rows] of kinds) {
    assert.deepEqual(
      rows.map(({ part }) => part),
      Array.from({ length: rows[0].parts }, (_, i) => i + 1),
      kind,
    );
  }
  assert.deepEqual(
    goMatrix(["packages"]).filter(({ group }) => group !== "packages"),
    [],
  );
});

test("every group has times, of tests that exist", () => {
  const times = readTimes();
  assert.deepEqual(Object.keys(times), ["api", "packages", "browser"]);
  const files = readdirSync(`${root}e2e/tests`, { recursive: true });
  const missing = Object.keys(times.browser).filter((name) => !files.includes(name));
  assert.ok(missing.length < files.length / 4, `times.json is out of date: ${missing.join(", ")}`);
});

test("the parts of the browser tests take each file", () => {
  const all = readdirSync(`${root}e2e/tests`, { recursive: true });
  const files = all.filter((name) => name.endsWith(".spec.ts"));
  assert.deepEqual(
    all.filter((name) => /\.test\.[a-z]+$|\.spec\.(?!ts$)/.test(name)),
    [],
    "Playwright runs only what is called .spec.ts",
  );
  const { parts } = browserMatrix[0];
  const taken = Array.from({ length: parts }, (_, i) =>
    execFileSync("node", [`${root}scripts/checks/parts.mjs`, "browser", String(i + 1), String(parts)], {
      input: files.join("\n"),
      encoding: "utf8",
      stdio: "pipe",
    })
      .trim()
      .split("\n"),
  );
  assert.deepEqual(taken.flat().sort(), files.sort());
  assert.equal(spawnSync("node", [`${root}scripts/checks/parts.mjs`, "browser", "4", "3"], { input: "" }).status, 1);
});

test("only what the plan left out may be skipped", () => {
  const good = (needs, planned) =>
    judge(Object.fromEntries(Object.entries(needs).map(([job, result]) => [job, { result }])), planned).every(
      (job) => job.good,
    );
  assert.ok(good({ plan: "success", lint: "success", web: "skipped" }, ["lint"]));
  assert.ok(!good({ plan: "success", lint: "skipped" }, ["lint"]));
  for (const result of ["failure", "cancelled"]) {
    assert.ok(!good({ plan: "success", lint: result }, ["lint"]));
    assert.ok(!good({ plan: "success", web: result }, ["lint"]));
  }
  assert.ok(!good({ plan: "failure", lint: "skipped" }, null));
  assert.ok(!good({ plan: "skipped" }, []));
});

/** The jobs of a workflow, with their text. */
function jobsOf(file) {
  const [, text] = read(file).split(/^jobs:\n/m);
  return Object.fromEntries(
    text
      .split(/^(?=  [a-z][a-z-]*:\n)/m)
      .filter((job) => /^  [a-z]/.test(job))
      .map((job) => [/^  ([a-z-]+):/.exec(job)[1], job]),
  );
}
const needsOf = (job) => (/^    needs: \[?([^\]\n]*)\]?$/m.exec(job)?.[1] ?? "").split(", ").filter(Boolean);

test("the job Required waits for every check, and publishing for Required", () => {
  const jobs = jobsOf(".github/workflows/ci.yml");
  const planned = [...new Set(Object.values(checks).flat())];
  assert.deepEqual(needsOf(jobs.required).sort(), ["plan", ...planned].sort());
  assert.deepEqual(needsOf(jobs["push-image"]), ["required"]);
  // Whatever is no check is for publishing, and says so in its name.
  for (const [id, job] of Object.entries(jobs)) {
    if (["plan", "required", ...planned].includes(id)) continue;
    assert.match(
      job,
      /^    name: Publish \/ /m,
      `${id} belongs into the lists of plan.mjs, or is called "Publish / …"`,
    );
  }
  for (const id of planned) {
    assert.ok(jobs[id].includes(`contains(fromJSON(needs.plan.outputs.jobs), '${id}')`), `${id} has to ask the plan`);
  }
});

test("publishing goes on after jobs that the plan left out, but not after one that failed", () => {
  const jobs = Object.entries(jobsOf(".github/workflows/ci.yml")).filter(([, job]) => job.includes("name: Publish / "));
  assert.ok(jobs.length > 8);
  for (const [id, job] of jobs.filter(([id, job]) => needsOf(job).length > 0 && id !== "tell")) {
    const [, condition] = /^    if: (.*\n(?: {6}.*\n)*)/m.exec(job);
    assert.ok(condition.includes("!cancelled() && "), `${id} is skipped if any job before it was`);
    for (const need of needsOf(job)) {
      assert.ok(condition.includes(`needs.${need}.result == 'success'`), `${id} has to ask for the result of ${need}`);
    }
  }
});

test("an error of the compiler is printed, and what follows too", () => {
  let printed = "";
  const output = new GoOutput(true, (text) => (printed += text));
  output.line('{"ImportPath":"x","Action":"build-output","Output":"x.go:1:1: undefined: y\\n"}');
  output.line('{"ImportPath":"x","Action":"build-fail"}');
  output.line('{"Action":"output","Package":"github.com/Sealos/plotgres/x","Output":"FAIL\\tx [build failed]\\n"}');
  output.end();
  assert.equal(printed, "x.go:1:1: undefined: y\nFAIL\tx [build failed]\n");
});

test("the output of go test is what people know, and times add up", () => {
  let printed = "";
  const output = new GoOutput(false, (text) => (printed += text));
  const say = (seconds, Action, Test, Output) =>
    output.line(
      JSON.stringify({
        Time: new Date(seconds * 1000).toISOString(),
        Action,
        Package: "github.com/Sealos/plotgres/x",
        Test,
        Output,
      }),
    );
  say(0, "start");
  say(0, "run", "TestA");
  say(0, "output", "TestA", "=== RUN   TestA\n");
  say(4, "pause", "TestA");
  say(4, "run", "TestB");
  say(5, "run", "TestB/part");
  say(6, "output", "TestB/part", "    b_test.go:1: wrong\n");
  say(6, "cont", "TestA");
  say(10, "output", "TestA", "    a_test.go:1: a remark\n");
  say(10, "pass", "TestA");
  say(12, "output", "TestB/part", "    --- FAIL: TestB/part (7.00s)\n");
  say(12, "fail", "TestB/part");
  say(12, "output", "TestB", "--- FAIL: TestB (8.00s)\n");
  say(12, "fail", "TestB");
  say(12, "output", undefined, "FAIL\n");
  output.line("no JSON");
  output.end();
  assert.equal(
    printed,
    "    b_test.go:1: wrong\n    --- FAIL: TestB/part (7.00s)\n--- FAIL: TestB (8.00s)\nFAIL\nno JSON\n",
  );
  assert.deepEqual(output.seconds, { TestA: 6, TestB: 6 });
});

test("new times are taken only if they make the parts more even", () => {
  const old = { api: { A: 10, B: 10, C: 10, D: 10 } };
  assert.deepEqual(outdated(old, { api: { A: 11, B: 10, C: 9, D: 10 } }, { api: 2 }), []);
  assert.deepEqual(outdated(old, { api: { A: 30, B: 2, C: 30, D: 2 } }, { api: 2 }), ["api"]);
  // Nothing helps against one test that takes longer than all others.
  assert.deepEqual(outdated(old, { api: { A: 100, B: 1, C: 1, D: 1 } }, { api: 2 }), []);
  assert.deepEqual(combine([{ api: { A: 1, B: 5 } }, { api: { A: 3 } }, { api: { A: 90 } }]), { api: { A: 3, B: 5 } });
  assert.equal(JSON.parse(format({ api: { A: 0.1, B: 2.04 }, packages: {}, browser: {} })).api.B, 2);
  assert.deepEqual(format(readTimes()), read("scripts/checks/times.json"), "times.json is as the script writes it");
});
