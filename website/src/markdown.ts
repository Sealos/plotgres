import { existsSync, readFileSync, statSync } from "node:fs";
import { posix } from "node:path";
import { fileURLToPath } from "node:url";

import { renderMermaidSVG } from "beautiful-mermaid";
import type { MdastPluginDefinition } from "satteri";

import { base, docsRoot, repositoryRoot, sourceUrl, unpublished } from "./site.ts";

/** The title of a document is its first line, "# Title", as on GitHub. */
const titleLine = /^# (.+)\n/;

const plain = (markdown: string) =>
  markdown
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[`*]/g, "")
    .replace(/\s+/g, " ")
    .trim();

/** What Starlight expects in front matter, taken from the text instead. */
export function describe(file: string): { title: string; description?: string } {
  const text = readFileSync(file, "utf8");
  const title = titleLine.exec(text)?.[1];
  if (title === undefined) {
    throw new Error(`${file} must start with a title such as "# Installation"`);
  }
  const paragraph = text
    .split(/\n{2,}/)
    .find((block) => /^[A-Z[`*]/.test(block) && block.length > 60 && !/^(Status|Date|Checked)\b/.test(block));
  if (paragraph === undefined) {
    return { title: plain(title) };
  }
  const sentences = plain(paragraph).match(/.+?[.?](?= |$)/g) ?? [plain(paragraph)];
  let description = sentences[0]!;
  for (const sentence of sentences.slice(1)) {
    if (description.length + sentence.length > 160) {
      break;
    }
    description += sentence;
  }
  return { title: plain(title), description };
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
    : sourceUrl(target.slice(repositoryRoot.length)).replace("/blob/", statSync(target).isDirectory() ? "/tree/" : "/blob/") + hash;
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
      context.replaceNode(node, { type: "html", value: `<code dir="auto">${escape(node.value).replace(/_(?=[^_])/g, "_<wbr>")}</code>` });
    }
  },
  code(node, context) {
    if (node.lang === "mermaid") {
      context.replaceNode(node, { type: "html", value: draw(node.value) });
    }
  },
};
