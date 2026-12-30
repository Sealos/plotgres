// Tests scripts/release.sh and scripts/pre-release.sh, which otherwise run only when a version is released. It uses the real GitHub CLI
// with a small imitation of GitHub on this computer, which behaves as GitHub does with drafts: only the list
// of the releases and GraphQL have them, several can have the same tag, and a published release is locked.
//
// usage: node scripts/test-release.mjs. Needs the GitHub CLI and jq.
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const tag = "v1.2.3";
const commit = "a".repeat(40);
const api = "http://api.github.localhost";
let releases = [];
let nextId = 1;
/** Name and commit of each tag, the commits of master for which CI succeeded with the newest first, and for what CI was started. */
let tags = new Map([[tag, commit]]);
let green = [];
let started = [];
let canStart = true;
/** The commits from before the workflow Pre-release, and the versions on npm. */
let before = [];
let onNpm = [];
/** Called with each file that arrives, to damage it. */
let whileUploading = (content) => content;

const find = (id) => releases.find((release) => release.id === Number(id));
const show = ({ files, ...release }) => ({
  name: release.tag_name,
  body: "Notes",
  ...release,
  html_url: `http://github.localhost/release/${release.id}`,
  url: `${api}/repos/Sealos/plotgres/releases/${release.id}`,
  upload_url: `http://uploads.github.localhost/releases/${release.id}/assets{?name,label}`,
  assets: [...files].map(([name, { id, content }]) => ({
    id,
    name,
    size: content.length,
    state: "uploaded",
    url: `${api}/repos/Sealos/plotgres/releases/assets/${id}`,
  })),
});

const routes = [
  ["GET", /^\/repos\/Sealos\/plotgres\/releases\?/, () => releases.map(show)],
  [
    "GET",
    /^\/repos\/Sealos\/plotgres\/releases\/tags\/(.+)$/,
    ([name]) => {
      const release = releases.find(({ tag_name, draft }) => tag_name === name && !draft);
      return release && show(release);
    },
  ],
  [
    "GET",
    /^\/repos\/Sealos\/plotgres\/releases\/assets\/(\d+)$/,
    ([id]) => releases.flatMap(({ files }) => [...files.values()]).find((file) => file.id === Number(id))?.content,
  ],
  [
    "DELETE",
    /^\/repos\/Sealos\/plotgres\/releases\/assets\/(\d+)$/,
    ([id]) => {
      for (const { files, immutable } of releases) {
        for (const [name, file] of files) {
          if (file.id === Number(id) && !immutable) {
            files.delete(name);
            return "";
          }
        }
      }
    },
  ],
  ["GET", /^\/repos\/Sealos\/plotgres\/releases\/(\d+)$/, ([id]) => find(id) && show(find(id))],
  [
    "PATCH",
    /^\/repos\/Sealos\/plotgres\/releases\/(\d+)$/,
    ([id], body) => {
      const { draft, tag_name = "untagged", ...others } = JSON.parse(body);
      return show(Object.assign(find(id), { draft, tag_name, ...others, immutable: !draft }));
    },
  ],
  [
    "POST",
    /^\/releases\/(\d+)\/assets\?.*name=([^&]+)/,
    ([id, name], content) => {
      const { files, immutable } = find(id);
      if (!immutable && !files.has(name)) {
        files.set(name, { id: nextId++, content: whileUploading(content, name) });
        return { name };
      }
    },
  ],
  [
    "GET",
    /^\/repos\/Sealos\/plotgres\/commits\/refs\/tags\/(.+)$/,
    ([name]) => tags.has(name) && { sha: tags.get(name) },
  ],
  [
    "GET",
    /^\/repos\/Sealos\/plotgres\/git\/matching-refs\/tags\/v/,
    () => [...tags].map(([name, sha]) => ({ ref: `refs/tags/${name}`, object: { sha } })),
  ],
  [
    "POST",
    /^\/repos\/Sealos\/plotgres\/git\/refs$/,
    (_, body) => {
      const { ref, sha } = JSON.parse(body);
      const name = ref.replace("refs/tags/", "");
      return !tags.has(name) && tags.set(name, sha) && { ref };
    },
  ],
  [
    "GET",
    /^\/repos\/Sealos\/plotgres\/actions\/workflows\/ci\.yml\/runs\?(.*)$/,
    ([query]) => {
      const asked = new URLSearchParams(query);
      const isRight =
        asked.get("branch") === "master" && asked.get("event") === "push" && asked.get("status") === "success";
      return (
        isRight && {
          workflow_runs: green
            .filter((sha) => sha === (asked.get("head_sha") ?? sha))
            .map((sha) => ({ head_sha: sha })),
        }
      );
    },
  ],
  [
    "GET",
    /^\/repos\/Sealos\/plotgres\/contents\/\.github\/workflows\/pre-release\.yml\?ref=(.+)$/,
    ([sha]) => !before.includes(sha) && {},
  ],
  ["GET", /^\/@plotgres%2fcore\/(.+)$/, ([version]) => onNpm.includes(version) && {}],
  [
    "POST",
    /^\/repos\/Sealos\/plotgres\/releases\/generate-notes$/,
    (_, body) => ({ body: `Changes since ${JSON.parse(body).previous_tag_name}` }),
  ],
  [
    "POST",
    /^\/repos\/Sealos\/plotgres\/releases$/,
    (_, body) => {
      const { target_commitish, ...values } = JSON.parse(body);
      return tags.get(values.tag_name) === target_commitish && show(add(values));
    },
  ],
  [
    "POST",
    /^\/repos\/Sealos\/plotgres\/actions\/workflows\/ci\.yml\/dispatches$/,
    (_, body) => canStart && started.push(JSON.parse(body).ref) && "",
  ],
  // How the GitHub CLI finds the draft of a tag.
  [
    "POST",
    /^\/graphql$/,
    (_, body) => {
      const release = releases.find(({ tag_name, draft }) => draft && tag_name === JSON.parse(body).variables.tagName);
      return { data: { repository: { release: release ? { databaseId: release.id, isDraft: true } : null } } };
    },
  ],
];

const server = createServer((request, response) => {
  const parts = [];
  request.on("data", (part) => {
    parts.push(part);
  });
  request.on("end", () => {
    // The CLI uses this server as a proxy, so it asks for whole addresses.
    const { pathname, search } = new URL(request.url, api);
    const path = pathname + search;
    for (const [method, pattern, answer] of routes) {
      const found = method === request.method && pattern.exec(path);
      const result = found && answer(found.slice(1), Buffer.concat(parts));
      if (result !== undefined && result !== null && result !== false) {
        const raw = Buffer.isBuffer(result) || result === "";
        response.writeHead(result === "" ? 204 : method === "POST" && path !== "/graphql" ? 201 : 200, {
          "content-type": raw ? "application/octet-stream" : "application/json",
        });
        response.end(raw ? result : JSON.stringify(result));
        return;
      }
    }
    response.writeHead(404, { "content-type": "application/json" });
    response.end(JSON.stringify({ message: `Not Found: ${request.method} ${path}` }));
  });
});

const folder = mkdtempSync(join(tmpdir(), "plotgres-release-"));
const archives = ["darwin_arm64", "linux_amd64", "linux_arm64"].map((platform) => `plotgres_${platform}.tar.gz`);
const build = (text) => {
  const sums = archives.map((name) => {
    const content = `${text} ${name}`;
    writeFileSync(join(folder, name), content);
    return `${createHash("sha256").update(content).digest("hex")}  ${name}\n`;
  });
  writeFileSync(join(folder, "SHA256SUMS"), sums.join(""));
};

const run = (command, sha = commit, script = "release.sh") =>
  new Promise((resolve) => {
    const { port } = server.address();
    const child = spawn(fileURLToPath(new URL(script, import.meta.url)), command, {
      env: {
        PATH: process.env.PATH,
        HOME: folder,
        GH_CONFIG_DIR: folder,
        GH_HOST: "github.localhost",
        GH_TOKEN: "made-up",
        GITHUB_SHA: sha,
        http_proxy: `http://127.0.0.1:${port}`,
        GH_NO_UPDATE_NOTIFIER: "1",
        NPM_REGISTRY: "http://npm.localhost",
      },
    });
    let output = "";
    child.stdout.on("data", (data) => {
      output += data;
    });
    child.stderr.on("data", (data) => {
      output += data;
    });
    child.on("close", (status) => {
      resolve({ status, output });
    });
  });

let failed = 0;
async function expect(what, command, status, text, sha, script) {
  const result = await run(command, sha, script);
  const good = result.status === status && result.output.includes(text);
  console.log(`${good ? "ok   " : "FAIL "} ${what}`);
  if (!good) {
    failed++;
    console.log(`      status ${result.status}, expected ${status} and "${text}":\n${result.output}`);
  }
}
function check(what, good) {
  console.log(`${good ? "ok   " : "FAIL "} ${what}`);
  failed += good ? 0 : 1;
}
const add = (values = {}) =>
  releases[
    releases.push({ id: nextId++, tag_name: tag, draft: true, immutable: false, files: new Map(), ...values }) - 1
  ];

await new Promise((resolve) => {
  server.listen(0, "127.0.0.1", resolve);
});
try {
  const attach = ["attach", tag, folder];
  const publish = ["publish", tag];
  build("first");
  add({ tag_name: "v1.2.2", draft: false, immutable: true });

  await expect("without a draft, nothing is found", ["find", tag], 1, "has no release");
  await expect("without a draft, nothing is attached", attach, 1, "has no release");
  await expect("without a draft, nothing is published", publish, 1, "has no release");
  const twin = add();
  const draft = add();
  await expect("with two drafts, none is found", ["find", tag], 1, "has 2 drafts");
  await expect("with two drafts, nothing is attached", attach, 1, "has 2 drafts");
  await expect("with two drafts, nothing is published", publish, 1, "has 2 drafts");
  releases.splice(releases.indexOf(twin), 1);

  await expect("a draft is not published", ["find", tag], 0, "published=false");
  await expect("a draft without files stays a draft", publish, 1, "::error::");
  whileUploading = (content, name) => (name.includes("linux_arm64") ? content.subarray(1) : content);
  await expect("a damaged upload is noticed", attach, 1, "is damaged");
  await expect("a draft with a damaged file stays a draft", publish, 1, "is damaged");
  whileUploading = (content) => content;
  await expect("the files are attached again", attach, 0, "has all files");
  build("second");
  await expect("another build replaces all of them", attach, 0, "has all files");
  check(
    "the files are those of the second build",
    archives.every((name) => draft.files.get(name).content.toString() === `second ${name}`),
  );
  draft.files.set("notes.txt", { id: nextId++, content: Buffer.from("x") });
  await expect("a draft with another file stays a draft", publish, 1, "other files than expected");
  draft.files.delete("notes.txt");
  await expect("a tag that moved is not published", publish, 1, "were built from", "b".repeat(40));
  await expect("by hand, the commit is needed", publish, 1, "Say from which commit", "");
  await expect("by hand, the wrong commit is refused", [...publish, "b".repeat(40)], 1, "were built from", "");
  check("it is still a draft", draft.draft);

  await expect("a complete draft is published, by hand", [...publish, commit], 0, "is published", "");
  check(
    "it is public, has its tag and is not latest by force",
    !draft.draft && draft.tag_name === tag && draft.make_latest === "legacy",
  );
  await expect("it says so", ["find", tag], 0, "published=true");
  await expect("publishing again changes nothing", publish, 0, "stays as it is");
  build("third");
  add();
  await expect("attaching again changes nothing", attach, 0, "stays as it is");
  check("the published files stay", draft.files.get(archives[0]).content.toString() === `second ${archives[0]}`);

  const [old, newer, newest] = ["1", "2", "3"].map((digit) => digit.repeat(40));
  releases = [];
  tags = new Map([
    ["v1.10.0", old],
    ["v1.9.0", old],
  ]);
  green = [newer, old];
  const prepare = (what, command, status, text) => expect(what, command, status, text, commit, "pre-release.sh");
  for (const wrong of [
    "v1.11.0",
    "1.11.0-beta.1",
    "v1.11.0-beta",
    "v1.11.0-beta.01",
    "v1.11.0-next.1",
    "v1.11.0-beta.1+x",
  ]) {
    await prepare(`${wrong} is no pre-release`, [wrong], 1, "is no pre-release");
  }
  await prepare("one of a released version is refused", ["v1.10.0-rc.1"], 1, "would come before v1.10.0");
  await prepare("one of an older version is refused", ["v1.9.1-rc.1"], 1, "would come before v1.10.0");
  await prepare("a short commit is refused", ["v1.11.0-beta.1", "2222222"], 1, "all 40 characters");
  await prepare(
    "a commit without a green run is refused",
    ["v1.11.0-beta.1", newest],
    1,
    `has not succeeded for ${newest}`,
  );
  before = [old];
  await prepare(
    "a commit from before the workflow is refused",
    ["v1.11.0-beta.1", old],
    1,
    "is older than the workflow",
  );
  onNpm = ["1.11.0-beta.1"];
  await prepare("a version that is only on npm is refused", ["v1.11.0-beta.1"], 1, "is already on npm");
  onNpm = [];
  check("nothing was made", tags.size === 2 && releases.length === 0 && started.length === 0);

  before = [];
  canStart = false;
  await prepare("if CI does not start, it says so", ["v1.11.0-beta.1"], 1, "Run the job again");
  green = [newest, newer, old];
  canStart = true;
  onNpm = ["1.11.0-beta.1"]; // From this attempt.
  await prepare("a second attempt goes on", ["v1.11.0-beta.1"], 0, `is the tag of ${newer}`);
  const [first] = releases;
  check(
    "the tag stays at its commit, with one draft",
    tags.get("v1.11.0-beta.1") === newer && releases.length === 1 && started.join() === "v1.11.0-beta.1",
  );
  check(
    "the draft is a pre-release with the changes since the last release",
    first.draft && first.prerelease && first.make_latest === "false" && first.body.endsWith("Changes since v1.10.0"),
  );
  await prepare("the tag never moves", ["v1.11.0-beta.1", newest], 1, "is already the tag of");

  await expect("its files are attached", ["attach", "v1.11.0-beta.1", folder], 0, "has all files");
  first.prerelease = false; // Somebody changed the draft.
  await expect("it is published", ["publish", "v1.11.0-beta.1"], 0, "is published", newer);
  check("it is a pre-release and never the latest", first.prerelease === true && first.make_latest === "false");
  await prepare("a published one is refused", ["v1.11.0-beta.1"], 1, "already published");
  tags.set("v1.11.0-beta.9", newer); // Given up, so nobody got it.
  await prepare("one before another is refused", ["v1.11.0-beta.2"], 1, "v1.11.0-beta.9 is there already");
  await prepare("a chosen commit is taken", ["v1.11.0-beta.10", old], 0, `is the tag of ${old}`);
  check("its notes begin after the pre-release before", releases.at(-1).body.endsWith("Changes since v1.11.0-beta.1"));
  tags.set("v1.11.0", newest);
  await prepare("after the release there are no more", ["v1.11.0-rc.1"], 1, "would come before v1.11.0");
} finally {
  server.close();
  server.closeAllConnections();
  rmSync(folder, { recursive: true });
}
if (failed > 0) {
  console.log(`${failed} checks failed.`);
  process.exitCode = 1;
}
