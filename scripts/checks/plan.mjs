// Decides which checks of CI run, and with how many parts. The job "Plan" runs it first, and every other job asks for
// what it says. See docs/adr/0066-one-required-check.md.
//
// usage: node scripts/checks/plan.mjs    In a pull request, it needs the last two commits: "fetch-depth: 2".
import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

/** What can run or not. Each has the jobs of ci.yml that belong to it. */
export const checks = {
  "go-lint": ["lint"],
  "go-unit": ["unit"],
  api: ["go-tests"],
  packages: ["go-tests"],
  // The same tests with older versions of PostgreSQL: the oldest one that we support, and those between it and the newest.
  oldest: ["go-tests"],
  between: ["go-tests"],
  web: ["web"],
  "browser-lint": ["lint-browser-tests"],
  browser: ["browser-tests"],
  images: ["images"],
  chart: ["chart"],
  terraform: ["terraform"],
  programs: ["programs", "try-programs"],
  npm: ["programs", "npm", "try-npm", "try-npm-systems", "try-npm-on-windows"], // The packages have the programs inside.
  // The package for programs in Go, which has the server inside too.
  "go-package": ["go-package"],
  website: ["website"],
  // Parts of the website that take long.
  demo: ["website"],
  pictures: ["website"],
};

const everything = Object.keys(checks);
const goTests = ["go-unit", "api", "packages"];
/** What only pushes to master, versions and a few changes need. */
const older = ["oldest", "between"];
/** What a pull request runs if it can break anything. */
const newest = everything.filter((name) => !older.includes(name));
/** What has the server or the web app inside. */
const builds = ["browser", "images", "chart", "programs", "npm", "go-package", "website", "demo", "pictures"];

/**
 * What a changed file can break. A file counts for every line that fits, and one that fits none makes everything run. So a new
 * folder is safe before anybody writes it here, and a line may only be here if nothing else reads the file.
 */
const rules = [
  [/^(cmd|internal)\/|^go\.(mod|sum)$/, ["go-lint", ...goTests, ...builds]],
  // What depends on the version of PostgreSQL more than the rest does.
  [/^internal\/(builder|catalog|foreign|query|store\/migrations)\//, ["oldest"]],
  [/^compose\.test\.yaml$/, [...goTests, ...older]],
  [/^web\//, ["web", ...builds]],
  // The server is compiled with some of these, and tests in Go read others.
  [/^web\/.*\.(json|go)$/, ["go-lint", ...goTests]],
  [/^web\/(tsconfig\.base\.json|oxlint\.rules\.js)$/, ["browser-lint"]], // Those of the browser tests extend them.
  [/^e2e\/[^/]+$|^e2e\/(tests|sample|model)\//, ["browser-lint", "browser", "website", "demo"]],
  [/^e2e\/openid\//, ["browser", "packages", "npm", "website"]],
  [/^e2e\/demo\//, ["browser-lint", "website", "demo"]],
  [/^e2e\/(benchmark|import|measure|quick-start)\//, ["browser-lint", "website"]],
  [/^node\//, ["npm", "website"]],
  [/^go\//, ["go-lint", "go-package"]],
  [/^charts\//, ["chart", "go-unit", "terraform", "website"]],
  [/^terraform\//, ["terraform", "website"]],
  // The job "web" looks for known vulnerabilities in all packages.
  [/^(web|website|e2e|node)\/(.*\/)?(package\.json|pnpm-[^/]+)$/, ["web"]],
  [/^(docs|benchmark)\/|^[^/]+\.md$/, ["website"]],
  [/^website\//, ["website", "demo"]],
  [
    /^website\/(scripts\/|src\/(chart-examples|examples|site)\.ts$)|^docs\/((installation|getting-started|guides\/(postgresql-alerts|retention-cohorts))\.md$|examples\/)/,
    ["website", "pictures"],
  ],
  // The website, its pictures and the demo show them, and tests in Go apply them to the shop of the demo.
  [/^docs\/examples\/charts\//, ["website", "demo", "pictures", "go-unit", "api"]],
  [/^web\/demo\/src\/shop\.sql$/, ["api"]],
  // Only `make format`, editors and "git blame" read these.
  [/^(\.oxfmtrc\.json|\.editorconfig|\.git-blame-ignore-revs)$/, []],
  // Documents that tests read, see checks.test.mjs.
  [/^docs\/(embedding|kubernetes|security)\.md$/, ["go-unit"]],
  [/^docs\/(files|security)\.md$/, ["api"]],
  [/^docs\/(embedding|public-api)\.md$/, ["browser"]],
  [/^docs\/configuration\.md$/, ["npm"]],
  [/^docs\/go\.md$|^node\/packages\/core\/src\/settings\.ts$/, ["go-package"]],
];

/** The checks for these changed files, in the order of the list above. */
export function checksFor(files) {
  const wanted = new Set();
  const unknown = [];
  for (const file of files) {
    const fitting = rules.filter(([pattern]) => pattern.test(file));
    if (fitting.length === 0) unknown.push(file);
    fitting.forEach(([, names]) => names.forEach((name) => wanted.add(name)));
  }
  let reason = `What ${files.length === 1 ? "the changed file" : `the ${files.length} changed files`} can break runs.`;
  if (unknown.length > 0 || files.length === 0) {
    newest.forEach((name) => wanted.add(name)); // The older versions still only if a file asks for them.
    reason =
      files.length === 0
        ? "No file changed, so everything runs with the newest PostgreSQL."
        : `Nothing says what \`${unknown[0]}\` can break, so everything runs with the newest PostgreSQL.`;
  }
  return { run: everything.filter((name) => wanted.has(name)), reason };
}

/** The parts of one kind of tests, as entries of a matrix. */
function parts(count, label, values) {
  return Array.from({ length: count }, (_, i) => ({
    name: `${label}${count > 1 ? ` (${i + 1}/${count})` : ""}`,
    ...values,
    part: i + 1,
    parts: count,
  }));
}

/** The versions of PostgreSQL that Plotgres supports. compose.test.yaml has a server of each. */
export const versions = [14, 15, 16, 17, 18, 19];
const [oldestVersion, newestVersion] = [versions[0], versions.at(-1)];

/**
 * The tests in Go that need a database, with a version of PostgreSQL. Looking for data races makes them two to three times slower, and
 * neither the version nor the schema changes what it finds, so only the newest version does it. The other schema has a name that needs
 * quotes, which no version treats in its own way, so the newest and the oldest one are enough.
 */
const goKinds = [
  { needs: undefined, special: "", postgres: newestVersion, race: true, other: false, api: 4, packages: 2 },
  {
    needs: undefined,
    special: " / other schema",
    postgres: newestVersion,
    race: false,
    other: true,
    api: 2,
    packages: 1,
  },
  ...versions.slice(0, -1).map((postgres) => ({
    needs: postgres === oldestVersion ? "oldest" : "between",
    special: ` / PostgreSQL ${postgres}`,
    postgres,
    race: false,
    other: false,
    api: 2,
    packages: 1,
  })),
  {
    needs: "between",
    special: ` / PostgreSQL ${oldestVersion}, other schema`,
    postgres: oldestVersion,
    race: false,
    other: true,
    api: 2,
    packages: 1,
  },
];

/** The other server of the tests with foreign tables: the newest for the oldest, and so on. Without older versions, it is the same. */
export function elsewhere(postgres, run, all = versions) {
  if (!run.includes("between"))
    return run.includes("oldest") && postgres === newestVersion ? oldestVersion : newestVersion;
  const opposite = all.at(-1 - all.indexOf(postgres));
  return opposite === postgres ? all.at(-1) : opposite; // With an odd number of versions, the one in the middle has no other.
}

export function goMatrix(run) {
  return [
    ["api", "API tests"],
    ["packages", "Package tests"],
  ]
    .filter(([group]) => run.includes(group))
    .flatMap(([group, label]) =>
      goKinds
        .filter(({ needs }) => needs === undefined || run.includes(needs))
        .flatMap(({ special, postgres, race, other, ...counts }) =>
          parts(counts[group], label + special, { group, postgres, elsewhere: elsewhere(postgres, run), race, other }),
        ),
    );
}

/** With which versions the compiled programs are tried. */
export const programVersions = (run) => (run.includes("oldest") ? [oldestVersion, newestVersion] : [newestVersion]);

export const browserMatrix = [
  ...parts(3, "Browser tests", { below: false }),
  { name: "Browser tests / below a path", below: true, part: 1, parts: 1 },
];

/** The tags of pre-releases, such as v1.2.0-beta.1. */
const preRelease = /^refs\/tags\/v[^-]+-/;

/**
 * Everything that the jobs ask for. ref is the full name of the branch or the tag, and isTested says whether a complete run of
 * master succeeded for this commit.
 */
export function plan({ event, ref = "", files, isTested = false }) {
  let decided = { run: everything, reason: "This is no pull request, so everything runs." };
  if (event === "pull_request") {
    decided = checksFor(files);
  } else if (preRelease.test(ref) && isTested) {
    // Its files are built again, because the version is inside. Only what depends on that is tried again. The run of master did
    // the rest, with the same sources.
    decided = {
      run: ["programs", "npm"],
      jobs: ["programs", "try-programs", "npm", "try-npm-systems"],
      reason:
        "CI on `master` has tested this commit. This run builds it with its version, tries that and publishes it.",
    };
  } else if (ref === "refs/heads/master" || ref.startsWith("refs/tags/")) {
    // Also the push to master of one document: the run of the commit before may have been stopped for this one.
    const website = ["website", "demo", "pictures"];
    decided = {
      run: everything.filter((name) => !website.includes(name)),
      reason:
        "Everything runs on master and for a version. The workflow Website checks the website there, and publishes it.",
    };
  }
  const { run, reason } = decided;
  return {
    run,
    reason,
    jobs: decided.jobs ?? [...new Set(run.flatMap((name) => checks[name]))],
    go: goMatrix(run),
    browser: browserMatrix,
    postgres: programVersions(run).join(" "),
  };
}

export function summary({ run, reason, go, browser }) {
  const named = (rows) => rows.map(({ name }) => name).join(", ");
  const lines = everything.map((name) => {
    const detail = !run.includes(name)
      ? ""
      : name === "browser"
        ? named(browser)
        : named(go.filter(({ group }) => group === name));
    return `| ${name} | ${run.includes(name) ? "runs" : "skipped"} | ${detail} |`;
  });
  return `${reason}\n\n| Check | | Parts |\n|---|---|---|\n${lines.join("\n")}\n`;
}

function changedFiles() {
  // GitHub checks out the pull request merged into its base, the first parent. A file that moves counts in both places.
  return execFileSync("git", ["diff", "--name-only", "--no-renames", "-z", "HEAD^1", "HEAD"], { encoding: "utf8" })
    .split("\0")
    .filter(Boolean);
}

/** Whether a complete run of master succeeded for this commit. Without an answer, everything runs. */
function isTestedOnMaster(commit) {
  const query = `branch=master&event=push&status=success&head_sha=${commit}&per_page=1`;
  const path = `repos/Sealos/plotgres/actions/workflows/ci.yml/runs?${query}`;
  try {
    return Number(execFileSync("gh", ["api", path, "--jq", ".total_count"], { encoding: "utf8" })) > 0;
  } catch (error) {
    console.log(`::warning::GitHub did not say whether master has tested ${commit}: ${error.message}`);
    return false;
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const event = process.env.GITHUB_EVENT_NAME ?? "pull_request";
  const ref = process.env.GITHUB_REF;
  const decided = plan({
    event,
    ref,
    files: event === "pull_request" ? changedFiles() : [],
    isTested: preRelease.test(ref) && isTestedOnMaster(process.env.GITHUB_SHA),
  });
  const text = summary(decided);
  console.log(text);
  if (process.env.GITHUB_OUTPUT) {
    const outputs = {
      jobs: decided.jobs,
      go: decided.go,
      browser: decided.browser,
      postgres: decided.postgres,
      demo: decided.run.includes("demo"),
      pictures: decided.run.includes("pictures"),
    };
    appendFileSync(
      process.env.GITHUB_OUTPUT,
      Object.entries(outputs)
        .map(([name, value]) => `${name}=${typeof value === "string" ? value : JSON.stringify(value)}\n`)
        .join(""),
    );
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
  }
}
