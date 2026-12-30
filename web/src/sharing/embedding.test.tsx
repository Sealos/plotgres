import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it } from "vitest";

import { describeChange, describeEvent } from "../activity/audit";
import type { Card, Dashboard } from "../api/types";
import { routes } from "../routes";
import { ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";
import type { DashboardEmbedding, DashboardSharing, EmbeddingSettings } from "./types";

const card: Card = {
  id: "a",
  kind: "question",
  status: "ready",
  title: "By city",
  question: testQuestion(),
  x: 0,
  y: 0,
  width: 6,
  height: 4,
};
const dashboard: Dashboard = {
  id: "d1",
  name: "Orders",
  description: "",
  refresh_seconds: null,
  version: 1,
  created_by: { id: "u1", name: "Ada" },
  updated_at: "2026-01-31T12:00:00Z",
  folder_id: "f1",
  owner: { id: "u1", name: "Ada" },
  tags: [],
  filters: [],
  cards: [card],
};
const links: DashboardSharing = {
  enabled: false,
  embed_origins: [],
  public: false,
  private: false,
  fixed_filters: [],
  blocked_cards: [],
  links: [],
};
const none: DashboardEmbedding = {
  enabled: true,
  embed_origins: ["https://portal.example"],
  private: false,
  embed: null,
  filters: [
    { id: "f-customer", name: "customer", title: "Customer" },
    { id: "f-city", name: "city", title: "City" },
    { id: "f-status", name: "status", title: "Status" },
  ],
};
const saved: DashboardEmbedding = {
  ...none,
  embed: {
    id: "e1",
    saved_by: { id: "u1", name: "Ada" },
    saved_at: "2026-01-31T12:00:00Z",
    works: true,
    removable: true,
    left_out: [],
    filters: [
      { filter_id: "f-customer", signed: true, name: "customer" },
      { filter_id: "f-city", signed: false },
    ],
  },
};
const path = "/api/dashboards/d1/embed";

function open(address: string, role: string, more: Record<string, Handler> = {}) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    "POST /api/dashboards/d1/cards/a/run": () => ndjson([sourceLine(3)]),
    "GET /api/slack": () => Response.json({ settings: null }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/dashboards/d1/audience": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/public-tables": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/share-links": () => Response.json(links),
    ...more,
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [address] })} />);
  return server;
}
const share = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
};
const section = async () =>
  within(
    (await screen.findByRole("heading", { name: "People who sign in at another site" })).closest("section") ??
      document.body,
  );

it("lets an editor choose what the other site signs, and shows the identifier", async () => {
  const { sent } = open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json(none),
    [`PUT ${path}`]: () => Response.json(saved),
  });
  await share();
  const part = await section();
  // Nothing is shown to visitors unless somebody chooses it.
  expect((await part.findByLabelText<HTMLSelectElement>("Filter City")).value).toBe("hidden");
  fireEvent.change(part.getByLabelText("Filter Customer"), { target: { value: "signed" } });
  fireEvent.change(part.getByLabelText("Filter City"), { target: { value: "open" } });
  fireEvent.click(part.getByRole("button", { name: "Allow other sites to show it" }));
  expect((await part.findByLabelText<HTMLInputElement>("Identifier for the token")).value).toBe("e1");
  expect(sent(`PUT ${path}`)).toEqual([{ signed: ["f-customer"], open: ["f-city"] }]);
});

it("names the cards that are not filtered", async () => {
  open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json(none),
    [`PUT ${path}`]: () =>
      Response.json(
        {
          error: {
            code: "cards_not_filtered",
            message: "These cards would show the rows of everybody: By city (Customer).",
          },
        },
        { status: 422 },
      ),
  });
  await share();
  const part = await section();
  fireEvent.change(await part.findByLabelText("Filter Customer"), { target: { value: "signed" } });
  fireEvent.click(part.getByRole("button", { name: "Allow other sites to show it" }));
  expect(await part.findByText(/By city \(Customer\)/)).toBeDefined();
});

it("says which cards visitors do not get, and why it stopped", async () => {
  const broken = {
    ...saved,
    embed: {
      ...saved.embed,
      works: false,
      saved_by: { id: "u2", name: "Bo" },
      left_out: [{ card_id: "a", filters: ["f-customer"] }],
      filters: [{ filter_id: null, signed: true, name: "client" }],
    },
  };
  const { sent } = open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json(broken),
    [`DELETE ${path}`]: () => new Response(null, { status: 204 }),
  });
  await share();
  const part = await section();
  expect((await part.findByRole("list", { name: "Cards that visitors do not get" })).textContent).toContain(
    "By city, because Customer does not always act on it",
  );
  expect(part.getByText(/The filter client was deleted/)).toBeDefined();
  fireEvent.click(part.getByRole("button", { name: "Stop showing it" }));
  fireEvent.click(
    within(await screen.findByRole("alertdialog", { name: /^Stop showing it/ })).getByRole("button", {
      name: "Stop showing it",
    }),
  );
  await waitFor(() => {
    expect(sent(`DELETE ${path}`)).toHaveLength(1);
  });
});

it("says only that there is a filter that somebody cannot see, and who can stop it", async () => {
  const hidden = {
    ...none,
    filters: [],
    embed: {
      ...saved.embed,
      saved_by: { id: "u2", name: "Bo" },
      removable: false,
      left_out: [{ card_id: "a", filters: [], has_hidden: true }],
      filters: [
        { filter_id: null, signed: true, hidden: true },
        { filter_id: null, signed: false, hidden: true },
      ],
    },
  };
  open("/dashboards/d1", "editor", { [`GET ${path}`]: () => Response.json(hidden) });
  await share();
  const part = await section();
  expect(await part.findByText("A filter that you cannot see")).toBeDefined();
  expect(part.getByRole("list", { name: "Cards that visitors do not get" }).textContent).toContain(
    "because a filter that you cannot see does not always act on it",
  );
  expect(part.queryByText(/deleted/)).toBeNull();
  expect(part.getByText("Bo, the owner of the dashboard and administrators can stop it.")).toBeDefined();
  expect(part.queryByRole("button", { name: "Stop showing it" })).toBeNull();
});

it.each([
  [{ ...none, enabled: false }, /This is turned off. An administrator/],
  [{ ...none, private: true }, /is in a personal folder/],
  [{ ...none, filters: [] }, /has no filters/],
  [{ ...none, embed_origins: [] }, /No site may show it/],
])("says what is in the way", async (answer, words) => {
  open("/dashboards/d1", "editor", { [`GET ${path}`]: () => Response.json(answer) });
  await share();
  expect(await (await section()).findByText(words)).toBeDefined();
});

it("marks a dashboard that another site shows", async () => {
  open("/dashboards/d1", "editor", {
    "GET /api/dashboards/d1/share-links": () => Response.json({ ...links, embedded: true }),
  });
  expect(await screen.findByText("In another site")).toBeDefined();
  expect(screen.queryByText("Public")).toBeNull();
});

it("lets an administrator make a key, shows its secret once, and deletes it", async () => {
  const key = {
    id: "k1",
    name: "Portal",
    created_by: { id: "u1", name: "Ada" },
    created_at: "2026-01-31T12:00:00Z",
    last_used_at: null,
    readable: true,
  };
  let settings: EmbeddingSettings = {
    enabled: true,
    enabled_source: "app",
    embed_origins: ["https://portal.example"],
    keys: [],
    embeds: [
      {
        id: "e1",
        dashboard: { id: "d1", name: "Orders" },
        saved_by: { id: "u1", name: "Ada" },
        saved_at: "2026-01-31T12:00:00Z",
        works: false,
      },
    ],
    needs_password: true,
    needs_code: true,
  };
  const { sent } = open("/settings", "administrator", {
    "GET /api/embedding": () => Response.json(settings),
    "POST /api/embedding/keys": () => {
      settings = { ...settings, keys: [key] };
      return Response.json({ key, secret: "plotgres_embed_secret" }, { status: 201 });
    },
    "DELETE /api/embedding/keys/k1": () => {
      settings = { ...settings, keys: [] };
      return new Response(null, { status: 204 });
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "New key" }));
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Portal" } });
  // The key works without a session, so making one takes the same as a token.
  fireEvent.click(screen.getByRole("button", { name: "Create key" }));
  expect(await screen.findByText("Enter your password.")).toBeDefined();
  expect(screen.getByText("Enter a code.")).toBeDefined();
  expect(sent("POST /api/embedding/keys")).toEqual([]);
  fireEvent.change(screen.getByLabelText("Your password in Plotgres", { selector: "input" }), {
    target: { value: "a long password" },
  });
  fireEvent.change(screen.getByLabelText("Code from your authenticator app"), { target: { value: "123456" } });
  fireEvent.click(screen.getByRole("button", { name: "Create key" }));
  expect((await screen.findByLabelText<HTMLInputElement>("Secret")).value).toBe("plotgres_embed_secret");
  expect(screen.getByLabelText<HTMLInputElement>("Identifier").value).toBe("k1");
  fireEvent.click(screen.getByRole("button", { name: "Done" }));
  await waitFor(() => {
    expect(screen.queryByLabelText("Secret")).toBeNull();
  });
  expect(sent("POST /api/embedding/keys")).toEqual([{ name: "Portal", password: "a long password", code: "123456" }]);
  expect(screen.getByRole("link", { name: "Orders" }).parentElement?.textContent).toContain("Does not work");
  fireEvent.click(await screen.findByRole("button", { name: "Delete the key Portal" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete key" }));
  expect(await screen.findByText("No keys")).toBeDefined();
});

it("describes the events of the audit log", () => {
  expect(
    describeEvent({ action: "embed_saved", target: { kind: "dashboard", id: "d1", name: "Orders" } } as Parameters<
      typeof describeEvent
    >[0]),
  ).toContain("Let other sites show Orders");
  expect(describeChange({ field: "signed_embedding", old: "false", new: "true" })).toBe("Allowed: from no to yes");
  expect(describeChange({ field: "signed_filters", old: null, new: "customer" })).toBe("Signed filters: customer");
});

it("asks for a code for a new key when the second factor was set up after the page was loaded", async () => {
  const settings: EmbeddingSettings = {
    enabled: true,
    enabled_source: "app",
    embed_origins: [],
    keys: [],
    embeds: [],
    needs_password: true,
    needs_code: false,
  };
  const { sent } = open("/settings", "administrator", {
    "GET /api/embedding": () => Response.json(settings),
    "POST /api/embedding/keys": () =>
      Response.json({ error: { code: "second_factor_required", message: "Enter the code too." } }, { status: 403 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "New key" }));
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Portal" } });
  fireEvent.change(screen.getByLabelText("Your password in Plotgres", { selector: "input" }), {
    target: { value: "a long password" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Create key" }));
  fireEvent.input(await screen.findByLabelText("Code from your authenticator app"), { target: { value: "123456" } });
  fireEvent.click(screen.getByRole("button", { name: "Create key" }));
  await waitFor(() => {
    expect(sent("POST /api/embedding/keys")).toEqual([
      { name: "Portal", password: "a long password" },
      { name: "Portal", password: "a long password", code: "123456" },
    ]);
  });
});
