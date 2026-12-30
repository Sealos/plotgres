import { globSync } from "node:fs";

import { docsRoot, unpublished } from "./src/site.ts";

const slugs = (pattern: string) =>
  globSync(pattern, { cwd: docsRoot })
    .map((file) => file.replaceAll("\\", "/").replace(/\.md$/, ""))
    .sort();

/** Guides for questions that people also have without Plotgres, with their names in the navigation. Their addresses never change. */
const guides = {
  "guides/metabase-alternative": "Alternative to Metabase",
  "guides/redash-alternative": "Alternative to Redash",
  "guides/embed-customer-dashboards": "Dashboards for customers",
  "guides/postgresql-alerts": "Alerts from a query",
  "guides/sql-reports-by-email": "SQL reports by email",
  "guides/retention-cohorts": "Retention (cohorts) in SQL",
  "guides/row-level-security": "Row-level security",
  "guides/postgresql-mcp-server": "Read-only MCP server",
  "guides/bi-tool-memory": "Memory of a BI tool",
};

export const pages = {
  use: [
    "who-it-is-for",
    "installation",
    "getting-started",
    "daily-use",
    "chart-examples",
    "import",
    "combine-databases",
    "sharing",
    "embedding",
    "files",
    "public-api",
    "webhooks",
    "kubernetes",
    "terraform",
    "node",
    "go",
    "configuration",
    "sign-in",
    "reverse-proxy",
    "security",
    "benchmarks",
  ],
  guides: Object.keys(guides),
  /** For people who work on Plotgres itself. They are not in the sitemap, which names what others look for. */
  contribute: ["development", "writing", "domain-model", "api"],
};

/** The guides that explain how to do something. The others compare. */
export const howTo = pages.guides.filter((slug) => !slug.endsWith("-alternative") && slug !== "guides/bi-tool-memory");

const listed = new Set(Object.values(pages).flat());
const missing = slugs("**/*.md").filter((slug) => !listed.has(slug) && !unpublished.includes(slug));
if (missing.length > 0) {
  throw new Error(`Add to website/sidebar.ts: ${missing.join(", ")}`);
}

export const sidebar = [
  { label: "Use Plotgres", items: pages.use },
  { label: "Guides", items: Object.entries(guides).map(([slug, label]) => ({ slug, label })) },
  { label: "Develop", items: pages.contribute },
];
