// Checks the built website and the examples of the documentation.
//   - every link inside the website leads to a page, and its anchor to an element
//   - every link to a file on GitHub leads to a file of this repository
//   - every page forbids requests to other hosts, and asks for none
//   - every page has one title, a description, and an alternative text for each image
//   - the documented settings are the ones that the server reads
//   - the shell examples have no syntax errors
// Links to other websites are not opened, so that their problems do not fail a build.
import { spawnSync } from "node:child_process";
import { existsSync, globSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { ELEMENT_NODE, parse, walkSync } from "ultrahtml";

import { base, docsRoot, origin, repository, repositoryRoot } from "../src/site.ts";

const problems: string[] = [];
const root = "dist";

interface Element {
  name: string;
  attributes: Record<string, string>;
}

function read(file: string): Element[] {
  const elements: Element[] = [];
  walkSync(parse(readFileSync(join(root, file), "utf8")), (node) => {
    if (node.type === ELEMENT_NODE) {
      elements.push({ name: node.name, attributes: node.attributes });
    }
  });
  return elements;
}

const unescape = (text: string) => text.replace(/&#(?:38|x26);|&amp;/gi, "&");
const files = globSync("**/*.html", { cwd: root });
const pages = new Map(files.map((file) => [file, read(file)]));
const anchors = new Map(
  [...pages].map(([file, elements]) => [file, new Set(elements.map(({ attributes }) => attributes.id))]),
);

/** The file that GitHub Pages serves for a path, or undefined. */
function fileOf(path: string): string | undefined {
  const file = decodeURI(path.slice(base.length)) + (path.endsWith("/") ? "index.html" : "");
  return path.startsWith(base) && existsSync(join(root, file)) ? file : undefined;
}

/** Attributes that make the browser load something, unlike the target of a link. */
function loaded({ name, attributes }: Element): string[] {
  const urls = [attributes.src, attributes.poster, attributes.data, name === "use" || name === "image" ? attributes.href : undefined];
  for (const candidate of [attributes.srcset, attributes.imagesrcset]) {
    urls.push(...(candidate ?? "").split(",").map((item) => item.trim().split(" ")[0]));
  }
  if (name === "link" && !["canonical", "alternate"].includes(attributes.rel ?? "")) {
    urls.push(attributes.href);
  }
  return urls.filter((url): url is string => url !== undefined && url !== "");
}

let links = 0;
function checkInternal(file: string, url: URL) {
  links++;
  const target = fileOf(url.pathname);
  if (target === undefined) {
    problems.push(`${file}: ${url.pathname} does not exist`);
  } else if (url.hash !== "" && !anchors.get(target)?.has(decodeURIComponent(url.hash.slice(1)))) {
    problems.push(`${file}: ${url.pathname} has no anchor ${url.hash}`);
  }
}

for (const [file, elements] of pages) {
  const address = new URL(base + file.replace(/index\.html$/, ""), origin);
  const report = (problem: string) => problems.push(`${file}: ${problem}`);

  for (const element of elements) {
    for (const value of loaded(element)) {
      const url = new URL(unescape(value), address);
      if (url.protocol === "data:") {
        continue;
      }
      if (url.origin === origin) {
        checkInternal(file, url);
      } else {
        report(`<${element.name}> loads ${value} from another host`);
      }
    }
    if (element.name === "a" && element.attributes.href !== undefined) {
      const url = new URL(unescape(element.attributes.href), address);
      const source = new RegExp(`^${repository}/(?:blob|tree|edit)/master/([^?#]+)`).exec(url.href)?.[1];
      if (url.origin === origin) {
        checkInternal(file, url);
      } else if (source !== undefined && !existsSync(repositoryRoot + decodeURI(source))) {
        report(`${source} is not a file of this repository`);
      }
    }
    if (element.name === "img" && element.attributes.alt === undefined) {
      report(`${element.attributes.src} has no alternative text`);
    }
  }

  const policies = elements.filter(
    ({ name, attributes }) => name === "meta" && attributes["http-equiv"]?.toLowerCase() === "content-security-policy",
  );
  const policy = unescape(policies[0]?.attributes.content ?? "").replaceAll("&#39;", "'");
  if (!policy.includes("default-src 'none'") || /https?:|\*/.test(policy)) {
    report("the content security policy allows other hosts, or is missing");
  }
  // The policy applies only to what comes after it.
  const position = elements.indexOf(policies[0]!);
  if (elements.slice(0, position).some((element) => element.name === "script" || loaded(element).length > 0)) {
    report("something is loaded before the content security policy");
  }

  for (const [what, count] of [
    ["<h1>", elements.filter(({ name }) => name === "h1").length],
    ["description", elements.filter(({ name, attributes }) => name === "meta" && attributes.name === "description").length],
  ] as const) {
    if (count !== 1) {
      report(`has ${count} × ${what} instead of one`);
    }
  }
}

for (const file of globSync("**/*.css", { cwd: root })) {
  for (const [, url] of readFileSync(join(root, file), "utf8").matchAll(/(?:url\(|@import\s+)["']?((?:https?:)?\/\/[^"')\s]+)/g)) {
    problems.push(`${file}: loads ${url} from another host`);
  }
}

const settings = (text: string) => new Set(text.match(/\b(?:PLOTGRES_[A-Z_]*[A-Z]|DATABASE_URL)\b/g));
const code = readFileSync(`${repositoryRoot}internal/config/config.go`, "utf8");
const inCode = settings(code);
// These can also be read from a file, and the code derives the name of that setting.
for (const [, name] of code.matchAll(/valueOrFile\(getenv, "(\w+)"\)/g)) {
  inCode.add(`${name}_FILE`);
}
const documented = settings(
  readFileSync(`${docsRoot}configuration.md`, "utf8").split("\n").filter((line) => line.startsWith("| `")).map((line) => line.split("|")[1]).join("\n"),
);
for (const name of inCode.difference(documented)) {
  problems.push(`docs/configuration.md: the setting ${name} of internal/config/config.go is missing`);
}
for (const name of documented.difference(inCode)) {
  problems.push(`docs/configuration.md: the server has no setting ${name}`);
}

let examples = 0;
for (const file of globSync("**/*.md", { cwd: docsRoot })) {
  for (const [, code] of readFileSync(docsRoot + file, "utf8").matchAll(/^```sh\n([\s\S]*?)^```$/gm)) {
    examples++;
    // Placeholders such as <folder> would be redirections.
    const { status, stderr } = spawnSync("bash", ["-n"], { input: code!.replace(/<[a-z ]+>/g, "PLACEHOLDER"), encoding: "utf8" });
    if (status !== 0) {
      problems.push(`docs/${file}: a shell example has an error: ${stderr.trim()}`);
    }
  }
}

if (files.length === 0) {
  problems.push("there is no built website in dist");
}
if (problems.length > 0) {
  console.error([...new Set(problems)].join("\n"));
  process.exit(1);
}
console.log(`Checked ${files.length} pages, ${links} internal links and files, ${inCode.size} settings and ${examples} shell examples.`);
