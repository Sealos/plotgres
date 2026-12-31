// Tests that pre-releases change nothing in the pull request of the next release: neither its version nor its changelog. It
// runs the release-please of release.yml, the same file that GitHub runs, with a small imitation of GitHub on this computer.
//
// usage: node scripts/test-changelog.mjs. It downloads release-please.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../", import.meta.url));
const read = (file) => readFileSync(root + file, "utf8");
const folder = mkdtempSync(join(tmpdir(), "plotgres-changelog-"));
const program = join(folder, "dist/index.js");

async function download() {
  const [, commit] = /googleapis\/release-please-action@([0-9a-f]{40})/.exec(read(".github/workflows/release.yml"));
  const address = `https://codeload.github.com/googleapis/release-please-action/tar.gz/${commit}`;
  for (let attempt = 1; ; attempt++) {
    try {
      const response = await fetch(address, { signal: AbortSignal.timeout(60_000) });
      if (!response.ok) throw new Error(`${address} answered ${response.status}`);
      const archive = join(folder, "action.tar.gz");
      writeFileSync(archive, Buffer.from(await response.arrayBuffer()));
      execFileSync("tar", ["-xzf", archive, "--strip-components=1", "-C", folder]);
      return;
    } catch (error) {
      if (attempt === 4) throw error;
      await new Promise((resolve) => {
        setTimeout(resolve, attempt * 5000);
      });
    }
  }
}

const sha = (number) => number.toString(16).padStart(40, "0");
/** What was merged, the oldest first. The second one is the last release. */
const titles = [
  "feat: from before the release",
  "chore(master): release 0.9.1",
  "fix: keep filters after a refresh",
  "docs: explain filters",
  "feat: add pivot tables",
  "fix: show long names",
];
const history = titles.map((message, i) => ({
  sha: sha(i + 1),
  message,
  author: { name: "A", email: "", user: null },
}));
const lastRelease = history[1].sha;
/** These stay as they are here when Plotgres has a new version. */
const own = {
  ".github/release-please-manifest.json": '{".":"0.9.1"}',
  "CHANGELOG.md": "# Changelog\n\n## [0.9.1](https://github.com) (2026-12-30)\n\n### Fixed\n\n* an old mistake\n",
};

/** What release-please writes into its pull request, when these releases are there, the newest first. */
async function pullRequest(releases, tags = []) {
  const files = new Map();
  let pull;
  const page = (nodes, { cursor, num }) => {
    const start = Number(cursor ?? 0);
    const end = start + num;
    return { nodes: nodes.slice(start, end), pageInfo: { endCursor: String(end), hasNextPage: end < nodes.length } };
  };
  function graphql({ query, variables }) {
    if (query.includes("releases(")) {
      const nodes = releases.map(({ tag, commit, isDraft }) => ({
        name: tag,
        tag: { name: tag },
        tagCommit: { oid: commit },
        url: "",
        description: "",
        isDraft,
      }));
      return { releases: page(nodes, variables) };
    }
    if (query.includes("history(")) {
      const nodes = history.toReversed().map((commit, i) => {
        const merged = {
          number: history.length - i,
          title: commit.message,
          baseRefName: "master",
          headRefName: "some-branch",
          labels: { nodes: [] },
          body: "",
          mergeCommit: { oid: commit.sha },
          files: { nodes: [], pageInfo: { hasNextPage: false } },
        };
        return { ...commit, associatedPullRequests: { nodes: [merged] } };
      });
      return { ref: { target: { history: page(nodes, variables) } } };
    }
    if (query.includes("pullRequests(")) return { pullRequests: page([], variables) };
    throw new Error(`Unknown query: ${query}`);
  }
  function answer(method, path, body) {
    const [address] = path.replace("/repos/Sealos/plotgres", "").split("?");
    if (path === "/graphql") return { data: { repository: graphql(body) } };
    if (method === "GET") {
      if (address === "") return { default_branch: "master" };
      if (address === "/pulls") return [];
      if (address === "/tags") return tags.map(({ tag, commit }) => ({ name: tag, commit: { sha: commit } }));
      if (address === "/pulls/100") return pull;
      if (address.startsWith("/git/trees/")) {
        const { packages } = JSON.parse(read(".github/release-please-config.json"));
        const paths = [
          ".github/release-please-config.json",
          ...Object.keys(own),
          ...packages["."]["extra-files"].map((file) => file.path),
        ];
        return { sha: "tree", tree: paths.map((file) => ({ path: file, type: "blob", mode: "100644", sha: file })) };
      }
      const file = decodeURIComponent(/^\/(?:contents|git\/blobs)\/(.+)$/.exec(address)?.[1] ?? "");
      if (file !== "") {
        const text = own[file] ?? read(file);
        return {
          sha: file,
          path: file,
          type: "file",
          encoding: "base64",
          content: Buffer.from(text).toString("base64"),
        };
      }
      if (/^\/git\/(ref|refs)\/heads\/master$|^\/branches\/master$|^\/git\/commits\//.test(address)) {
        const newest = { sha: history.at(-1).sha };
        return { ref: "refs/heads/master", object: newest, commit: newest, ...newest, tree: { sha: "tree" } };
      }
    }
    if (method === "POST" && address === "/git/trees") {
      for (const { path: name, content } of body.tree) files.set(name, content);
      return { sha: "new-tree" };
    }
    if (method === "POST" && address === "/pulls") {
      pull = { ...body, number: 100, labels: [], head: { ref: body.head }, base: { ref: body.base } };
      return pull;
    }
    if (method === "POST" && address.endsWith("/labels")) return [];
    if (method === "POST" || method === "PATCH") return { sha: "new", object: { sha: "new" }, labels: [] };
    return undefined;
  }

  const server = createServer((request, response) => {
    let text = "";
    request.on("data", (part) => {
      text += part;
    });
    request.on("end", () => {
      const result = answer(request.method, request.url, text && JSON.parse(text));
      response.writeHead(result === undefined ? 404 : 200, { "content-type": "application/json" });
      response.end(JSON.stringify(result ?? { message: "Not Found" }));
    });
  });
  await new Promise((resolve) => {
    server.listen(0, "127.0.0.1", resolve);
  });
  const address = `http://127.0.0.1:${server.address().port}`;
  const [, inputs] = /release-please-action@.*\n +with:\n((?: {10}.*\n)+)/.exec(read(".github/workflows/release.yml"));
  const env = { PATH: process.env.PATH, GITHUB_REPOSITORY: "Sealos/plotgres" };
  for (const [, name, value] of inputs.matchAll(/^ +([a-z-]+): (.+)$/gm)) env[`INPUT_${name.toUpperCase()}`] = value;
  Object.assign(env, {
    INPUT_TOKEN: "made-up",
    "INPUT_GITHUB-API-URL": address,
    "INPUT_GITHUB-GRAPHQL-URL": `${address}/graphql`,
    // The action has these by default.
    "INPUT_INCLUDE-COMPONENT-IN-TAG": "false",
    INPUT_FORK: "false",
    "INPUT_SKIP-GITHUB-RELEASE": "false",
    "INPUT_SKIP-GITHUB-PULL-REQUEST": "false",
    "INPUT_SKIP-LABELING": "false",
  });
  let output = "";
  const status = await new Promise((resolve) => {
    const child = spawn(process.execPath, [program], { env, timeout: 60_000 });
    for (const stream of [child.stdout, child.stderr]) {
      stream.on("data", (part) => {
        output += part;
      });
    }
    child.on("close", resolve);
  });
  server.close();
  server.closeAllConnections();
  assert.equal(status, 0, output);
  return { title: pull?.title, files: Object.fromEntries(files), output };
}

try {
  await download();
  const releases = [
    { tag: "v0.9.1", commit: lastRelease, isDraft: false },
    { tag: "v0.9.0", commit: sha(0xf0), isDraft: true }, // Given up.
    { tag: "v0.8.0", commit: sha(0xf1), isDraft: false },
  ];
  const before = Array.from({ length: 60 }, (_, i) => ({
    tag: i < 20 ? `v0.9.2-beta.${i + 1}` : `v0.10.0-beta.${i - 19}`,
    commit: history[i < 20 ? 2 : i < 59 ? 4 : 5].sha,
    isDraft: i % 10 === 5,
  }));
  const without = await pullRequest(releases);
  const withThem = await pullRequest([...before.toReversed(), ...releases]);
  assert.match(without.title ?? "", /release 0\.10\.0$/, without.output);
  assert.equal(JSON.parse(without.files[".github/release-please-manifest.json"])["."], "0.10.0");
  const [, changes] = /## \[0\.10\.0\]([^]*?)\n## /.exec(without.files["CHANGELOG.md"]);
  for (const text of [
    "compare/v0.9.1...v0.10.0",
    "keep filters after a refresh",
    "add pivot tables",
    "show long names",
  ]) {
    assert.ok(changes.includes(text), `${text} is missing in:\n${changes}`);
  }
  assert.ok(!changes.includes("from before the release"), changes);
  assert.equal(withThem.title, without.title);
  assert.deepEqual(withThem.files, without.files);
  // Without the release, release-please looks for its tag. The Go package has one with the same number, at a commit of its own.
  const tags = [...before.toReversed(), ...releases].flatMap(({ tag, commit }) => [
    { tag: `go/${tag}`, commit: sha(0xaa) },
    { tag, commit },
  ]);
  const fromTags = await pullRequest(before.toReversed(), tags);
  assert.equal(fromTags.title, without.title);
  assert.deepEqual(fromTags.files, without.files);
  console.log(
    "ok    60 pre-releases change neither the next version nor its changelog, and neither do the tags of the Go package",
  );
} finally {
  rmSync(folder, { recursive: true });
}
