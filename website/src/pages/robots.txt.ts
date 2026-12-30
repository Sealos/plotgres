import type { APIRoute } from "astro";

import { base, origin } from "../site.ts";

/** Robots ask for it only at the root of a host. */
export const GET: APIRoute = () =>
  new Response(`User-agent: *\nAllow: /\n\nSitemap: ${origin}${base}sitemap-index.xml\n`);
