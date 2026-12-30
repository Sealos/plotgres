// Publishes the packed npm packages, as the job "npm packages / build" of CI made them. A package that is already there with
// the same content is left alone, so it can be started again after a failure.
//
// usage: node scripts/publish-packages.mjs VERSION FOLDER [options for npm publish...]
//
// VERSION is the tag, such as v1.2.3 or v1.2.3-beta.1, and has to be that of the packages in FOLDER.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

/** The programs come before the core, which needs them, and the core before the frameworks. */
export const packages = [
  "linux-x64",
  "linux-arm64",
  "darwin-x64",
  "darwin-arm64",
  "win32-x64",
  "win32-arm64",
  "core",
  "express",
  "fastify",
  "hono",
  "koa",
  "nestjs",
  "next",
];

const versionPattern = /^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$/;

/** Orders versions as npm does: 1.2.0-beta.9, 1.2.0-beta.10, 1.2.0. */
export function compareVersions(a, b) {
  const [first, second] = [a, b].map((version) => {
    const parts = versionPattern.exec(version);
    if (parts === null) {
      throw new Error(`${version} is no version`);
    }
    return { numbers: parts.slice(1, 4).map(Number), before: parts[4]?.split(".") };
  });
  for (const [i, number] of first.numbers.entries()) {
    if (number !== second.numbers[i]) {
      return number - second.numbers[i];
    }
  }
  if (first.before === undefined || second.before === undefined) {
    return Number(second.before !== undefined) - Number(first.before !== undefined);
  }
  for (let i = 0; i < Math.max(first.before.length, second.before.length); i++) {
    const [x, y] = [first.before[i], second.before[i]];
    if (x === y) {
      continue;
    }
    if (x === undefined || y === undefined) {
      return x === undefined ? -1 : 1;
    }
    const areNumbers = [x, y].map((part) => /^\d+$/.test(part));
    if (areNumbers[0] && areNumbers[1]) {
      return Number(x) - Number(y);
    }
    return areNumbers[0] === areNumbers[1] ? (x < y ? -1 : 1) : areNumbers[0] ? -1 : 1;
  }
  return 0;
}

/**
 * The tag for a version, when these are there already. Whoever asks for no version gets `latest`, and `next` is for versions
 * before a release. Both only move forward: a fix to an old version, or an old one that is published again, gets another.
 */
export function tagFor(version, published) {
  const isBefore = version.includes("-");
  const rivals = published.filter((other) => versionPattern.test(other) && (isBefore || !other.includes("-")));
  if (rivals.every((other) => compareVersions(other, version) <= 0)) {
    return isBefore ? "next" : "latest";
  }
  return `release-${version.split(".", 2).join(".")}`;
}

/** What npm knows about a package. It fails if npm does not answer, because a guess could move a tag back. */
async function look(name) {
  for (let attempt = 1; ; attempt++) {
    try {
      const response = await fetch(`https://registry.npmjs.org/@plotgres%2f${name}`, {
        signal: AbortSignal.timeout(20_000),
      });
      if (!response.ok) {
        throw new Error(`npm answered ${response.status} for @plotgres/${name}`);
      }
      return (await response.json()).versions;
    } catch (error) {
      if (attempt === 5) {
        throw error;
      }
      await new Promise((resolve) => {
        setTimeout(resolve, attempt * 2000);
      });
    }
  }
}

async function publish(tag, folder, options) {
  const version = tag.slice(1);
  if (!tag.startsWith("v") || !versionPattern.test(version)) {
    throw new Error(`${tag} is no version such as v1.2.3 or v1.2.3-beta.1`);
  }
  const files = packages.map((name) => `plotgres-${name}-${version}.tgz`);
  const found = readdirSync(folder).filter((file) => file.endsWith(".tgz"));
  if (found.length !== files.length || files.some((file) => !found.includes(file))) {
    throw new Error(
      `${folder} must have these files and no others:\n${files.join("\n")}\nIt has:\n${found.join("\n")}`,
    );
  }
  // All are compared before the first one is published. Each has the commit in it, so those of another commit differ.
  const plan = [];
  for (const [i, name] of packages.entries()) {
    const file = `${folder}/${files[i]}`;
    const known = await look(name);
    const there = known[version];
    if (
      there !== undefined &&
      there.dist.integrity !== `sha512-${createHash("sha512").update(readFileSync(file)).digest("base64")}`
    ) {
      throw new Error(
        `@plotgres/${name} ${version} is already there, from another build. Run the failed job of that build again, or publish a new version.`,
      );
    }
    plan.push({ name, file, isThere: there !== undefined });
  }
  for (const { name, file, isThere } of plan) {
    if (isThere) {
      console.log(`@plotgres/${name} ${version} is already there.`);
    } else {
      // Looked up again, because somebody can publish another version at the same time.
      const distTag = tagFor(version, Object.keys(await look(name)));
      console.log(`@plotgres/${name} ${version} gets the tag ${distTag}.`);
      execFileSync("npm", ["publish", file, "--access", "public", "--tag", distTag, ...options], { stdio: "inherit" });
    }
  }
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  const [tag, folder, ...options] = process.argv.slice(2);
  if (tag === undefined || folder === undefined) {
    throw new Error("usage: node scripts/publish-packages.mjs VERSION FOLDER [options for npm publish...]");
  }
  await publish(tag, folder, options);
}
