import type { APIRoute } from "astro";

import { everything } from "../llms.ts";

export const GET: APIRoute = () => new Response(everything);
