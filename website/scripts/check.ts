// Checks the built website and the examples of the documentation.
//   - every link inside the website leads to a page, and its anchor to an element
//   - the anchors of headings that were renamed are still there
//   - every link to a file on GitHub leads to a file of this repository
//   - every page forbids requests to other hosts, asks for none, and allows what it needs itself
//   - every page has one title, a description, and an alternative text for each image
//   - titles and descriptions for search engines are there once and have a sensible length
//   - structured data can be read, and leads to pages that exist
//   - the sitemap has every page but those that are left out on purpose, and llms.txt every document
//   - the documented settings are the ones that the server reads
//   - the page with the examples of charts has the SQL and a picture of each, and the pictures are there
//   - the shell, YAML and JSON examples have no syntax errors, and Docker Compose accepts its files
// Links to other websites are not opened, so that their problems do not fail a build.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, globSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { ELEMENT_NODE, parse, walkSync } from "ultrahtml";
import { parseAllDocuments } from "yaml";

import { howTo, pages as documents } from "../sidebar.ts";
import { checkPage, dashboards, pictureOf, questions, themes } from "../src/chart-examples.ts";
import { base, docsRoot, name as product, origin, repository, repositoryRoot } from "../src/site.ts";

const problems: string[] = [];
const root = "dist";
/** The app itself, which `make demo` builds. It is not always there. */
const demoPage = "demo/index.html";

const structuredData = "application/ld+json";

interface Element {
  name: string;
  attributes: Record<string, string>;
  /** Only of scripts and styles, which have no elements inside. */
  content: string;
}

function read(file: string): Element[] {
  const elements: Element[] = [];
  // The button that copies an example has its code in an attribute, where the parser would take HTML for elements.
  const html = readFileSync(join(root, file), "utf8").replace(/ data-code="[^"]*"/g, "");
  walkSync(parse(html), (node) => {
    if (node.type === ELEMENT_NODE) {
      const content = ["script", "style"].includes(node.name) ? (node.children[0]?.value ?? "") : "";
      elements.push({ name: node.name, attributes: node.attributes, content });
    }
  });
  return elements;
}

/** As people read it. */
const decode = (text: string) =>
  text
    .replace(/&#(\d+);/g, (_, code) => String.fromCodePoint(Number(code)))
    .replaceAll("&quot;", '"')
    .replaceAll("&lt;", "<")
    .replaceAll("&gt;", ">")
    .replaceAll("&amp;", "&");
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
  const urls = [
    attributes.src,
    attributes.poster,
    attributes.data,
    name === "use" || name === "image" ? attributes.href : undefined,
  ];
  for (const candidate of [attributes.srcset, attributes.imagesrcset]) {
    urls.push(...(candidate ?? "").split(",").map((item) => item.trim().split(" ")[0]));
  }
  if (name === "link" && !["canonical", "alternate"].includes(attributes.rel ?? "")) {
    urls.push(attributes.href);
  }
  return urls.filter((url): url is string => url !== undefined && url !== "");
}

/**
 * What the content security policy must allow for this page to work, and may allow
 * at most. It is written again here, so that a mistake in the policy is noticed.
 */
function neededSources(file: string, elements: Element[]): Record<string, string[]> {
  if (file === demoPage) {
    return {
      "default-src": ["'none'"],
      // Only its workers compile WebAssembly, and they do not have the policy of the page.
      "script-src": ["'self'"],
      // The libraries for charts and the editor add styles.
      "style-src": ["'self'", "'unsafe-inline'"],
      "img-src": ["'self'", "data:"],
      "font-src": ["'self'"],
      "connect-src": ["'self'"],
      "worker-src": ["'self'"],
      "base-uri": ["'none'"],
      "form-action": ["'self'"],
    };
  }
  const inline = (name: string) =>
    elements
      // Structured data does not run.
      .filter(
        (element) =>
          element.name === name && element.attributes.src === undefined && element.attributes.type !== structuredData,
      )
      .map(({ content }) => `'sha256-${createHash("sha256").update(content).digest("base64")}'`);
  return {
    "default-src": ["'none'"],
    // The search is WebAssembly.
    "script-src": ["'self'", "'wasm-unsafe-eval'", ...inline("script")],
    "style-src": ["'self'", ...inline("style")],
    // The colours of highlighted code.
    "style-src-attr": ["'unsafe-inline'"],
    "img-src": ["'self'", "data:"],
    // The index of the search, and its worker.
    "connect-src": ["'self'"],
    "worker-src": ["'self'"],
    "base-uri": ["'none'"],
    "form-action": ["'none'"],
  };
}

/** Anchors of headings that have another name now. Release notes and other websites link to them, so they stay. */
const earlierAnchors: Record<string, readonly string[]> = {
  "daily-use": [
    "help-with-sql",
    "questions-without-sql",
    "see-who-comes-back",
    "see-how-values-spread",
    "pasted-lists",
    "earlier-versions",
    "events",
    "go-deeper-with-a-click",
    "next-steps",
    "export-to-excel",
    "show-a-dashboard-on-a-screen-on-the-wall",
    "what-else-to-know",
  ],
  configuration: ["help-with-sql"],
  api: ["help-with-sql", "pasted-lists"],
  security: [
    "a-second-factor",
    "earlier-versions",
    "dashboards-inside-of-other-sites",
    "help-with-sql-leaves-plotgres",
    "pasted-lists",
  ],
  sharing: ["show-it-inside-of-another-site"],
  "who-it-is-for": ["it-fits-if", "it-does-not-fit-if"],
};
for (const [page, ids] of Object.entries(earlierAnchors)) {
  for (const id of ids.filter((each) => anchors.get(`${page}/index.html`)?.has(each) !== true)) {
    problems.push(`${page}/index.html: the earlier anchor #${id} is gone, and old links lead to it`);
  }
}

let links = 0;
function checkInternal(file: string, url: URL) {
  links++;
  const target = fileOf(url.pathname);
  if (target === undefined && url.pathname === `${base}demo/`) {
    console.warn(`${file}: the demo is not built, so the link to it leads nowhere`);
  } else if (target === undefined) {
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
    if (element.name === "link" && element.attributes.rel === "alternate") {
      checkInternal(file, new URL(unescape(element.attributes.href!), address));
    }
    if (element.name === "img" && element.attributes.alt === undefined) {
      report(`${element.attributes.src} has no alternative text`);
    }
  }

  const policies = elements.filter(
    ({ name, attributes }) => name === "meta" && attributes["http-equiv"]?.toLowerCase() === "content-security-policy",
  );
  const policy = unescape(policies[0]?.attributes.content ?? "").replaceAll("&#39;", "'");
  const directives = new Map(
    policy.split(";").map((directive) => {
      const [name = "", ...sources] = directive.trim().split(/\s+/);
      return [name, new Set(sources)];
    }),
  );
  if (policies.length !== 1) {
    report(`has ${policies.length} content security policies instead of one`);
  } else {
    const needed = new Map(
      Object.entries(neededSources(file, elements)).map(([name, sources]) => [name, new Set(sources)]),
    );
    for (const name of new Set([...needed.keys(), ...directives.keys()])) {
      const expected = needed.get(name) ?? new Set();
      const actual = directives.get(name) ?? new Set();
      for (const source of expected.difference(actual)) {
        report(`the content security policy lacks ${name} ${source}, which the page needs`);
      }
      for (const source of actual.difference(expected)) {
        report(`the content security policy allows ${name} ${source}, which the page does not need`);
      }
    }
  }
  // The policy applies only to what comes after it.
  const position = elements.indexOf(policies[0]!);
  if (elements.slice(0, position).some((element) => element.name === "script" || loaded(element).length > 0)) {
    report("something is loaded before the content security policy");
  }

  for (const [what, count] of [
    ["<h1>", elements.filter(({ name }) => name === "h1").length],
    [
      "description",
      elements.filter(({ name, attributes }) => name === "meta" && attributes.name === "description").length,
    ],
  ] as const) {
    if (count !== 1) {
      report(`has ${count} × ${what} instead of one`);
    }
  }
}

const text = (file: string) => (existsSync(join(root, file)) ? readFileSync(join(root, file), "utf8") : "");
const slugs = Object.values(documents).flat();
/** A page of this website, for each address in it. */
const known = new Map<string, string>();

for (const [file, elements] of pages) {
  const report = (problem: string) => problems.push(`${file}: ${problem}`);
  const meta = (key: string) =>
    elements.find(({ name, attributes }) => name === "meta" && [attributes.name, attributes.property].includes(key))
      ?.attributes.content;
  // Neither is for search engines to list: the app itself, and the page for a wrong address.
  if (file === demoPage) {
    continue;
  }
  const robots = elements.filter(
    ({ name, attributes }) => name === "meta" && /^(robots|.*bot)$/i.test(attributes.name ?? ""),
  );
  if (file === "404.html") {
    if (robots.length !== 1 || robots[0]!.attributes.content !== "noindex") {
      report("search engines may list the page for a wrong address");
    }
    continue;
  }
  if (robots.length > 0) {
    report(`tells search engines "${robots[0]!.attributes.content}"`);
  }
  const address = `${origin}${base}${file.replace(/index\.html$/, "")}`;
  const canonical = elements.filter(({ name, attributes }) => name === "link" && attributes.rel === "canonical");
  if (canonical.length !== 1 || canonical[0]!.attributes.href !== address) {
    report(`the canonical address is not ${address}`);
  }

  // Pictures inside the page can have titles too.
  const titles = elements
    .slice(
      0,
      elements.findIndex(({ name }) => name === "body"),
    )
    .filter(({ name }) => name === "title");
  if (titles.length !== 1) {
    report(`has ${titles.length} × <title> instead of one`);
  }
  const title = decode(/<title>([^<]*)<\/title>/.exec(text(file))?.[1] ?? "");
  const description = decode(meta("description") ?? "");
  for (const [what, value, least, most] of [
    ["title", title, 25, 65],
    ["description", description, 100, 160],
  ] as const) {
    if (value.length < least || value.length > most) {
      report(
        `the ${what} has ${value.length} characters, and search results have room for ${least} to ${most}: ${value}`,
      );
    }
    if (known.has(value)) {
      report(`has the same ${what} as ${known.get(value)}`);
    }
    known.set(value, file);
  }
  if (!title.includes(product)) {
    report(`the title does not name ${product}`);
  }
  if (!/[.?]$/.test(description)) {
    report("the description does not end with a sentence");
  }
  for (const key of ["og:title", "og:description", "og:type", "og:url", "og:image", "og:image:alt", "twitter:card"]) {
    if (!meta(key)) {
      report(`has no ${key}`);
    }
  }

  const levels = elements.map(({ name }) => Number(/^h([1-6])$/.exec(name)?.[1])).filter((level) => level > 0);
  levels.slice(levels.indexOf(1)).reduce((before, level) => {
    if (level > before + 1) {
      report(`a heading of level ${level} comes after one of level ${before}`);
    }
    return level;
  });

  const kinds = elements
    .filter(({ name, attributes }) => name === "script" && attributes.type === structuredData)
    .map(({ content }) => {
      try {
        const data = JSON.parse(content) as Record<string, unknown>;
        for (const [, url] of content.matchAll(/"(https?:[^"]+)"/g)) {
          if (url!.startsWith(origin)) {
            checkInternal(file, new URL(url!));
          }
        }
        if (/"(?:aggregateRating|review)"/.test(content)) {
          report("the structured data has a rating, and nobody gave one");
        }
        return data["@context"] === "https://schema.org" ? String(data["@type"]) : "";
      } catch (error) {
        return String(error);
      }
    });
  const slug = file.replace(/\/?index\.html$/, "");
  const expected =
    slug === "" ? ["SoftwareApplication"] : ["BreadcrumbList", ...(howTo.includes(slug) ? ["TechArticle"] : [])];
  if (kinds.toSorted().join() !== expected.join()) {
    report(`the structured data is ${kinds.join(", ") || "missing"} instead of ${expected.join(", ")}`);
  }
}

const inSitemap = new Set(
  globSync("sitemap-[0-9]*.xml", { cwd: root }).flatMap((file) =>
    [...text(file).matchAll(/<loc>([^<]+)<\/loc>/g)].map(([, url]) => url!),
  ),
);
const wanted = new Set(
  ["", "demo/", ...[...documents.use, ...documents.guides].map((slug) => `${slug}/`)].map(
    (path) => `${origin}${base}${path}`,
  ),
);
for (const url of wanted.symmetricDifference(inSitemap)) {
  problems.push(`the sitemap ${inSitemap.has(url) ? "has" : "lacks"} ${url}`);
}
if (!text("robots.txt").includes(`Sitemap: ${origin}${base}sitemap-index.xml`)) {
  problems.push("robots.txt does not name the sitemap");
}
if (/^Disallow:\s*\S/m.test(text("robots.txt"))) {
  problems.push("robots.txt keeps search engines away");
}

// What programs read in place of the pages. Links in it have to work from anywhere.
for (const slug of slugs) {
  if (!text("llms.txt").includes(`(${origin}${base}${slug}/index.md): `)) {
    problems.push(`llms.txt: ${slug} is missing`);
  }
}
for (const slug of [...documents.use, ...documents.guides]) {
  if (!text("llms-full.txt").includes(`<${origin}${base}${slug}/>`)) {
    problems.push(`llms-full.txt: ${slug} is missing`);
  }
}
for (const slug of documents.guides) {
  if (!pages.get("index.html")?.some(({ name, attributes }) => name === "a" && attributes.href === `${base}${slug}/`)) {
    problems.push(`index.html: has no link to ${slug}`);
  }
}
for (const file of ["llms.txt", "llms-full.txt", ...slugs.map((slug) => `${slug}/index.md`)]) {
  for (const [, target] of text(file)
    .replace(/^( *)```[\s\S]*?^\1```$|`[^`\n]+`/gm, "")
    .matchAll(/\]\(([^)\s]+)\)/g)) {
    if (!/^https?:/.test(target!) && (file === "llms-full.txt" || !target!.startsWith("#"))) {
      problems.push(`${file}: the link to ${target} works only from there`);
    } else if (target!.startsWith(origin)) {
      const url = new URL(target!);
      // The anchors are checked in the pages.
      url.hash = "";
      checkInternal(file, url);
    }
  }
}

for (const file of globSync("**/*.css", { cwd: root })) {
  for (const [, url] of readFileSync(join(root, file), "utf8").matchAll(
    /(?:url\(|@import\s+)["']?((?:https?:)?\/\/[^"')\s]+)/g,
  )) {
    problems.push(`${file}: loads ${url} from another host`);
  }
}

const settings = (text: string) => new Set(text.match(/\bPLOTGRES_[A-Z_]*[A-Z]\b/g));
// The chart lists every setting of the server, which a test of internal/config makes sure of.
const inCode = settings(readFileSync(`${repositoryRoot}charts/plotgres/templates/_env.tpl`, "utf8"));
const documented = settings(
  readFileSync(`${docsRoot}configuration.md`, "utf8")
    .split("\n")
    .filter((line) => line.startsWith("| `"))
    .map((line) => line.split("|")[1])
    .join("\n"),
);
for (const name of inCode.difference(documented)) {
  problems.push(`docs/configuration.md: the setting ${name} of the server is missing`);
}
for (const name of documented.difference(inCode)) {
  problems.push(`docs/configuration.md: the server has no setting ${name}`);
}

const chartPage = checkPage();
problems.push(...chartPage.problems);
if (chartPage.text !== readFileSync(chartPage.page, "utf8")) {
  problems.push("docs/chart-examples.md: has other SQL than docs/examples/charts. Run: make chart-examples");
}
for (const { id } of [...questions, ...dashboards]) {
  for (const picture of themes
    .map((theme) => pictureOf(id, theme))
    .filter((name) => !existsSync(`${docsRoot}images/${name}`))) {
    problems.push(`docs/images/${picture} is missing. Run: make site-images`);
  }
}
for (const name of globSync("*.webp", { cwd: `${docsRoot}images/charts` })) {
  if (
    ![...questions, ...dashboards].some(({ id }) => themes.some((theme) => pictureOf(id, theme) === `charts/${name}`))
  ) {
    problems.push(`docs/images/charts/${name} belongs to no example`);
  }
}

interface Example {
  document: string;
  language: string;
  code: string;
  /** The name in "Save this as `compose.yaml`" before the code, if there is one. */
  file?: string;
}

const examples: Example[] = globSync("**/*.md", { cwd: docsRoot }).flatMap((document) => {
  const text = readFileSync(docsRoot + document, "utf8");
  return [...text.matchAll(/^( *)```([\w-]+)[^\n]*\n([\s\S]*?)^\1```$/gm)].map(
    ([, indent, language, code], index, all) => {
      const start = index === 0 ? 0 : all[index - 1]!.index + all[index - 1]![0].length;
      const file = [...text.slice(start, all[index]!.index).matchAll(/save this as `([^`]+)`/gi)].at(-1)?.[1];
      return { document, language: language!, code: code!.replaceAll(new RegExp(`^${indent}`, "gm"), ""), file };
    },
  );
});

/** The first problem of an example, or undefined. */
function syntaxError({ language, code }: Example): string | undefined {
  switch (language) {
    case "sh":
    case "bash":
    case "shell": {
      // Placeholders such as <folder> would be redirections. An unfinished here-document is only a warning.
      const { stderr } = spawnSync("bash", ["-n"], {
        input: code.replace(/<[a-z ]+>/g, "PLACEHOLDER"),
        encoding: "utf8",
      });
      return stderr.trim() || undefined;
    }
    case "yaml":
    case "yml":
      // Not its warnings: it does not know the tags of Compose, such as !reset.
      return parseAllDocuments(code).flatMap(({ errors }) => errors)[0]?.message;
    case "json":
      try {
        JSON.parse(code);
      } catch (error) {
        return String(error);
      }
  }
  return undefined;
}

for (const example of examples) {
  const error = syntaxError(example);
  if (error !== undefined) {
    problems.push(
      `docs/${example.document}: the ${example.language} example "${example.code.split("\n")[0]}" has an error: ${error}`,
    );
  }
}

// Compose files are the examples with services. Each override is checked on top of
// the file that it extends, with the variables that the installation writes to .env.
const composeFiles = examples.filter(({ language, code }) => /^ya?ml$/.test(language) && /^services:/m.test(code));
const main = composeFiles.filter(({ file }) => file === "compose.yaml");
const variables = Object.fromEntries(
  examples
    .filter(
      ({ document, language, code }) => document === "installation.md" && language === "sh" && /> \.env\b/.test(code),
    )
    .flatMap(({ code }) => [...code.matchAll(/^([A-Z_]+)=/gm)].map(([, name]) => [name!, "example"])),
);
if (main.length !== 1) {
  problems.push(`docs has ${main.length} examples to save as compose.yaml instead of one`);
} else {
  for (const { document, file, code } of composeFiles) {
    if (file !== "compose.yaml" && file !== "compose.override.yaml") {
      problems.push(
        `docs/${document}: write "Save this as \`compose.yaml\`" or \`compose.override.yaml\` before the Compose example`,
      );
      continue;
    }
    const folder = mkdtempSync(join(tmpdir(), "plotgres-site-"));
    try {
      // Compose finds both by itself, as it does for the reader.
      writeFileSync(join(folder, "compose.yaml"), main[0]!.code);
      writeFileSync(join(folder, file), code);
      const { status, stderr, error } = spawnSync("docker", ["compose", "config", "--quiet"], {
        cwd: folder,
        encoding: "utf8",
        env: { PATH: process.env.PATH, HOME: process.env.HOME, ...variables },
      });
      // Compose only warns about a variable that is not set, and uses an empty value.
      if (status !== 0 || /variable is not set/i.test(stderr)) {
        problems.push(`docs/${document}: Docker Compose refuses ${file}: ${error?.message ?? stderr.trim()}`);
      }
    } finally {
      rmSync(folder, { recursive: true });
    }
  }
}

// The demo gives its visitors copies of the work of others. Its build writes this file, and
// these are parts of it from each of its sources.
if (files.includes(demoPage)) {
  const path = join(root, "demo/licences.txt");
  const titles = existsSync(path) ? readFileSync(path, "utf8").split("\n") : [];
  for (const name of [
    "Plotgres",
    "Go",
    "github.com/jackc/pgx/v5",
    "@electric-sql/pglite",
    "async-mutex",
    "tinytar",
    "shell-quote, in PGlite",
    "PostgreSQL, in PGlite",
    "ICU, in PGlite",
    "react",
    "echarts",
  ]) {
    if (
      !titles.some(
        (line, index) =>
          (line === name || line.startsWith(`${name} `)) &&
          /^=+$/.test(titles[index - 1] ?? "") &&
          /^=+$/.test(titles[index + 1] ?? ""),
      )
    ) {
      problems.push(`demo/licences.txt: the licence of ${name} is missing`);
    }
  }
  // From the file NOTICE of github.com/coreos/go-oidc, which is not in its LICENSE.
  if (!titles.includes("CoreOS Project")) {
    problems.push("demo/licences.txt: the notices of the Go modules are missing");
  }
}

if (files.length === 0) {
  problems.push("there is no built website in dist");
}
if (problems.length > 0) {
  console.error([...new Set(problems)].join("\n"));
  process.exit(1);
}
console.log(
  `Checked ${files.length} pages, ${links} internal links and files, ${inCode.size} settings, ${examples.length} examples and ${composeFiles.length} Compose files.`,
);
