#!/usr/bin/env node
// Decides whether a commit of master becomes a pre-release, and with which version. The workflow Pre-release asks it after
// each green run of master. See "Pre-releases" in docs/development.md.
//
// usage: node scripts/next-pre-release.mjs COMMIT
//
// It changes nothing. It writes version=v1.2.0-beta.3 to GITHUB_OUTPUT, or version= without one, and says why. For a commit
// that already has a pre-release, it gives the same version again, so an attempt that failed halfway goes on. Needs the
// GitHub CLI.
import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

import { compareVersions, packages } from "./publish-packages.mjs";

const repository = "repos/Sealos/plotgres";
const manifest = ".github/release-please-manifest.json";

/**
 * Whether the message of a commit is one of a fix or a feature. Nothing else makes a pre-release: npm keeps every version for
 * ever, and people would get an update without a difference.
 */
export const isForPeople = (message) => /^(fix|feat)(\([^)]*\))?!?: /.test(message);

/** Without "v", such as 1.2.0-beta.3. Other tags, which somebody may push, count for nothing. */
const isVersion = (tag) => /^((0|[1-9]\d*)\.){2}(0|[1-9]\d*)(-(alpha|beta|rc)\.(0|[1-9]\d*))?$/.test(tag);
const isPreRelease = (tag) => isVersion(tag) && tag.includes("-");

/**
 * The number after all that are known, without "v". released is the last release, and proposed the version of the release pull
 * request. It never goes back: if somebody chose a higher pre-release, this goes on from there.
 */
export function nextVersion(released, proposed, known) {
  const highest = known
    .filter((version) => isPreRelease(version) && compareVersions(version, released) > 0)
    .sort(compareVersions)
    .at(-1);
  if (highest === undefined || compareVersions(highest, `${proposed}-beta.0`) < 0) return `${proposed}-beta.1`;
  const [, start, number] = /^(.+\.)(\d+)$/.exec(highest);
  return `${start}${Number(number) + 1}`;
}

/** What GitHub answers, or undefined if it has no such thing. Every other failure ends the script. */
function ask(path, ...options) {
  try {
    return JSON.parse(
      execFileSync("gh", ["api", `${repository}/${path}`, ...options], {
        encoding: "utf8",
        maxBuffer: 2 ** 27, // The list of the releases has their notes.
        stdio: "pipe",
      }),
    );
  } catch (error) {
    if (/"status": ?"404"|HTTP 404/.test(`${error.stdout}${error.stderr}`)) return undefined;
    throw new Error(`GitHub did not answer ${path}: ${error.stderr || error.message}`);
  }
}
const askAll = (path) => ask(path, "--paginate", "--slurp").flat();
function versionAt(ref) {
  const file = ask(`contents/${manifest}?ref=${ref}`);
  return JSON.parse(Buffer.from(file.content, "base64").toString())["."];
}

/** The versions of the package that is published first, so also those of which the others are missing. */
async function onNpm() {
  const address = `${process.env.NPM_REGISTRY ?? "https://registry.npmjs.org"}/@plotgres%2f${packages[0]}`;
  const response = await fetch(address, { signal: AbortSignal.timeout(20_000) });
  if (!response.ok) throw new Error(`npm answered ${response.status}, so nobody knows which versions it has.`);
  return Object.keys((await response.json()).versions);
}

/** The version for this commit, or none, and the reason. */
async function decide(commit) {
  const none = (reason) => ({ version: "", reason });
  // The tags alone would not do: a release has none for a minute after its merge.
  const released = versionAt(commit);
  if (versionAt("master") !== released) return none("It is part of a release that was merged since.");
  const tags = new Map(
    askAll("git/matching-refs/tags/v?per_page=100").map(({ ref }) => [ref.replace("refs/tags/v", ""), ref.slice(5)]),
  );
  const commitOf = (version) => ask(`commits/refs/${tags.get(version)}`).sha;
  if (!tags.has(released) || commitOf(released) === commit) return none(`It is the release ${released}.`);

  const before = [...tags.keys()].filter((version) => isPreRelease(version) && compareVersions(version, released) > 0);
  const highest = before.sort(compareVersions).at(-1);
  // CI for a tag runs beside the next run of master, so a version can be on its way. If it fails, it does not count next time.
  // Asked before the releases: otherwise one that is finished in between would be in neither answer.
  const onItsWay = [released, highest].filter(
    (version) =>
      version !== undefined &&
      ask(`actions/workflows/ci.yml/runs?branch=v${version}&per_page=5`).workflow_runs.some(
        ({ status }) => status !== "completed",
      ),
  );
  const published = askAll("releases?per_page=100")
    .filter(({ draft }) => !draft)
    .map(({ tag_name }) => tag_name.slice(1))
    .filter(isVersion)
    .sort(compareVersions);
  const own = before.find((version) => published.includes(version) && commitOf(version) === commit);
  if (own !== undefined) return none(`It is published as v${own}.`);
  let isHighest = false;
  if (highest !== undefined) {
    const { status } = ask(`compare/${commitOf(highest)}...${commit}?per_page=1`);
    isHighest = status === "identical";
    if (status === "behind") return none(`v${highest} is newer and contains it.`);
  }

  // All commits since what people could get, because GitHub drops the runs of some. A version that was never published does not
  // count, also not a release that was given up, so its changes are not lost.
  const hasNews = (version) =>
    askAll(`compare/${commitOf(version)}...${commit}?per_page=100`)
      .flatMap(({ commits }) => commits)
      .some((one) => isForPeople(one.commit.message));
  const others = onItsWay.filter((version) => !(isHighest && version === highest));
  const last = [...published, ...others].sort(compareVersions).at(-1);
  if (!hasNews(last)) return none(`There is no fix or feature since v${last}.`);
  if (isHighest) return { version: `v${highest}`, reason: "It has this version already, which is not published yet." };

  // GitHub lets no workflow tag a commit whose workflows are not those of master at that moment.
  const workflowsAt = (ref) => ask(`contents/.github?ref=${ref}`).find(({ name }) => name === "workflows").sha;
  if (workflowsAt(commit) !== workflowsAt("master")) {
    return none("master has other workflows since, so the next green run makes it.");
  }

  const [pull] = askAll("pulls?state=open&base=master&per_page=100").filter(
    ({ head, user }) =>
      head.ref.startsWith("release-please--") &&
      head.repo?.full_name === "Sealos/plotgres" &&
      user.login === "github-actions[bot]",
  );
  if (pull === undefined && hasNews(released)) {
    throw new Error("There is a fix or a feature, but no release pull request. Did the workflow Release fail?");
  }
  // Without one, all that is new was in a release that was given up. The next one is then a patch.
  const proposed = pull ? versionAt(pull.head.sha) : released.replace(/\d+$/, (patch) => Number(patch) + 1);
  const version = nextVersion(released, proposed, [...tags.keys(), ...(await onNpm())]);
  return { version: `v${version}`, reason: `There is a fix or a feature since v${last}.` };
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  const [commit] = process.argv.slice(2);
  if (!/^[0-9a-f]{40}$/.test(commit ?? "")) throw new Error("usage: node scripts/next-pre-release.mjs COMMIT");
  const { version, reason } = await decide(commit);
  const text = `${commit} becomes ${version || "no pre-release"}. ${reason}`;
  console.log(text);
  if (process.env.GITHUB_OUTPUT) {
    appendFileSync(process.env.GITHUB_OUTPUT, `version=${version}\n`);
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, `${text}\n`);
  }
}
