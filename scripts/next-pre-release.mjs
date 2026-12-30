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

import { compareVersions } from "./publish-packages.mjs";

const repository = "repos/Sealos/plotgres";
const manifest = ".github/release-please-manifest.json";

/**
 * What a change can touch without a difference in the image, the programs, the packages, the chart or the Terraform module.
 * A file that fits nothing here counts as a difference, so that a new folder is not forgotten.
 */
const notShipped = [
  /^(\.github|benchmark|docs|e2e|website)\//,
  /^scripts\/(?!(build-(programs|packages|node-server)|go-licences)\.sh$)/, // The others run beside a build, not in it.
  /^[^/]+\.md$/,
  /^(Makefile|compose\.[^/]+|\.golangci[^/]*|\.oxfmtrc\.json|\.editorconfig|\.git[^/]*)$/,
  /_test\.go$|\.test\.(ts|tsx|js|mjs)$|(^|\/)testdata\//,
  /^node\/test\/|^web\/(demo|src\/test)\/|^charts\/plotgres\/ci\/|^terraform\/(tests|examples)\//,
  /^(web|node)\/(oxlint\.config\.ts|oxlint\.rules\.js|layers\.js)$/,
];

/** Whether people would get something else if one of these files changed. */
export const isShipped = (files) => files.some((file) => !notShipped.some((pattern) => pattern.test(file)));

/**
 * The number after all that are known, without "v". released is the last release, proposed the version of the release pull
 * request, if there is one. It never goes back: if somebody named a higher pre-release, this goes on from there.
 */
export function nextVersion(released, proposed, known) {
  const [major, minor, patch] = released.split(".").map(Number);
  // Without a release pull request, nothing since the release is for the changelog, but a library can be new.
  const target = proposed ?? `${major}.${minor}.${patch + 1}`;
  const highest = known
    .filter((version) => /^\d+\.\d+\.\d+-(alpha|beta|rc)\.\d+$/.test(version) && compareVersions(version, released) > 0)
    .sort(compareVersions)
    .at(-1);
  if (highest === undefined || compareVersions(highest, `${target}-beta.0`) < 0) return `${target}-beta.1`;
  const [, start, number] = /^(.+\.)(\d+)$/.exec(highest);
  return `${start}${Number(number) + 1}`;
}

/** What GitHub answers, or undefined if it has no such thing. Every other failure ends the script. */
function ask(path, ...options) {
  try {
    return JSON.parse(
      execFileSync("gh", ["api", `${repository}/${path}`, ...options], { encoding: "utf8", stdio: "pipe" }),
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

async function onNpm() {
  const address = `${process.env.NPM_REGISTRY ?? "https://registry.npmjs.org"}/@plotgres%2fcore`;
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

  const before = [...tags.keys()].filter((version) => version.includes("-") && compareVersions(version, released) > 0);
  const published = askAll("releases?per_page=100")
    .filter(({ draft }) => !draft)
    .map(({ tag_name }) => tag_name.slice(1));
  const highest = before.sort(compareVersions).at(-1);
  if (highest !== undefined) {
    const { status } = ask(`compare/${commitOf(highest)}...${commit}?per_page=1`);
    if (status === "identical") {
      return published.includes(highest)
        ? none(`It is published as v${highest}.`)
        : { version: `v${highest}`, reason: "It has this version already, which is not published yet." };
    }
    if (status !== "ahead") return none(`v${highest} is newer and contains it.`);
  }

  // Compared with what people could get. A pre-release that was never published does not count, so its changes are not lost.
  const last = before.filter((version) => published.includes(version)).at(-1) ?? released;
  const { files } = ask(`compare/${commitOf(last)}...${commit}`);
  // GitHub names at most 300 files. More than that is a change.
  const names = files.flatMap(({ filename, previous_filename: old }) =>
    old === undefined ? [filename] : [filename, old],
  );
  if (files.length < 300 && !isShipped(names)) return none(`Nothing that people get has changed since v${last}.`);

  const [pull] = askAll("pulls?state=open&base=master&per_page=100").filter(
    ({ head, user }) =>
      head.ref.startsWith("release-please--") &&
      head.repo?.full_name === "Sealos/plotgres" &&
      user.login === "github-actions[bot]",
  );
  const proposed = pull && versionAt(pull.head.sha);
  const version = nextVersion(released, proposed, [...tags.keys(), ...(await onNpm())]);
  return { version: `v${version}`, reason: `Something that people get has changed since v${last}.` };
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
