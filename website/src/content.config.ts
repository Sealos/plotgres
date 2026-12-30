import { docsSchema } from "@astrojs/starlight/schema";
import { defineCollection } from "astro:content";
import { glob, type Loader } from "astro/loaders";

import { howTo } from "../sidebar.ts";
import { describe } from "./markdown.ts";
import { base, unpublished } from "./site.ts";
import { article, breadcrumbs } from "./structured-data.ts";

const files = glob({
  base: "../docs",
  pattern: ["**/*.md", ...unpublished.map((slug) => `!${slug}.md`)],
  generateId: ({ entry }) => entry.replace(/\.md$/, ""),
});

/** What Starlight expects in front matter. */
function frontMatter(slug: string) {
  const page = describe(slug);
  const data = [breadcrumbs(slug, page), ...(howTo.includes(slug) ? [article(slug, page)] : [])];
  return {
    title: page.title,
    description: page.description,
    head: [
      { tag: "title", content: page.searchTitle },
      { tag: "meta", attrs: { property: "og:title", content: page.searchTitle } },
      // As https://llmstxt.org proposes.
      { tag: "link", attrs: { rel: "alternate", type: "text/markdown", href: `${base}${slug}/index.md` } },
      ...data.map((content) => ({ tag: "script", attrs: { type: "application/ld+json" }, content })),
    ],
  };
}

/** Reads docs as it is, so that the files need no front matter, which GitHub would show. */
const loader: Loader = {
  name: "repository-docs",
  load: (context) =>
    files.load({
      ...context,
      parseData: (entry) =>
        context.parseData({
          ...entry,
          data: { ...frontMatter(entry.id), ...entry.data } as unknown as typeof entry.data,
        }),
    }),
};

export const collections = { docs: defineCollection({ loader, schema: docsSchema() }) };
