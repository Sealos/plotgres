import { satteri } from "@astrojs/markdown-satteri";
import sitemap from "@astrojs/sitemap";
import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";

import { pages, sidebar } from "./sidebar.ts";
import { contentSecurityPolicy } from "./src/content-security-policy.ts";
import { lastChange } from "./src/dates.ts";
import { documents } from "./src/markdown.ts";
import { base, description, origin, repository } from "./src/site.ts";

const home = `${origin}${base}`;
/** The document of a page, or an empty text for the start page. */
const slugOf = (url: string) => url.slice(home.length, -1);

export default defineConfig({
  site: origin,
  base,
  trailingSlash: "always",
  // Keeps the space between a line and a link that starts the next one.
  compressHTML: true,
  prefetch: false,
  markdown: {
    // GitHub does not change punctuation either.
    processor: satteri({ mdastPlugins: [documents], features: { smartPunctuation: false } }),
  },
  // The colours and the icon come from the app.
  vite: { server: { fs: { allow: [".."] } } },
  integrations: [
    contentSecurityPolicy,
    sitemap({
      // `make site` adds the demo later.
      customPages: [`${home}demo/`],
      filter: (url) => !pages.contribute.includes(slugOf(url)),
      serialize: (item) => ({
        ...item,
        lastmod: lastChange(item.url === home ? "website/src/pages/index.astro" : `docs/${slugOf(item.url)}.md`),
      }),
    }),
    starlight({
      title: "Plotgres",
      description,
      logo: { src: "../web/public/icon.svg", alt: "" },
      favicon: "/icon.svg",
      social: [{ icon: "github", label: "Plotgres on GitHub", href: repository }],
      editLink: { baseUrl: `${repository}/edit/master/website/` },
      disable404Route: true,
      sidebar,
      customCss: ["../web/src/styles/tokens.css", "./src/styles/docs.css"],
      expressiveCode: {
        themes: ["github-dark-default", "github-light-default"],
        defaultProps: { frame: "none" },
        styleOverrides: {
          borderRadius: "var(--radius-panel)",
          borderColor: "var(--color-border)",
          codeBackground: "var(--color-sunken)",
          codeFontFamily: "var(--font-mono)",
          frames: { frameBoxShadowCssValue: "none" },
        },
      },
      head: [
        { tag: "link", attrs: { rel: "describedby", type: "text/plain", href: `${base}llms.txt` } },
        { tag: "meta", attrs: { property: "og:image", content: `${home}social.png` } },
        { tag: "meta", attrs: { property: "og:image:width", content: "1200" } },
        { tag: "meta", attrs: { property: "og:image:height", content: "630" } },
        { tag: "meta", attrs: { property: "og:image:alt", content: "Plotgres. Simply PostgreSQL analytics." } },
        { tag: "meta", attrs: { name: "referrer", content: "no-referrer" } },
      ],
    }),
  ],
});
