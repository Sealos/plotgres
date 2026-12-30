import { execFileSync } from "node:child_process";

import { repositoryRoot } from "./site.ts";

const git = (...args: string[]) =>
  execFileSync("git", args, {
    cwd: repositoryRoot,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "ignore"],
    maxBuffer: 64 * 1024 * 1024,
  });

/** The day of the last commit that changed each file, by its path from the root of the repository. */
function read(): Map<string, string> {
  const days = new Map<string, string>();
  try {
    // In a copy with only the last commits, every file seems to be as new as the oldest of them.
    if (git("rev-parse", "--is-shallow-repository").trim() !== "false") {
      return days;
    }
    let day = "";
    for (const line of git(
      "log",
      "--format=@%cs",
      "--name-only",
      "--no-renames",
      "--",
      "docs",
      "benchmark/README.md",
      "website/src",
    ).split("\n")) {
      if (line.startsWith("@")) {
        day = line.slice(1);
      } else if (line !== "" && !days.has(line)) {
        days.set(line, day);
      }
    }
  } catch {
    // Without git, or in a folder that is no repository, the website has no days.
  }
  return days;
}

const days = read();
const newest = (...paths: string[]) =>
  paths
    .map((path) => days.get(path) ?? "")
    .sort()
    .at(-1) || undefined;

/** When a page last changed, such as 2026-12-29, or undefined if nobody can tell. The start page has an empty slug. */
export function lastChange(slug: string): string | undefined {
  switch (slug) {
    case "":
      return newest("website/src/pages/index.astro", "website/src/facts.ts");
    case "benchmarks":
      // scripts/show-benchmark.sh puts the newest results into the page.
      return newest("docs/benchmarks.md", "benchmark/README.md");
    default:
      return newest(`docs/${slug}.md`);
  }
}
