import { execFileSync } from "node:child_process";

import { repositoryRoot } from "./site.ts";

const git = (...args: string[]) => execFileSync("git", args, { cwd: repositoryRoot, encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });

/** The day of the last commit that changed each file, by its path from the root of the repository. */
const days = new Map<string, string>();
// In a copy with only the last commits, every file seems to be as new as the oldest of them.
if (git("rev-parse", "--is-shallow-repository").trim() === "false") {
  let day = "";
  for (const line of git("log", "--format=@%cs", "--name-only", "--no-renames", "--", "docs", "website/src/pages").split("\n")) {
    if (line.startsWith("@")) {
      day = line.slice(1);
    } else if (line !== "" && !days.has(line)) {
      days.set(line, day);
    }
  }
}

/** Such as 2026-12-29, or undefined if nobody can tell. */
export const lastChange = (path: string): string | undefined => days.get(path);
