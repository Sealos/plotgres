import type { APIRoute, GetStaticPaths } from "astro";

import { pages } from "../../../sidebar.ts";
import { portable } from "../../markdown.ts";

/** Each document as Markdown beside its page, for programs, as https://llmstxt.org proposes. */
export const getStaticPaths = (() =>
  Object.values(pages)
    .flat()
    .map((slug) => ({ params: { slug } }))) satisfies GetStaticPaths;

export const GET: APIRoute = ({ params }) => new Response(portable(params.slug!));
