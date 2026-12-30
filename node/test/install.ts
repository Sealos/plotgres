// Installs the packed packages and the frameworks of the tests into a new folder, and puts the tests there.
//
// usage: node install.ts FILES FOLDER TEST...
import { spawn } from "node:child_process";
import { once } from "node:events";
import { cpSync, existsSync, mkdirSync } from "node:fs";
import { join } from "node:path";

import { startRegistry } from "./registry.ts";

const [files = "", folder = "", ...tests] = process.argv.slice(2);
const here = import.meta.dirname;
const { server, port, versions } = await startRegistry(files);
const npm = async (cwd: string, ...parameters: string[]) => {
  const all = [
    ...parameters,
    "--no-audit",
    "--no-fund",
    "--loglevel=error",
    `--@plotgres:registry=http://127.0.0.1:${String(port)}/`,
  ];
  const [code] = (await once(
    spawn("npm", all, { cwd, stdio: "inherit", shell: process.platform === "win32" }),
    "exit",
  )) as [number | null];
  if (code !== 0) {
    throw new Error(`npm ${parameters.join(" ")} ended with ${String(code)}`);
  }
};

mkdirSync(folder, { recursive: true });
for (const name of ["support.ts", "check.ts", "mail.ts", ...tests]) {
  cpSync(join(here, name), join(folder, name));
}
/** The small applications, or one of the large ones that a test names: next.test.ts needs large/next. */
const applications = tests.flatMap((test) => {
  const name = test.replace(".test.ts", "");
  return existsSync(join(here, "large", name)) ? [`large/${name}`] : [];
});
for (const name of applications.length > 0 ? applications : ["apps"]) {
  const to = join(folder, name);
  cpSync(join(here, name), to, { recursive: true, filter: (path) => !/node_modules|\.next/.test(path) });
  await npm(to, "ci");
  // What people write once the packages are on npm. It brings the program for this system.
  const wanted = name === "apps" ? ["core", "express", "fastify", "koa", "hono"] : ["core", name.replace("large/", "")];
  await npm(
    to,
    "install",
    "--no-save",
    ...wanted.map((one) => `@plotgres/${one}@${versions.get(`@plotgres/${one}`) ?? ""}`),
  );
  if (name !== "apps") {
    await npm(to, "run", "build");
  }
}
server.close();
