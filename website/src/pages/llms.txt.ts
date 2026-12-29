import type { APIRoute } from "astro";

import { overview } from "../llms.ts";

export const GET: APIRoute = () => new Response(overview);
