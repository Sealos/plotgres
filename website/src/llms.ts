import { pages } from "../sidebar.ts";
import { facts } from "./facts.ts";
import { describe, portable } from "./markdown.ts";
import { base, description, name, origin, repository } from "./site.ts";

const home = `${origin}${base}`;
const head = `# ${name}

> ${description}
`;
const list = (slugs: string[]) =>
  slugs
    .map((slug) => {
      const page = describe(slug);
      return `- [${page.title}](${home}${slug}/index.md): ${page.description}`;
    })
    .join("\n");

/** An overview for AI applications, by the proposal at https://llmstxt.org. */
export const overview = `${head}
${facts.map(([what, text]) => `- **${what}:** ${text}`).join("\n")}
- **Licence:** Source-available, under the Apache License 2.0 with the Commons Clause. It is free to use, also inside a company, and may not be sold.
- **Try it:** The demo at ${home}demo/ runs in the browser, with nothing to install.

## Documentation

How to install, use and run ${name}. This and the guides below are also in [one file](${home}llms-full.txt).

${list(pages.use)}

## Guides

Answers to questions that people also have without ${name}. Most have SQL or commands that work without it.

${list(pages.guides)}

## Development

For people who work on ${name} itself. The source code is at ${repository}.

${list(pages.contribute)}
`;

/** Everything for people who use Plotgres, in one file. */
export const everything = `${head}
${[...pages.use, ...pages.guides].map((slug) => portable(slug, { besideOthers: true })).join("\n\n---\n\n")}`;
