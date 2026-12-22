import { existsSync, globSync } from "node:fs";

import { docsRoot, unpublished } from "./src/site.ts";

const slugs = (pattern: string) =>
  globSync(pattern, { cwd: docsRoot })
    .map((file) => file.replaceAll("\\", "/").replace(/\.md$/, ""))
    .sort();

const pages = {
  use: ["installation", "getting-started", "daily-use", "kubernetes", "terraform", "configuration", "reverse-proxy", "security"],
  contribute: ["development", "domain-model", "api", "roadmap"],
  decisions: slugs("adr/*.md"),
  research: ["research/stack-backend", "research/stack-frontend"],
};

/** Pages that another change will add. They appear once their file exists. */
const announced = ["kubernetes"];
const available = (slug: string) => !announced.includes(slug) || existsSync(`${docsRoot}${slug}.md`);

const listed = new Set(Object.values(pages).flat());
const missing = slugs("**/*.md").filter((slug) => !listed.has(slug) && !unpublished.includes(slug));
if (missing.length > 0) {
  throw new Error(`Add to website/sidebar.ts: ${missing.join(", ")}`);
}

export const sidebar = [
  { label: "Use Plotgres", items: pages.use.filter(available) },
  { label: "Contribute", items: pages.contribute },
  { label: "Decisions", collapsed: true, items: pages.decisions },
  { label: "Research", collapsed: true, items: pages.research },
];
