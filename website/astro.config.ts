import { satteri } from "@astrojs/markdown-satteri";
import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";

import { sidebar } from "./sidebar.ts";
import { contentSecurityPolicy } from "./src/content-security-policy.ts";
import { documents } from "./src/markdown.ts";
import { base, description, origin, repository } from "./src/site.ts";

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
        { tag: "meta", attrs: { property: "og:image", content: `${origin}${base}social.png` } },
        { tag: "meta", attrs: { property: "og:image:alt", content: "Plotgres. Simply PostgreSQL analytics." } },
        { tag: "meta", attrs: { name: "referrer", content: "no-referrer" } },
      ],
    }),
  ],
});
