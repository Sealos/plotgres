// Installs the packed packages and the frameworks of the tests into a new folder, and puts the tests there.
//
// usage: node install.ts FILES FOLDER TEST...
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readdirSync } from "node:fs";
import { join } from "node:path";

const [files = "", folder = "", ...tests] = process.argv.slice(2);
const here = import.meta.dirname;
const npm = (cwd: string, ...parameters: string[]) =>
  execFileSync("npm", [...parameters, "--no-audit", "--no-fund", "--loglevel=error"], { cwd, stdio: "inherit", shell: process.platform === "win32" });

mkdirSync(folder, { recursive: true });
for (const name of ["support.ts", "check.ts", "mail.ts", ...tests]) {
  cpSync(join(here, name), join(folder, name));
}
const packed = readdirSync(files).map((name) => join(files, name));
const file = (name: string) => packed.find((path) => path.includes(`plotgres-${name}-`)) ?? "";
/** The small applications, or one of the large ones that a test names: next.test.ts needs large/next. */
const applications = tests.flatMap((test) => {
  const name = test.replace(".test.ts", "");
  return existsSync(join(here, "large", name)) ? [`large/${name}`] : [];
});
for (const name of applications.length > 0 ? applications : ["apps"]) {
  const to = join(folder, name);
  cpSync(join(here, name), to, { recursive: true, filter: (path) => !/node_modules|\.next/.test(path) });
  npm(to, "ci");
  // What people write once the packages are on npm, but with the names of the files.
  const wanted = name === "apps" ? ["core", "express", "fastify", "koa", "hono"] : ["core", name.replace("large/", "")];
  npm(to, "install", "--no-save", ...wanted.map(file));
  if (name !== "apps") {
    npm(to, "run", "build");
  }
}
