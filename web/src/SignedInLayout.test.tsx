import { act, cleanup, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import { routes } from "./routes";
import { testConnection } from "./test/connection";
import { serve } from "./test/server";

afterEach(cleanup);

it("shows in the list of connections what was found since it was loaded", async () => {
  let connection = testConnection();
  serve({
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/connections": () => Response.json({ connections: [connection] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [] }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/folders": () => Response.json({ folders: [] }),
  });
  const router = createMemoryRouter(routes, { initialEntries: ["/connections"] });
  render(<RouterProvider router={router} />);
  await screen.findByRole("table", { name: "Connections" });
  await act(() => router.navigate("/questions"));
  connection = testConnection({
    rights_check: { checked_at: "2026-01-01T00:00:00Z", excess: [{ kind: "changes_data", hidden: false }] },
  });
  await act(() => router.navigate("/connections"));
  expect(await screen.findByText("Can change data")).toBeDefined();
});
