/* The questions and dashboards in docs/examples/charts, which are in docs/chart-examples.md, on its pictures and in the demo. */
import { globSync, readFileSync } from "node:fs";

import { parse } from "yaml";

import { base, docsRoot, origin } from "./site.ts";

export interface ChartExample {
  kind: "question" | "dashboard";
  id: string;
  name: string;
  /** Undefined for a dashboard, and for a question without SQL. */
  sql?: string;
  /** Only of a question. */
  visualization?: { type: string };
  cards?: { question: string; height: number }[];
}

const directory = `${docsRoot}examples/charts/`;

/** All files, as `plotgres apply` reads them. */
export const chartFiles = globSync("**/*.yaml", { cwd: directory })
  .sort()
  .map((path) => ({ path: path.replaceAll("\\", "/"), content: readFileSync(directory + path, "utf8") }));

const all = chartFiles.map(({ content }) => parse(content) as ChartExample);
export const questions = all.filter(({ kind }) => kind === "question");
export const dashboards = all.filter(({ kind }) => kind === "dashboard");

/** Of which themes there are pictures, in docs/images. */
export const themes = ["light", "dark"] as const;
export const pictureOf = (id: string, theme: (typeof themes)[number]) => `charts/${id}-${theme}.webp`;

const pagePath = `${docsRoot}chart-examples.md`;

/** The page with the SQL of the files, and what is wrong with it otherwise. An example begins with its picture and ends with the next one. */
export function checkPage(): { page: string; text: string; problems: string[] } {
  const page = readFileSync(pagePath, "utf8");
  const problems: string[] = [];
  let text = page;
  for (const { id, sql } of [...questions, ...dashboards]) {
    const picture = `](images/${pictureOf(id, "light")})`;
    const parts = text.split(picture);
    if (parts.length !== 2) {
      problems.push(`docs/chart-examples.md: has ${parts.length - 1} pictures of ${id} instead of one`);
      continue;
    }
    const end = parts[1]!.search(/!\[[^\]]*\]\(images\//);
    const own = end === -1 ? parts[1]! : parts[1]!.slice(0, end);
    if (!own.includes(`${origin}${base}demo/?example=${id})`)) {
      problems.push(`docs/chart-examples.md: has no link that opens ${id} in the demo`);
    }
    if (sql === undefined) {
      continue;
    }
    const block = /^```sql\n[\s\S]*?^```$/m;
    if (!block.test(own)) {
      problems.push(`docs/chart-examples.md: has no SQL below the picture of ${id}`);
      continue;
    }
    text = [
      parts[0],
      picture,
      own.replace(block, () => `\`\`\`sql\n${sql.trimEnd()}\n\`\`\``),
      end === -1 ? "" : parts[1]!.slice(end),
    ].join("");
  }
  return { page: pagePath, text, problems };
}
