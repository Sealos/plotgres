// Tests scripts/release.sh, which otherwise runs only when a version is released. It uses the real GitHub CLI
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
/** Called with each file that arrives, to damage it. */
let whileUploading = (content) => content;

const find = (id) => releases.find((release) => release.id === Number(id));
const show = ({ files, ...release }) => ({
  ...release, name: release.tag_name, body: "Notes", html_url: `http://github.localhost/release/${release.id}`,
  url: `${api}/repos/Sealos/plotgres/releases/${release.id}`, upload_url: `http://uploads.github.localhost/releases/${release.id}/assets{?name,label}`,
  assets: [...files].map(([name, { id, content }]) => ({ id, name, size: content.length, state: "uploaded", url: `${api}/repos/Sealos/plotgres/releases/assets/${id}` })),
});

const routes = [
  ["GET", /^\/repos\/Sealos\/plotgres\/releases\?/, () => releases.map(show)],
  ["GET", /^\/repos\/Sealos\/plotgres\/releases\/tags\/(.+)$/, ([name]) => {
    const release = releases.find(({ tag_name, draft }) => tag_name === name && !draft);
    return release && show(release);
  }],
  ["GET", /^\/repos\/Sealos\/plotgres\/releases\/assets\/(\d+)$/, ([id]) => releases.flatMap(({ files }) => [...files.values()]).find((file) => file.id === Number(id))?.content],
  ["DELETE", /^\/repos\/Sealos\/plotgres\/releases\/assets\/(\d+)$/, ([id]) => {
    for (const { files, immutable } of releases) {
      for (const [name, file] of files) {
        if (file.id === Number(id) && !immutable) {
          files.delete(name);
          return "";
        }
      }
    }
  }],
  ["GET", /^\/repos\/Sealos\/plotgres\/releases\/(\d+)$/, ([id]) => find(id) && show(find(id))],
  ["PATCH", /^\/repos\/Sealos\/plotgres\/releases\/(\d+)$/, ([id], body) => {
    const { draft, tag_name = "untagged", make_latest } = JSON.parse(body);
    return show(Object.assign(find(id), { draft, tag_name, make_latest, immutable: !draft }));
  }],
  ["POST", /^\/releases\/(\d+)\/assets\?.*name=([^&]+)/, ([id, name], content) => {
    const { files, immutable } = find(id);
    if (!immutable && !files.has(name)) {
      files.set(name, { id: nextId++, content: whileUploading(content, name) });
      return { name };
    }
  }],
  ["GET", /^\/repos\/Sealos\/plotgres\/commits\/refs\/tags\/v1\.2\.3$/, () => ({ sha: commit })],
  // How the GitHub CLI finds the draft of a tag.
  ["POST", /^\/graphql$/, (_, body) => {
    const release = releases.find(({ tag_name, draft }) => draft && tag_name === JSON.parse(body).variables.tagName);
    return { data: { repository: { release: release ? { databaseId: release.id, isDraft: true } : null } } };
  }],
];

const server = createServer((request, response) => {
  const parts = [];
  request.on("data", (part) => { parts.push(part); });
  request.on("end", () => {
    // The CLI uses this server as a proxy, so it asks for whole addresses.
    const { pathname, search } = new URL(request.url, api);
    const path = pathname + search;
    for (const [method, pattern, answer] of routes) {
      const found = method === request.method && pattern.exec(path);
      const result = found && answer(found.slice(1), Buffer.concat(parts));
      if (result !== undefined && result !== null && result !== false) {
        const raw = Buffer.isBuffer(result) || result === "";
        response.writeHead(result === "" ? 204 : method === "POST" && path !== "/graphql" ? 201 : 200, { "content-type": raw ? "application/octet-stream" : "application/json" });
        response.end(raw ? result : JSON.stringify(result));
        return;
      }
    }
    response.writeHead(404, { "content-type": "application/json" });
    response.end(JSON.stringify({ message: `Not Found: ${request.method} ${path}` }));
  });
});

const folder = mkdtempSync(join(tmpdir(), "plotgres-release-"));
const archives = ["darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"].map((platform) => `plotgres_${platform}.tar.gz`);
const build = (text) => {
  const sums = archives.map((name) => {
    const content = `${text} ${name}`;
    writeFileSync(join(folder, name), content);
    return `${createHash("sha256").update(content).digest("hex")}  ${name}\n`;
  });
  writeFileSync(join(folder, "SHA256SUMS"), sums.join(""));
};

const run = (command, sha = commit) => new Promise((resolve) => {
  const { port } = server.address();
  const child = spawn(fileURLToPath(new URL("release.sh", import.meta.url)), command, {
    env: {
      PATH: process.env.PATH, HOME: folder, GH_CONFIG_DIR: folder, GH_HOST: "github.localhost", GH_TOKEN: "made-up", GITHUB_SHA: sha,
      http_proxy: `http://127.0.0.1:${port}`, GH_NO_UPDATE_NOTIFIER: "1",
    },
  });
  let output = "";
  child.stdout.on("data", (data) => { output += data; });
  child.stderr.on("data", (data) => { output += data; });
  child.on("close", (status) => { resolve({ status, output }); });
});

let failed = 0;
async function expect(what, command, status, text, sha) {
  const result = await run(command, sha);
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
const add = (values = {}) => releases[releases.push({ id: nextId++, tag_name: tag, draft: true, immutable: false, files: new Map(), ...values }) - 1];

await new Promise((resolve) => { server.listen(0, "127.0.0.1", resolve); });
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
  whileUploading = (content, name) => name.includes("linux_arm64") ? content.subarray(1) : content;
  await expect("a damaged upload is noticed", attach, 1, "is damaged");
  await expect("a draft with a damaged file stays a draft", publish, 1, "is damaged");
  whileUploading = (content) => content;
  await expect("the files are attached again", attach, 0, "has all files");
  build("second");
  await expect("another build replaces all of them", attach, 0, "has all files");
  check("the files are those of the second build", archives.every((name) => draft.files.get(name).content.toString() === `second ${name}`));
  draft.files.set("notes.txt", { id: nextId++, content: Buffer.from("x") });
  await expect("a draft with another file stays a draft", publish, 1, "other files than expected");
  draft.files.delete("notes.txt");
  await expect("a tag that moved is not published", publish, 1, "were built from", "b".repeat(40));
  await expect("by hand, the commit is needed", publish, 1, "Say from which commit", "");
  await expect("by hand, the wrong commit is refused", [...publish, "b".repeat(40)], 1, "were built from", "");
  check("it is still a draft", draft.draft);

  await expect("a complete draft is published, by hand", [...publish, commit], 0, "is published", "");
  check("it is public, has its tag and is not latest by force", !draft.draft && draft.tag_name === tag && draft.make_latest === "legacy");
  await expect("it says so", ["find", tag], 0, "published=true");
  await expect("publishing again changes nothing", publish, 0, "stays as it is");
  build("third");
  add();
  await expect("attaching again changes nothing", attach, 0, "stays as it is");
  check("the published files stay", draft.files.get(archives[0]).content.toString() === `second ${archives[0]}`);
} finally {
  server.close();
  server.closeAllConnections();
  rmSync(folder, { recursive: true });
}
if (failed > 0) {
  console.log(`${failed} checks failed.`);
  process.exitCode = 1;
}
