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
  web: ["web"],
  "browser-lint": ["lint-browser-tests"],
  browser: ["browser-tests"],
  images: ["images"],
  chart: ["chart"],
  terraform: ["terraform"],
  programs: ["programs", "try-programs"],
  npm: ["programs", "npm", "try-npm", "try-npm-systems", "try-npm-on-windows"], // The packages have the programs inside.
  website: ["website"],
  // Parts of the website that take long.
  demo: ["website"],
  pictures: ["website"],
};

const everything = Object.keys(checks);
const goTests = ["go-unit", "api", "packages"];
/** What has the server or the web app inside. */
const builds = ["browser", "images", "chart", "programs", "npm", "website", "demo", "pictures"];

/**
 * What a changed file can break. A file counts for every line that fits, and one that fits none makes everything run. So a new
 * folder is safe before anybody writes it here, and a line may only be here if nothing else reads the file.
 */
const rules = [
  [/^(cmd|internal)\/|^go\.(mod|sum)$/, ["go-lint", ...goTests, ...builds]],
  [/^web\//, ["web", ...builds]],
  // The server is compiled with some of these, and tests in Go read others.
  [/^web\/.*\.(json|go)$/, ["go-lint", ...goTests]],
  [/^web\/tsconfig\.base\.json$/, ["browser-lint"]], // That of the browser tests extends it.
  [/^e2e\/[^/]+$|^e2e\/(tests|sample|model)\//, ["browser-lint", "browser", "website", "demo"]],
  [/^e2e\/openid\//, ["browser", "packages", "npm", "website"]],
  [/^e2e\/demo\//, ["browser-lint", "website", "demo"]],
  [/^e2e\/(benchmark|import|measure|quick-start)\//, ["browser-lint", "website"]],
  [/^node\//, ["npm", "website"]],
  [/^charts\//, ["chart", "go-unit", "terraform", "website"]],
  [/^terraform\//, ["terraform", "website"]],
  // The job "web" looks for known vulnerabilities in all packages.
  [/^(web|website|e2e|node)\/(.*\/)?(package\.json|pnpm-[^/]+)$/, ["web"]],
  [/^(docs|benchmark)\/|^[^/]+\.md$/, ["website"]],
  [/^website\//, ["website", "demo"]],
  [/^website\/(scripts\/|src\/(examples|site)\.ts$)|^docs\/((installation|getting-started|guides\/(postgresql-alerts|retention-cohorts))\.md$|examples\/)/, ["website", "pictures"]],
  // Documents that tests read, see checks.test.mjs.
  [/^docs\/(embedding|kubernetes|security)\.md$/, ["go-unit"]],
  [/^docs\/(files|security)\.md$/, ["api"]],
  [/^docs\/(embedding|public-api)\.md$/, ["browser"]],
  [/^docs\/configuration\.md$/, ["npm"]],
];

/** The checks for these changed files, in the order of the list above. */
export function checksFor(files) {
  const wanted = new Set();
  for (const file of files) {
    const fitting = rules.filter(([pattern]) => pattern.test(file));
    if (fitting.length === 0) {
      return { run: everything, reason: `Nothing says what \`${file}\` can break, so everything runs.` };
    }
    fitting.forEach(([, names]) => names.forEach((name) => wanted.add(name)));
  }
  return files.length === 0
    ? { run: everything, reason: "No file changed, so everything runs." }
    : { run: everything.filter((name) => wanted.has(name)), reason: `What ${files.length === 1 ? "the changed file" : `the ${files.length} changed files`} can break runs.` };
}

/** The parts of one kind of tests, as entries of a matrix. */
function parts(count, label, values) {
  return Array.from({ length: count }, (_, i) => ({ name: `${label}${count > 1 ? ` (${i + 1}/${count})` : ""}`, ...values, part: i + 1, parts: count }));
}

/**
 * The tests in Go that need a database. Looking for data races makes them two to three times slower, and neither the version of
 * PostgreSQL nor the schema changes what it finds, so only one kind does it.
 */
const goKinds = [
  { special: "", postgres: 18, race: true, other: false, api: 4, packages: 2 },
  { special: " / PostgreSQL 14", postgres: 14, race: false, other: false, api: 2, packages: 1 },
  { special: " / PostgreSQL 14, other schema", postgres: 14, race: false, other: true, api: 2, packages: 1 },
  { special: " / PostgreSQL 18, other schema", postgres: 18, race: false, other: true, api: 2, packages: 1 },
];

export function goMatrix(run) {
  return [["api", "API tests"], ["packages", "Package tests"]].filter(([group]) => run.includes(group)).flatMap(([group, label]) =>
    goKinds.flatMap(({ special, postgres, race, other, ...counts }) => parts(counts[group], label + special, { group, postgres, race, other })));
}

export const browserMatrix = [
  ...parts(3, "Browser tests", { below: false }),
  { name: "Browser tests / below a path", below: true, part: 1, parts: 1 },
];

/** Everything that the jobs ask for. ref is the full name of the branch or the tag. */
export function plan({ event, ref = "", files }) {
  let decided = { run: everything, reason: "This is no pull request, so everything runs." };
  if (event === "pull_request") {
    decided = checksFor(files);
  } else if (ref === "refs/heads/master" || ref.startsWith("refs/tags/")) {
    // Also the push to master of one document: the run of the commit before may have been stopped for this one.
    const website = ["website", "demo", "pictures"];
    decided = { run: everything.filter((name) => !website.includes(name)), reason: "Everything runs on master and for a version. The workflow Website checks the website there, and publishes it." };
  }
  const { run, reason } = decided;
  return { run, reason, jobs: [...new Set(run.flatMap((name) => checks[name]))], go: goMatrix(run), browser: browserMatrix };
}

export function summary({ run, reason, go, browser }) {
  const named = (rows) => rows.map(({ name }) => name).join(", ");
  const lines = everything.map((name) => {
    const detail = !run.includes(name) ? "" : name === "browser" ? named(browser) : named(go.filter(({ group }) => group === name));
    return `| ${name} | ${run.includes(name) ? "runs" : "skipped"} | ${detail} |`;
  });
  return `${reason}\n\n| Check | | Parts |\n|---|---|---|\n${lines.join("\n")}\n`;
}

function changedFiles() {
  // GitHub checks out the pull request merged into its base, the first parent. A file that moves counts in both places.
  return execFileSync("git", ["diff", "--name-only", "--no-renames", "-z", "HEAD^1", "HEAD"], { encoding: "utf8" }).split("\0").filter(Boolean);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const event = process.env.GITHUB_EVENT_NAME ?? "pull_request";
  const decided = plan({ event, ref: process.env.GITHUB_REF, files: event === "pull_request" ? changedFiles() : [] });
  const text = summary(decided);
  console.log(text);
  if (process.env.GITHUB_OUTPUT) {
    const outputs = { jobs: decided.jobs, go: decided.go, browser: decided.browser, demo: decided.run.includes("demo"), pictures: decided.run.includes("pictures") };
    appendFileSync(process.env.GITHUB_OUTPUT, Object.entries(outputs).map(([name, value]) => `${name}=${JSON.stringify(value)}\n`).join(""));
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
  }
}
