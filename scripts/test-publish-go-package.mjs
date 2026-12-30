// Tests scripts/publish-go-package.sh, which otherwise runs only when a version is published, and whose mistakes nobody can
// correct. It uses Git with repositories on this computer, one of which stands for GitHub.
//
// usage: node scripts/test-publish-go-package.mjs
import { execFileSync, spawnSync } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const work = mkdtempSync(join(tmpdir(), "plotgres-go-"));
const [origin, clone, webapp, bundle] = ["origin.git", "clone", "web-app", "package.bundle"].map((name) =>
  join(work, name),
);
const version = "v1.2.0-beta.3";
const main = "github.com/Sealos/plotgres";
const env = {
  PATH: process.env.PATH,
  HOME: work,
  GIT_AUTHOR_NAME: "Test",
  GIT_AUTHOR_EMAIL: "test@example.com",
  GIT_COMMITTER_NAME: "Test",
  GIT_COMMITTER_EMAIL: "test@example.com",
  GIT_CONFIG_GLOBAL: "/dev/null",
};
const git = (...args) => execFileSync("git", args, { cwd: clone, env, encoding: "utf8", stdio: "pipe" }).trim();
const write = (name, text) => {
  mkdirSync(join(clone, name, ".."), { recursive: true });
  writeFileSync(join(clone, name), text);
};
const onOrigin = () => git("ls-remote", "origin", `refs/tags/go/${version}`).split("\t")[0];

let failed = 0;
function check(what, good, detail = "") {
  console.log(`${good ? "ok   " : "FAIL "} ${what}`);
  if (!good) {
    failed++;
    console.log(detail);
  }
}

const goMod = `module ${main}/go\n\nrequire ${main} ${version}\n\nrequire (\n\texample.com/other v1.0.0 // indirect\n)\n`;
/** Makes the commit of a package as scripts/go-package.sh does, with what change does to it, and the bundle. */
function build(change = () => {}, after = version) {
  git("checkout", "--quiet", "--detach", after);
  rmSync(join(clone, "go/webapp"), { recursive: true });
  cpSync(webapp, join(clone, "go/webapp"), { recursive: true });
  write("go/THIRD-PARTY-LICENSES.txt", "MIT\n");
  write("go/go.mod", goMod);
  write("go/go.sum", `${main} ${version} h1:abc=\n`);
  rmSync(join(clone, ".github"), { recursive: true });
  change();
  git("add", "--all");
  git("commit", "--quiet", "--message", "package");
  git("tag", "--force", `go/${version}`);
  git("bundle", "create", bundle, `refs/tags/go/${version}`, `^${after}`);
  git("checkout", "--quiet", "--detach", version);
  git("tag", "--delete", `go/${version}`); // The job that pushes it does not have it.
}
function publish(what, status, text, asked = version) {
  const result = spawnSync(join(clone, "scripts/publish-go-package.sh"), [asked, bundle, webapp], {
    env,
    encoding: "utf8",
  });
  const output = result.stdout + result.stderr;
  check(what, result.status === status && output.includes(text), `      status ${result.status}:\n${output}`);
}

try {
  mkdirSync(join(webapp, "assets"), { recursive: true });
  writeFileSync(join(webapp, "index.html"), "<p>Plotgres</p>");
  writeFileSync(join(webapp, "assets/app.js.br"), Buffer.from([1, 13, 10, 0, 255]));
  execFileSync("git", ["init", "--quiet", "--bare", origin], { env });
  execFileSync("git", ["clone", "--quiet", origin, clone], { env, stdio: "pipe" });
  write(".gitattributes", readFileSync(new URL("../.gitattributes", import.meta.url)));
  write("README.md", "Plotgres\n");
  write(".github/workflows/ci.yml", "on: push\n");
  write("go/webapp/index.html", "The web app is missing.");
  write("go/plotgres.go", "package plotgres\n");
  write("go/go.mod", `module ${main}/go\n\nrequire ${main} v0.0.0\n\nreplace ${main} => ../\n`);
  mkdirSync(join(clone, "scripts"));
  const script = "scripts/publish-go-package.sh";
  cpSync(fileURLToPath(new URL("publish-go-package.sh", import.meta.url)), join(clone, script));
  git("add", "--all");
  git("commit", "--quiet", "--message", "one");
  git("tag", version);
  git("push", "--quiet", "origin", "HEAD:refs/heads/master");

  build();
  publish("a version that is not on GitHub is refused", 1, "is missing");
  git("push", "--quiet", "origin", version);
  publish("only a version is taken", 2, "usage", "master");

  for (const [what, change, text] of [
    ["another file", () => write("README.md", "Changed\n"), "changes other files too: README.md"],
    ["other code of the package", () => write("go/plotgres.go", "package other\n"), "go/plotgres.go"],
    ["a new file", () => write("go/more.go", "package plotgres\n"), "go/more.go"],
    ["another web app", () => write("go/webapp/index.html", "Other"), "another web app"],
    ["one file less", () => rmSync(join(clone, "go/webapp/assets/app.js.br")), "another web app"],
    ["workflows", () => write(".github/workflows/ci.yml", "on: push\n"), "has workflows"],
    ["a link", () => symlinkSync("index.html", join(clone, "go/webapp/link")), "something that is no file"],
    ["no licences", () => write("go/THIRD-PARTY-LICENSES.txt", ""), "no licences"],
    ["a replace", () => write("go/go.mod", `${goMod}\nreplace ${main} => ../\n`), "still replaces"],
    ["replaces in brackets", () => write("go/go.mod", `${goMod}\nreplace (\n\ta => ../\n)\n`), "still replaces"],
    ["another version", () => write("go/go.mod", goMod.replace(version, `${version}0`)), "go.mod does not need"],
    ["no checksum", () => write("go/go.sum", ""), "no checksum"],
  ]) {
    build(change);
    publish(`a package with ${what} is refused`, 1, text);
  }
  check("nothing was pushed", onOrigin() === "");

  build();
  publish("the package is published", 0, "");
  const first = onOrigin();
  check(
    "only its tag is there",
    first !== "" && git("ls-remote", "--heads", "--tags", "origin").split("\n").length === 3,
    git("ls-remote", "--heads", "--tags", "origin"),
  );
  env.GIT_COMMITTER_DATE = "2030-01-01T00:00:00Z";
  build();
  publish("the same package again is fine", 0, "is there already, with the same contents");
  writeFileSync(join(webapp, "index.html"), "<p>Another build</p>");
  build();
  publish("another package with the same version is refused", 1, "with other contents, and stays");
  check("the tag never moves", onOrigin() === first);

  write("README.md", "Two\n");
  git("commit", "--quiet", "--all", "--message", "two");
  git("tag", "v1.2.0-beta.4");
  build(() => {}, "v1.2.0-beta.4");
  publish("a package that belongs to another commit is refused", 1, "does not come right after");
} finally {
  rmSync(work, { recursive: true });
}
if (failed > 0) {
  console.log(`${failed} checks failed.`);
  process.exitCode = 1;
}
