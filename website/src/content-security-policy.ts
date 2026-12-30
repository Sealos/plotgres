import { createHash } from "node:crypto";
import { globSync, readFileSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import type { AstroIntegration } from "astro";

/** The hashes of the inline elements with this name, which allow exactly those. Structured data does not run, so browsers do not ask the policy about it. */
function hashes(html: string, name: "script" | "style"): string {
  // The button that copies an example has its code in an attribute.
  const elements = html
    .replace(/ data-code="[^"]*"/g, "")
    .matchAll(new RegExp(`<${name}(?![^>]*(?:\\ssrc=|"application/ld\\+json"))[^>]*>([\\s\\S]*?)</${name}>`, "g"));
  const values = [...elements].map(
    ([, content]) => `'sha256-${createHash("sha256").update(content!).digest("base64")}'`,
  );
  return [...new Set(values)].join(" ");
}

const policy = (html: string) =>
  [
    "default-src 'none'",
    // The search is WebAssembly.
    `script-src 'self' 'wasm-unsafe-eval' ${hashes(html, "script")}`,
    `style-src 'self' ${hashes(html, "style")}`,
    // Highlighted code has its colours in style attributes.
    "style-src-attr 'unsafe-inline'",
    "img-src 'self' data:",
    "connect-src 'self'",
    "worker-src 'self'",
    "base-uri 'none'",
    "form-action 'none'",
  ].join("; ");

/**
 * Makes browsers enforce that the website loads nothing from other hosts. GitHub
 * Pages cannot send the policy as a header, and one in the page covers only what
 * comes after it. Astro has this built in, but puts it after the first scripts and
 * leaves out the hashes of those marked is:inline, so it could not be moved up.
 */
export const contentSecurityPolicy: AstroIntegration = {
  name: "content-security-policy",
  hooks: {
    "astro:build:done": ({ dir }) => {
      const root = fileURLToPath(dir);
      for (const file of globSync("**/*.html", { cwd: root })) {
        const html = readFileSync(root + file, "utf8");
        const meta = `<meta http-equiv="content-security-policy" content="${policy(html)}">`;
        const result = html.replace(/<meta charset="utf-8"\s*\/?>/, (charset) => charset + meta);
        if (result === html) {
          throw new Error(`${file} has no <meta charset="utf-8">, where the content security policy goes`);
        }
        writeFileSync(root + file, result);
      }
    },
  },
};
