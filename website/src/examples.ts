import { readFileSync } from "node:fs";

import { docsRoot } from "./site.ts";

/** The code block of a document that starts with a text, so that examples are written once. */
export function example(document: string, text: string): string {
  const blocks = readFileSync(`${docsRoot}${document}`, "utf8").matchAll(/^```\w+\n([\s\S]*?)^```$/gm);
  const found = [...blocks].map(([, code]) => code!).filter((code) => code.startsWith(text));
  if (found.length !== 1) {
    throw new Error(`${document} must have exactly one example that starts with "${text}", but has ${found.length}`);
  }
  return found[0]!.trimEnd();
}
