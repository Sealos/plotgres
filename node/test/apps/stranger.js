// For scripts/test-node-systems.sh: another user of the same machine, who looks for a way to Plotgres. Its argument is the
// number of the process of its program.
import { readdirSync, readFileSync } from "node:fs";

const [pid] = process.argv.slice(2);
const found = [];
const seen = readFileSync(`/proc/${pid}/cmdline`, "latin1");
if (!seen.includes("in-node")) {
  found.push(`this is another process: ${seen}`);
}
if (/PLOTGRES_|postgres:\/\//.test(seen)) {
  found.push("its arguments have settings");
}
for (const [what, look] of [
  ["its environment", () => readFileSync(`/proc/${pid}/environ`)],
  ["its files and pipes", () => readdirSync(`/proc/${pid}/fd`)],
  ["its memory", () => readFileSync(`/proc/${pid}/maps`)],
  ["a right to end it", () => process.kill(Number(pid), "SIGKILL")],
]) {
  try {
    look();
    found.push(what);
  } catch (error) {
    if (!/EACCES|EPERM/.test(error.code)) {
      throw error;
    }
  }
}
for (const kind of ["tcp", "tcp6"]) {
  for (const line of readFileSync(`/proc/net/${kind}`, "utf8").trim().split("\n").slice(1)) {
    const [, local, , state] = line.trim().split(/\s+/);
    if (state === "0A" && !local.startsWith("0B00007F:")) {
      // Docker itself listens there, to look up names.
      found.push(`the port ${local}`);
    }
  }
}
// The names of sockets are in the last column.
found.push(
  ...readFileSync("/proc/net/unix", "utf8")
    .trim()
    .split("\n")
    .slice(1)
    .flatMap((line) => line.trim().split(/\s+/)[7] ?? []),
);
console.log(found.length === 0 ? "nothing" : found.join(", "));
