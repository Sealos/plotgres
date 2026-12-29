import { globSync } from "node:fs";

import { docsRoot, unpublished } from "./src/site.ts";

const slugs = (pattern: string) =>
  globSync(pattern, { cwd: docsRoot })
    .map((file) => file.replaceAll("\\", "/").replace(/\.md$/, ""))
    .sort();

const pages = {
  use: ["who-it-is-for", "installation", "getting-started", "daily-use", "import", "combine-databases", "sharing", "embedding", "files", "public-api", "webhooks", "kubernetes", "terraform", "node", "configuration", "sign-in", "reverse-proxy", "security"],
  contribute: ["development", "writing", "benchmarks", "domain-model", "api"],
};

const listed = new Set(Object.values(pages).flat());
const missing = slugs("**/*.md").filter((slug) => !listed.has(slug) && !unpublished.includes(slug));
if (missing.length > 0) {
  throw new Error(`Add to website/sidebar.ts: ${missing.join(", ")}`);
}

export const sidebar = [
  { label: "Use Plotgres", items: pages.use },
  { label: "Develop", items: pages.contribute },
];
