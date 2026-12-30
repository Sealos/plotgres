import { existsSync, readFileSync, statSync } from "node:fs";
import { posix } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { renderMermaidSVG } from "beautiful-mermaid";
import type { MdastPluginDefinition } from "satteri";

import { base, docsRoot, name, origin, repositoryRoot, sourceUrl, unpublished } from "./site.ts";

/** The title of a document is its first line, "# Title", as on GitHub. */
const titleLine = /^# (.+)\n/;
/** What search engines show, in a comment that GitHub hides: lines such as "description: …". */
const searchComment = /^<!--\n(title: [\s\S]*?)\n-->\n+/m;

const plain = (markdown: string) => markdown.replace(/[`*]/g, "").trim();

export interface Description {
  /** The heading of the page. */
  title: string;
  /** The title in search results and in the tab of the browser. It says what the page is about to somebody who does not see the website around it. */
  searchTitle: string;
  description: string;
}

/** What the first lines of a document say about it. */
export function describe(slug: string): Description {
  const text = readFileSync(`${docsRoot}${slug}.md`, "utf8");
  const title = titleLine.exec(text)?.[1];
  const comment = searchComment.exec(text)?.[1] ?? "";
  const searchTitle = /^title: (.+)$/m.exec(comment)?.[1];
  const description = /^description: (.+)$/m.exec(comment)?.[1];
  if (title === undefined || searchTitle === undefined || description === undefined) {
    throw new Error(
      `docs/${slug}.md must start with "# Title" and a comment with a title and a description, see docs/development.md`,
    );
  }
  return {
    title: plain(title),
    searchTitle: searchTitle.includes(name) ? searchTitle : `${searchTitle} | ${name}`,
    description,
  };
}

/**
 * Turns a relative link of a document, which works on GitHub, into one that works
 * here: to a page for a document, to GitHub for any other file.
 */
function resolve(url: string, documentUrl: URL): string {
  if (/^([a-z]+:|#)/i.test(url)) {
    return url;
  }
  const document = fileURLToPath(documentUrl);
  const [path = "", fragment] = decodeURI(url).split("#");
  const target = posix.normalize(posix.join(posix.dirname(document), path));
  if (!existsSync(target)) {
    throw new Error(`${document} links to ${url}, which does not exist`);
  }
  const hash = fragment === undefined ? "" : `#${fragment}`;
  const slug = target.slice(docsRoot.length, -".md".length);
  return target.startsWith(docsRoot) && target.endsWith(".md") && !unpublished.includes(slug)
    ? `${base}${slug}/${hash}`
    : sourceUrl(target.slice(repositoryRoot.length)).replace(
        "/blob/",
        statSync(target).isDirectory() ? "/tree/" : "/blob/",
      ) + hash;
}

/**
 * A document as Markdown for programs that read the website, with links that work from
 * anywhere. Beside others in one file, a link to its own section needs the whole address:
 * another document can have a section with the same name.
 */
export function portable(slug: string, { besideOthers = false } = {}): string {
  const documentUrl = pathToFileURL(`${docsRoot}${slug}.md`);
  const absolute = (target: string) => {
    if (target.startsWith("#")) {
      return besideOthers ? `${origin}${base}${slug}/index.md${target}` : target;
    }
    // The build of the website copies the pictures, for the README too.
    const picture = /^(?:\.\.\/)*images\/(.+)$/.exec(target)?.[1];
    const url = picture === undefined ? resolve(target, documentUrl) : `${base}images/${picture}`;
    return new URL(url.replace(/^(\/.+\/)(?=#|$)/, "$1index.md"), origin).href;
  };
  return (
    readFileSync(documentUrl, "utf8")
      .replace(searchComment, `Web page: <${origin}${base}${slug}/>\n\n`)
      .replace(/^<a id="[^"]*"><\/a>\n+/gm, "")
      // Code stays as it is.
      .replace(/^( *)```[\s\S]*?^\1```$|`[^`\n]+`|\]\(([^)\s]+)\)/gm, (all, _indent, target?: string) =>
        target === undefined ? all : `](${absolute(target)})`,
      )
  );
}

const escape = (text: string) => text.replaceAll("&", "&amp;").replaceAll('"', "&quot;").replaceAll("<", "&lt;");

const accessibleTitle = /^\s*accTitle:\s*(.+)\n/m;

/** Draws a diagram as SVG. src/styles/docs.css gives it the colours of the theme. */
function draw(source: string): string {
  const title = accessibleTitle.exec(source)?.[1];
  if (title === undefined) {
    throw new Error("a Mermaid diagram needs a line such as: accTitle: How a query runs");
  }
  const label = escape(title.trim());
  const svg = renderMermaidSVG(source.replace(accessibleTitle, ""), { bg: "transparent", fg: "currentColor" })
    // A diagram of relationships has no attributes on purpose.
    .replace(/<text [^>]*>\(no attributes\)<\/text>/g, "")
    // Its own styles load fonts from another host.
    .replace(/<style>[\s\S]*?<\/style>/, "")
    .replace(/ style="[^"]*"/, "")
    // A blank line would end the HTML block of Markdown.
    .replace(/\n\s*\n/g, "\n")
    .replace("<svg ", `<svg role="img" aria-label="${label}" `);
  // Wide diagrams scroll, so the keyboard must reach them.
  return `<div class="diagram" role="group" aria-label="Diagram" tabindex="0">${svg}</div>`;
}

export const documents: MdastPluginDefinition = {
  name: "plotgres-documents",
  heading(node, context) {
    // The page already shows the title.
    if (node.depth === 1) {
      context.removeNode(node);
    }
  },
  html(node, context) {
    if (searchComment.test(`${node.value}\n`)) {
      context.removeNode(node);
    }
  },
  image(node, context) {
    // GitHub shows the light picture. src/styles/docs.css shows that of the theme.
    const dark = node.url.replace(/-light\.webp$/, "-dark.webp");
    if (dark !== node.url && context.fileURL !== undefined && existsSync(new URL(dark, context.fileURL))) {
      context.insertAfter(node, { type: "image", url: dark, alt: node.alt ?? "", title: node.title ?? null });
    }
  },
  link(node, context) {
    if (context.fileURL !== undefined) {
      const url = resolve(node.url, context.fileURL);
      if (url !== node.url) {
        context.setField(node, "url", url);
      }
    }
  },
  inlineCode(node, context) {
    // Lets long names such as PLOTGRES_PUBLIC_URL break on a narrow screen.
    if (/[^_]_[^_]/.test(node.value)) {
      context.replaceNode(node, {
        type: "html",
        value: `<code dir="auto">${escape(node.value).replace(/_(?=[^_])/g, "_<wbr>")}</code>`,
      });
    }
  },
  code(node, context) {
    if (node.lang === "mermaid") {
      context.replaceNode(node, { type: "html", value: draw(node.value) });
    }
  },
};
