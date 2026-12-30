import { render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it } from "vitest";

import { routes } from "../routes";
import { serve } from "../test/server";

const open = (connections: readonly object[]) => {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Vic", email: "vic@example.com", role: "viewer" }),
    "GET /api/connections": () => Response.json({ connections }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [] }),
    "GET /api/folders": () => Response.json({ folders: [] }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ["/questions"] })} />);
  return server;
};

it("tells a person without access whom to ask, and not that there are no questions", async () => {
  open([]);
  expect(
    await screen.findByText("You do not have access to any connection yet. Ask an administrator for it."),
  ).toBeDefined();
  expect(screen.queryByText(/^There are no saved questions/)).toBeNull();
  expect(screen.queryByText("No questions yet")).toBeNull();
});

it("says that nobody saved a question to a person with access", async () => {
  open([{ id: "c1", name: "Shop", access: "view" }]);
  expect(await screen.findByText("There are no saved questions that you can see.")).toBeDefined();
});

it("finds the access that was given since the lists were loaded", async () => {
  const server = open([]);
  let asked = 0;
  // The first answer is that of the shell, before somebody gave access.
  server.routes["GET /api/connections"] = () =>
    Response.json({ connections: asked++ === 0 ? [] : [{ id: "c1", name: "Shop", access: "view" }] });
  expect(await screen.findByText("There are no saved questions that you can see.")).toBeDefined();
  expect(server.sent("GET /api/questions").length).toBeGreaterThan(1);
});
