import { globSync } from "node:fs";
import { fileURLToPath, pathToFileURL } from "node:url";

export const origin = "https://sealos.github.io";
export const base = "/plotgres/";
export const repository = "https://github.com/Sealos/plotgres";
export const name = "Plotgres";
export const tagline = "Simply PostgreSQL analytics";
export const description =
  "Simply PostgreSQL analytics: dashboards, questions, alerts and reports on your own server. One small container and one PostgreSQL database, free to use.";

/** The pages of the website that are not made from a file in docs. */
export const ownPages = ["", "404.html"];

/** Root of the repository. The working directory is always the one of package.json. */
export const repositoryRoot = fileURLToPath(new URL("../", pathToFileURL(`${process.cwd()}/`)));
export const docsRoot = `${repositoryRoot}docs/`;

/** Documents that stay on GitHub, because they are for people who work on Plotgres. */
const isInternal = (document: string) => /^(adr|research)\//.test(document);
export const unpublished = globSync("**/*.md", { cwd: docsRoot })
  .map((file) => file.replaceAll("\\", "/").replace(/\.md$/, ""))
  .filter(isInternal);

/** Address of a file or folder of the repository on GitHub, given its path from the root. */
export function sourceUrl(path: string): string {
  return `${repository}/blob/master/${path}`;
}
