import { docsSchema } from "@astrojs/starlight/schema";
import { defineCollection } from "astro:content";
import { glob, type Loader } from "astro/loaders";

import { describe } from "./markdown.ts";
import { unpublished } from "./site.ts";

const files = glob({
  base: "../docs",
  pattern: ["**/*.md", ...unpublished.map((slug) => `!${slug}.md`)],
  generateId: ({ entry }) => entry.replace(/\.md$/, ""),
});

/** Reads docs as it is, so that the files need no front matter, which GitHub would show. */
const loader: Loader = {
  name: "repository-docs",
  load: (context) =>
    files.load({
      ...context,
      parseData: (entry) =>
        context.parseData({ ...entry, data: { ...describe(entry.filePath!), ...entry.data } as typeof entry.data }),
    }),
};

export const collections = { docs: defineCollection({ loader, schema: docsSchema() }) };
