import { lastChange } from "./dates.ts";
import type { Description } from "./markdown.ts";
import { base, description, name, origin, repository, sourceUrl } from "./site.ts";

// Descriptions of the pages for search engines, in the words of https://schema.org.
// They say only what the website says too. There are no ratings, because there are none.

const home = `${origin}${base}`;
const maker = { "@type": "Organization", name: "Sealos", url: "https://github.com/Sealos" };

/** The content of a script element, which a "<" could end. */
const serialize = (data: object) => JSON.stringify({ "@context": "https://schema.org", ...data }).replaceAll("<", "\\u003c");

export const software = serialize({
  "@type": "SoftwareApplication",
  name,
  description,
  url: home,
  image: `${home}social.png`,
  screenshot: `${home}images/dashboard-light.webp`,
  applicationCategory: "BusinessApplication",
  operatingSystem: "Linux, macOS, Docker, Kubernetes",
  softwareRequirements: "PostgreSQL 14 or later",
  downloadUrl: `${home}installation/`,
  softwareHelp: { "@type": "CreativeWork", url: `${home}getting-started/` },
  sameAs: repository,
  license: sourceUrl("LICENSE"),
  offers: { "@type": "Offer", price: 0, priceCurrency: "USD" },
  author: maker,
});

export function breadcrumbs(slug: string, { title }: Description): string {
  return serialize({
    "@type": "BreadcrumbList",
    itemListElement: [
      { "@type": "ListItem", position: 1, name, item: home },
      { "@type": "ListItem", position: 2, name: title, item: `${home}${slug}/` },
    ],
  });
}

/** Only for a page that explains how to do something. */
export function article(slug: string, { title, description: summary }: Description): string {
  return serialize({
    "@type": "TechArticle",
    headline: title,
    description: summary,
    url: `${home}${slug}/`,
    image: `${home}social.png`,
    inLanguage: "en",
    dateModified: lastChange(`docs/${slug}.md`),
    author: maker,
  });
}
