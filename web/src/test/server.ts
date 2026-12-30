import { vi } from "vitest";

export type Handler = (body: unknown, headers: Headers) => Response | Promise<Response>;

const notFound = () => Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 });
export const signInRequired = () =>
  Response.json({ error: { code: "sign_in_required", message: "Sign in to continue." } }, { status: 401 });

/**
 * Answers requests by their method and path, such as "GET /api/questions", and everything
 * else with 404. The routes can be replaced while a page is open.
 */
export function serve(routes: Record<string, Handler>) {
  const requests: { route: string; body: unknown }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, { method = "GET", body, headers }: RequestInit = {}) => {
      const route = `${method} ${path}`;
      const parsed: unknown = typeof body === "string" ? JSON.parse(body) : undefined;
      requests.push({ route, body: parsed });
      return (await routes[route]?.(parsed, new Headers(headers))) ?? notFound();
    }),
  );
  return {
    routes,
    /** The bodies of the requests to a route, in order. */
    sent: (route: string) => requests.filter((request) => request.route === route).map(({ body }) => body),
  };
}
