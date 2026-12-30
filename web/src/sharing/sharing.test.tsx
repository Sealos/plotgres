import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it, vi } from "vitest";

import { describeChange, describeEvent } from "../activity/audit";
import type { Card, Dashboard } from "../api/types";
import { opening } from "../app/opening";
import { routes } from "../routes";
import { ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";
import { embedCode, linkAddress } from "./embed";
import type { DashboardSharing, ShareLink } from "./types";

const link: ShareLink = {
  id: "l1",
  dashboard: { id: "d1", name: "Sales" },
  card_id: null,
  created_by: { id: "u1", name: "Ada" },
  created_at: "2026-01-31T12:00:00Z",
  expires_at: "2026-03-01T12:00:00Z",
  works: true,
  stopped: null,
};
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
  name: "Sales",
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
const off: DashboardSharing = {
  enabled: false,
  embed_origins: [],
  public: false,
  private: false,
  fixed_filters: [],
  blocked_cards: [],
  links: [],
};
const path = "/api/dashboards/d1/share-links";

function open(address: string, role: string, more: Record<string, Handler> = {}) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    "POST /api/dashboards/d1/cards/a/run": () => ndjson([sourceLine(3)]),
    "GET /api/slack": () => Response.json({ settings: null }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/dashboards/d1/audience": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/public-tables": () => Response.json({ connections: [] }),
    ...more,
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [address] })} />);
  return server;
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const share = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
};
/** Presses the button once it does not wait for the tables any more. */
const makeLink = async () => {
  const button = await screen.findByRole("button", { name: "Create public link" });
  await waitFor(() => {
    expect(button.getAttribute("aria-disabled")).not.toBe("true");
  });
  fireEvent.click(button);
};

it("gives a viewer only the address for people with an account", async () => {
  const { sent } = open("/dashboards/d1", "viewer");
  await share();
  expect(await screen.findByLabelText("Address")).toBeDefined();
  expect(screen.queryByText("Anyone with a public link")).toBeNull();
  expect(sent(`GET ${path}`)).toEqual([]);
});

it("says who can open the address, and that others need another one than that of this computer", async () => {
  open("/dashboards/d1", "viewer");
  await share();
  expect(
    await screen.findByText(
      "Everyone with an account can open it. Each person sees only the data that they have access to.",
    ),
  ).toBeDefined();
  expect(screen.getByText(/^This address works only on this computer/)).toBeDefined();
});

it("says that only administrators can open a private dashboard, and offers to move it", async () => {
  const { sent } = open("/dashboards/d1", "editor", {
    "GET /api/dashboards/d1": () => Response.json({ ...dashboard, folder_id: "personal" }),
    [`GET ${path}`]: () => Response.json({ ...off, private: true }),
    "GET /api/folders": () => Response.json({ folders: [{ id: "f1", name: "Team", parent_id: null }] }),
  });
  await share();
  expect(
    await screen.findByText("Only you and administrators can open it, because this dashboard is in a personal folder."),
  ).toBeDefined();
  expect(sent("GET /api/dashboards/d1/audience")).toEqual([]);
  press("Move to a folder");
  expect(await screen.findByRole("dialog", { name: /^Move/ })).toBeDefined();
});

it("offers no move to a viewer, who cannot do it", async () => {
  open("/dashboards/d1", "viewer", {
    "GET /api/dashboards/d1": () => Response.json({ ...dashboard, folder_id: "personal" }),
  });
  await share();
  expect(
    await screen.findByText("Only you and administrators can open it, because this dashboard is in a personal folder."),
  ).toBeDefined();
  expect(screen.queryByRole("button", { name: "Move to a folder" })).toBeNull();
});

it("opens from a link of the first steps, and only once", async () => {
  serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "viewer" }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    "POST /api/dashboards/d1/cards/a/run": () => ndjson([sourceLine(3)]),
  });
  const router = createMemoryRouter(routes, {
    initialEntries: [{ pathname: "/dashboards/d1", search: "?city=Rome", state: opening("share") }],
  });
  render(<RouterProvider router={router} />);
  expect(await screen.findByRole("dialog", { name: "Share Sales" })).toBeDefined();
  expect(router.state.location.state).toBeNull();
  expect(router.state.location.search).toBe("?city=Rome");
});

it("says who will not see a card, and lets an administrator change that at once", async () => {
  const shop = { connection: { id: "c1", name: "Shop" }, cards: ["a"], count: 2 };
  let people = [
    { id: "u2", name: "Vic" },
    { id: "u3", name: "Eve" },
  ];
  const { sent } = open("/dashboards/d1", "administrator", {
    [`GET ${path}`]: () => Response.json(off),
    "GET /api/dashboards/d1/audience": () =>
      Response.json({ connections: people.length === 0 ? [] : [{ ...shop, count: people.length, people }] }),
    "PUT /api/connections/c1/grants/u2": () => {
      people = people.slice(1);
      return new Response(null, { status: 204 });
    },
    "PUT /api/connections/c1/grants/u3": () =>
      Response.json({ error: { code: "forbidden", message: "Not any more." } }, { status: 403 }),
  });
  await share();
  const list = within(await screen.findByRole("list", { name: "Who cannot see all cards" }));
  expect(list.getByText(/^2 people/).parentElement?.textContent).toBe(
    "2 people with an account have no access to Shop, so they do not see the data of By city.",
  );
  press("Give Vic access to Shop");
  expect(await screen.findByText(/^1 person/)).toBeDefined();
  expect(sent("PUT /api/connections/c1/grants/u2")).toEqual([{ access: "view" }]);
  press("Give Eve access to Shop");
  expect((await screen.findAllByText("Access was not changed. Not any more.")).length).toBeGreaterThan(0);
});

it("names everybody before all of them get access, and asks once", async () => {
  const people = Array.from({ length: 8 }, (_, index) => ({
    id: `p${String(index)}`,
    name: `Person ${String(index)}`,
  }));
  let left = people;
  const { sent } = open("/dashboards/d1", "administrator", {
    [`GET ${path}`]: () => Response.json(off),
    "GET /api/dashboards/d1/audience": () =>
      Response.json({
        connections:
          left.length === 0
            ? []
            : [{ connection: { id: "c1", name: "Shop" }, cards: ["a"], count: left.length, people: left }],
      }),
    ...Object.fromEntries(
      people.map(({ id }) => [
        `PUT /api/connections/c1/grants/${id}`,
        () => {
          left = left.filter((person) => person.id !== id);
          return new Response(null, { status: 204 });
        },
      ]),
    ),
  });
  const granted = () => people.flatMap(({ id }) => sent(`PUT /api/connections/c1/grants/${id}`));
  await share();
  await screen.findByRole("list", { name: "Who cannot see all cards" });
  press("Give all 8 access");
  const dialog = within(screen.getByRole("dialog", { name: "Give 8 people access to Shop?" }));
  expect(
    within(dialog.getByRole("list", { name: "Who gets access" }))
      .getAllByRole("listitem")
      .map(({ textContent }) => textContent),
  ).toEqual(people.map(({ name }) => name));
  fireEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  expect(granted()).toEqual([]);
  press("Give all 8 access");
  fireEvent.click(
    within(screen.getByRole("dialog", { name: /^Give 8 people/ })).getByRole("button", { name: "Give access" }),
  );
  await waitFor(() => {
    expect(granted()).toHaveLength(8);
  });
});

it("says how many got access if it fails in between", async () => {
  const people = ["Ada", "Ben", "Cleo"].map((name) => ({ id: name, name }));
  open("/dashboards/d1", "administrator", {
    [`GET ${path}`]: () => Response.json(off),
    "GET /api/dashboards/d1/audience": () =>
      Response.json({ connections: [{ connection: { id: "c1", name: "Shop" }, cards: ["a"], count: 3, people }] }),
    "PUT /api/connections/c1/grants/Ada": () => new Response(null, { status: 204 }),
    "PUT /api/connections/c1/grants/Ben": () => new Response(null, { status: 204 }),
    "PUT /api/connections/c1/grants/Cleo": () =>
      Response.json({ error: { code: "not_found", message: "This person is gone." } }, { status: 404 }),
  });
  await share();
  await screen.findByRole("list", { name: "Who cannot see all cards" });
  press("Give all 3 access");
  fireEvent.click(
    within(screen.getByRole("dialog", { name: /^Give 3 people/ })).getByRole("button", { name: "Give access" }),
  );
  expect(
    await screen.findByText("Only 2 of 3 people got access. This person is gone.", {
      selector: "div:not(.visually-hidden) > p",
    }),
  ).toBeDefined();
  press("Give Cleo access to Shop");
  expect(
    await screen.findByText("Access was not changed. This person is gone.", {
      selector: "div:not(.visually-hidden) > p",
    }),
  ).toBeDefined();
});

it("tells an editor how many people do not see a card, and who can help", async () => {
  open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json(off),
    "GET /api/dashboards/d1/audience": () =>
      Response.json({ connections: [{ connection: { id: "c1", name: "Shop" }, cards: ["a"], count: 1 }] }),
  });
  await share();
  expect((await screen.findByText("1 person")).parentElement?.textContent).toContain(
    "has no access to Shop, so they do not see the data of By city. An administrator can give them access.",
  );
  expect(screen.queryByRole("button", { name: /Give/ })).toBeNull();
});

it("says whose filters have no list to choose from", async () => {
  const filter = { type: "text" as const, default_value: null, locked: false };
  const filters = [
    { ...filter, id: "f1", name: "city", label: "City" },
    { ...filter, id: "f2", name: "country", label: "", choices: { from: "column" as const, only: true } },
  ];
  open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json(off),
    "GET /api/dashboards/d1": () => Response.json({ ...dashboard, filters }),
    "GET /api/dashboards/d1/audience": () =>
      Response.json({
        connections: [
          { connection: { id: "c1", name: "Shop" }, cards: ["a"], filters: ["f1"], count: 1 },
          { connection: { id: "c2", name: "Places" }, cards: [], filters: ["f1", "f2"], count: 2 },
        ],
      }),
  });
  await share();
  expect((await screen.findByText("1 person")).parentElement?.textContent).toContain(
    "has no access to Shop, so they do not see the data of By city. They also do not get the values to choose from in City. They can still type a value.",
  );
  expect(screen.getByText("2 people").parentElement?.textContent).toContain(
    "have no access to Places, so they do not get the values to choose from in City, country. Where only values of the list are accepted, they have only the default.",
  );
});

it("says who can allow public links", async () => {
  open("/dashboards/d1", "editor", { [`GET ${path}`]: () => Response.json(off) });
  await share();
  expect(await screen.findByText(/An administrator can allow them/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Create public link" })).toBeNull();
});

it("lists the tables before a link is made, for the cards that it shows", async () => {
  const other: Card = { ...card, id: "b", title: "Salaries", y: 4 };
  open("/dashboards/d1", "editor", {
    "GET /api/dashboards/d1": () => Response.json({ ...dashboard, cards: [card, other] }),
    "POST /api/dashboards/d1/cards/b/run": () => ndjson([sourceLine(3)]),
    [`GET ${path}`]: () => Response.json({ ...off, enabled: true }),
    "GET /api/dashboards/d1/public-tables": () =>
      Response.json({
        connections: [
          {
            connection: { id: "c1", name: "Shop" },
            tables: [{ schema: "public", name: "orders" }, { schema: "hr", name: "pay" }, {}],
            cards: [
              { id: "a", tables: [0], doubt: "" },
              { id: "b", tables: [1, 2], doubt: "function", functions: ["peek"] },
            ],
          },
          { connection: { id: "c2", name: "Stock" }, tables: [{}], cards: [{ id: "b", tables: [0], doubt: "" }] },
        ],
      }),
  });
  await share();
  const tables = within(await screen.findByRole("list", { name: "Tables by connection" }));
  const names = (connection: string) =>
    within(tables.getByRole("list", { name: `Tables of ${connection}` }))
      .getAllByRole("listitem")
      .map(({ textContent }) => textContent);
  expect(names("Shop")).toEqual(["hr.pay", "orders"]);
  expect(tables.getByText("And 1 table whose name your access does not let you see.")).toBeDefined();
  expect(tables.getByText("1 table whose name your access does not let you see.")).toBeDefined();
  expect(
    tables.getByText("There can be more: Salaries calls peek, and a function of the database can read any table."),
  ).toBeDefined();
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "a" } });
  expect(names("Shop")).toEqual(["orders"]);
  expect(tables.queryByText("Stock")).toBeNull();
  expect(tables.queryByText(/There can be more/)).toBeNull();
});

it("names the lookup tables whose values visitors get", async () => {
  const other: Card = { ...card, id: "b", title: "Salaries", y: 4 };
  open("/dashboards/d1", "editor", {
    "GET /api/dashboards/d1": () => Response.json({ ...dashboard, cards: [card, other] }),
    "POST /api/dashboards/d1/cards/b/run": () => ndjson([sourceLine(3)]),
    [`GET ${path}`]: () => Response.json({ ...off, enabled: true }),
    "GET /api/dashboards/d1/public-tables": () =>
      Response.json({
        connections: [
          {
            connection: { id: "c1", name: "Shop" },
            tables: [{ schema: "public", name: "orders" }],
            pasted: [{ name: "vip" }, { name: "goals" }, {}],
            cards: [
              { id: "a", tables: [0], doubt: "", pasted: [0, 1] },
              { id: "b", tables: [], doubt: "", pasted: [2] },
            ],
          },
        ],
      }),
  });
  await share();
  const tables = within(await screen.findByRole("list", { name: "Tables by connection" }));
  const names = () =>
    within(tables.getByRole("list", { name: "Lookup tables of Shop" }))
      .getAllByRole("listitem")
      .map(({ textContent }) => textContent);
  expect(names()).toEqual(["goals", "vip"]);
  expect(tables.getByText("And values of 1 lookup table whose name your access does not let you see.")).toBeDefined();
  expect(screen.getByText(/^The link uses these tables/).textContent).toContain("1 table and 3 lookup tables.");
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "b" } });
  expect(tables.queryByRole("list", { name: "Lookup tables of Shop" })).toBeNull();
  expect(tables.queryByText("No tables.")).toBeNull();
  expect(tables.getByText(/^Values of 1 lookup table whose name/)).toBeDefined();
});

it("lists the tables of the lists of filters once visitors may see these", async () => {
  open("/dashboards/d1", "editor", {
    "GET /api/dashboards/d1": () =>
      Response.json({
        ...dashboard,
        cards: [card, { ...card, id: "b", title: "Salaries", y: 4 }],
        filters: [
          {
            id: "f",
            name: "city",
            label: "City",
            type: "text",
            default_value: null,
            locked: false,
            choices: { from: "", hidden: true },
          },
        ],
      }),
    "POST /api/dashboards/d1/cards/b/run": () => ndjson([sourceLine(3)]),
    [`GET ${path}`]: () =>
      Response.json({
        ...off,
        enabled: true,
        fixed_filters: [
          { name: "City", card_id: null, with_lists: false },
          { name: "Status", card_id: null, with_lists: true },
          { name: "Region", card_id: "b", with_lists: true },
        ],
        blocked_cards: [
          { card_id: "a", with_lists: false },
          { card_id: "b", with_lists: true },
        ],
      }),
    "GET /api/dashboards/d1/public-tables": () =>
      Response.json({
        connections: [
          {
            connection: { id: "c1", name: "Shop" },
            tables: [{ schema: "public", name: "orders" }],
            cards: [
              { id: "a", tables: [0], doubt: "" },
              { id: "b", tables: [0], doubt: "" },
            ],
            lists: [],
          },
          {
            connection: { id: "c2", name: "Geo" },
            tables: [{ schema: "public", name: "cities" }],
            cards: [],
            lists: [{ filter: "City", cards: ["a"], tables: [0], doubt: "failed" }],
          },
        ],
      }),
  });
  await share();
  const tables = within(await screen.findByRole("list", { name: "Tables by connection" }));
  expect(tables.queryByText("cities")).toBeNull();
  expect(screen.getByText("Visitors cannot change these filters: City, Status.").parentElement?.textContent).toContain(
    "so they stay as the dashboard has them.",
  );
  expect(screen.getByText(/^Visitors never see the data of .+, Salaries\.$/)).toBeDefined();
  expect(
    screen.getByText(/visitors type a value, except where only the values of a list are accepted\.$/),
  ).toBeDefined();
  fireEvent.click(screen.getByLabelText("Visitors may see the lists of the filters"));
  expect(tables.getByText("cities")).toBeDefined();
  expect(screen.getByText("Visitors cannot change this filter: Status.")).toBeDefined();
  expect(screen.getByText("Visitors never see the data of Salaries.")).toBeDefined();
  expect(
    tables.getByText(
      "There can be more: the list of the filter “City” does not work now, so PostgreSQL does not say what it reads.",
    ),
  ).toBeDefined();
  expect(screen.getByText(/^The link uses these tables/).textContent).toContain("2 tables, and there can be more.");
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "b" } });
  expect(tables.queryByText("cities")).toBeNull();
  expect(screen.getByText("Visitors cannot change this filter: Region.")).toBeDefined();
});

it("asks before it makes a link without knowing the tables", async () => {
  const { sent } = open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json({ ...off, enabled: true }),
    [`POST ${path}`]: () => Response.json({ link, token: "secret-token" }, { status: 201 }),
    "GET /api/dashboards/d1/public-tables": () =>
      Response.json({ error: { code: "internal_error", message: "Something went wrong." } }, { status: 500 }),
  });
  await share();
  expect(await screen.findByText(/^Plotgres cannot tell which tables these are at the moment/)).toBeDefined();
  await makeLink();
  const question = screen.getByRole("alertdialog", { name: "Create the link without knowing its tables?" });
  expect(sent(`POST ${path}`)).toHaveLength(0);
  fireEvent.click(within(question).getByRole("button", { name: "Create it anyway" }));
  expect(await screen.findByLabelText("Public link")).toBeDefined();
  expect(sent(`POST ${path}`)).toHaveLength(1);
});

it("asks too if the database could not be looked at, and lets people try again", async () => {
  let doubt = "unavailable";
  const { sent } = open("/dashboards/d1", "editor", {
    "GET /api/dashboards/d1": () =>
      Response.json({ ...dashboard, cards: [card, { ...card, id: "b", title: "Salaries", y: 4 }] }),
    "POST /api/dashboards/d1/cards/b/run": () => ndjson([sourceLine(3)]),
    [`GET ${path}`]: () => Response.json({ ...off, enabled: true }),
    [`POST ${path}`]: () => Response.json({ link, token: "secret-token" }, { status: 201 }),
    "GET /api/dashboards/d1/public-tables": () =>
      Response.json({
        connections: [
          {
            connection: { id: "c1", name: "Shop" },
            tables: [],
            cards: [
              { id: "a", tables: [], doubt },
              { id: "b", tables: [], doubt: "" },
            ],
            lists: [],
          },
        ],
      }),
  });
  await share();
  const tryAgain = () =>
    within(screen.getByRole("dialog", { name: "Share Sales" })).queryByRole("button", { name: "Try again" });
  expect(await screen.findByText(/could not be looked at/)).toBeDefined();
  await makeLink();
  fireEvent.click(
    within(screen.getByRole("alertdialog", { name: "Create the link without knowing its tables?" })).getByRole(
      "button",
      { name: "Cancel" },
    ),
  );
  expect(sent(`POST ${path}`)).toHaveLength(0);
  // Of the other card, everything is known.
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "b" } });
  expect(tryAgain()).toBeNull();
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "" } });
  doubt = "";
  fireEvent.click(tryAgain() ?? document.body);
  await waitFor(() => {
    expect(screen.queryByText(/could not be looked at/)).toBeNull();
  });
  expect(tryAgain()).toBeNull();
  await makeLink();
  expect(await screen.findByLabelText("Public link")).toBeDefined();
});

it("waits a few seconds for the tables before a link can be made, and then asks", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  try {
    let answer: (response: Response) => void = () => undefined;
    const { sent } = open("/dashboards/d1", "editor", {
      [`GET ${path}`]: () => Response.json({ ...off, enabled: true }),
      "GET /api/dashboards/d1/public-tables": () =>
        new Promise<Response>((resolve) => {
          answer = resolve;
        }),
    });
    await share();
    const button = await screen.findByRole("button", { name: "Create public link" });
    const status = screen.getByText("Finding the tables that it uses");
    expect(button.getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(button);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    act(() => {
      vi.advanceTimersByTime(5000);
    });
    expect(button.getAttribute("aria-disabled")).not.toBe("true");
    fireEvent.click(button);
    expect(screen.getByRole("alertdialog", { name: "Create the link without knowing its tables?" })).toBeDefined();
    await act(async () => {
      answer(Response.json({ connections: [] }));
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(screen.queryByRole("alertdialog")).toBeNull();
    });
    // The same element, so that a screen reader says it.
    expect(status.textContent).toBe("It shows nothing of a table now.");
    expect(status.getAttribute("role")).toBe("status");
    expect(sent(`POST ${path}`)).toHaveLength(0);
  } finally {
    vi.useRealTimers();
  }
});

it("makes a link, shows it once with the code for other sites, and revokes it", async () => {
  let sharing: DashboardSharing = { ...off, enabled: true, embed_origins: ["https://a.example"] };
  const { sent } = open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json(sharing),
    [`POST ${path}`]: () => {
      sharing = { ...sharing, public: true, links: [{ ...link, card_id: "a" }] };
      return Response.json({ link: sharing.links[0], token: "secret-token" }, { status: 201 });
    },
    "DELETE /api/share-links/l1": () => {
      sharing = { ...sharing, public: false, links: [] };
      return new Response(null, { status: 204 });
    },
  });
  await share();
  expect(await screen.findByText("All columns of a table that are not hidden can be read")).toBeDefined();
  expect(screen.getByText(/a hidden one too if a visible link needs its value/)).toBeDefined();
  fireEvent.change(await screen.findByLabelText("Show"), { target: { value: "a" } });
  fireEvent.change(screen.getByLabelText("The link ends"), { target: { value: "" } });
  await makeLink();
  const { origin } = window.location;
  expect((await screen.findByLabelText<HTMLInputElement>("Public link")).value).toBe(`${origin}/shared#secret-token`);
  expect(sent(`POST ${path}`)).toEqual([{ card_id: "a", expires_in_days: null }]);
  expect(await screen.findByText("Public")).toBeDefined();
  fireEvent.change(screen.getByLabelText("Colours in another site"), { target: { value: "dark" } });
  expect(screen.getByLabelText<HTMLTextAreaElement>("Code for another site").value).toContain(
    `<iframe src="${origin}/embed?theme=dark#secret-token" title="By city"`,
  );

  press("Revoke the link to By city");
  press("Revoke link");
  await waitFor(() => {
    expect(screen.queryByText("Public")).toBeNull();
  });
  expect(screen.queryByLabelText("Public link")).toBeNull();
  expect(screen.getByRole("button", { name: "Create public link" })).toBeDefined();
});

it("asks before a click outside takes a new link away, and keeps it when another one is revoked", async () => {
  const older = { ...link, id: "l0", card_id: "a" };
  let links: ShareLink[] = [older];
  open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () => Response.json({ ...off, enabled: true, links }),
    [`POST ${path}`]: () => {
      links = [link, older];
      return Response.json({ link, token: "secret-token" }, { status: 201 });
    },
    "DELETE /api/share-links/l0": () => {
      links = [link];
      return new Response(null, { status: 204 });
    },
  });
  // Dialogs have no size in these tests, so everything but 0, 0 is outside.
  const clickOutside = () => {
    const dialog = screen.getByRole("dialog", { name: "Share Sales" });
    fireEvent.pointerDown(dialog, { clientX: 5, clientY: 5 });
    fireEvent.click(dialog, { clientX: 5, clientY: 5 });
  };
  await share();
  await screen.findByRole("button", { name: "Create public link" });
  clickOutside(); // Nothing is lost yet.
  expect(screen.queryByRole("dialog")).toBeNull();

  await share();
  await makeLink();
  await screen.findByLabelText("Public link");
  fireEvent.click(await screen.findByRole("button", { name: "Revoke the link to By city" }));
  press("Revoke link");
  await waitFor(() => {
    expect(screen.queryByRole("button", { name: "Revoke the link to By city" })).toBeNull();
  });
  expect(screen.getByLabelText<HTMLInputElement>("Public link").value).toContain("secret-token");

  clickOutside();
  expect(screen.getByRole("alertdialog", { name: "Close this?" }).textContent).toContain(
    "The public link is not shown again.",
  );
  press("Cancel");
  expect(screen.getByLabelText<HTMLInputElement>("Public link").value).toContain("secret-token");
  clickOutside();
  press("Close anyway");
  expect(screen.queryByRole("dialog")).toBeNull();
  await share();
  expect(await screen.findByRole("button", { name: "Create public link" })).toBeDefined();
});

it("says that a private dashboard has no public link, and why old ones do not work", async () => {
  open("/dashboards/d1", "editor", {
    [`GET ${path}`]: () =>
      Response.json({ ...off, enabled: true, private: true, links: [{ ...link, works: false, stopped: "private" }] }),
  });
  await share();
  expect(await screen.findByText(/Move it to a team folder first/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Create public link" })).toBeNull();
  const line = screen.getByRole("row", { name: /The whole dashboard/ });
  expect(line.textContent).toContain("Stopped");
  expect(line.textContent).toContain("It works again once the dashboard is shared.");
});

it("writes code that a title cannot break out of", () => {
  const code = embedCode("https://p.example", "t", `"><script>alert(1)</script>`, "light");
  expect(code).toContain(`title="&quot;>&lt;script>alert(1)&lt;/script>"`);
  expect(code).toContain(`src="https://p.example/embed?theme=light#t"`);
  const frame = new DOMParser().parseFromString(code, "text/html");
  expect(frame.querySelectorAll("script")).toHaveLength(1);
  expect(frame.querySelector("iframe")?.title).toBe(`"><script>alert(1)</script>`);
  expect(linkAddress("https://p.example", "t")).toBe("https://p.example/shared#t");
});

it("lets an administrator allow links, list the sites and revoke any link", async () => {
  const settings = {
    enabled: false,
    enabled_source: "app",
    embed_origins: [] as string[],
    embed_origins_source: "app",
  };
  let links = [link, { ...link, id: "l2", works: false }];
  const server = open("/settings", "administrator", {
    "GET /api/sharing": () => Response.json(settings),
    "PUT /api/sharing": () =>
      Response.json(
        { error: { code: "invalid_embed_origins", message: "Each site must be an address." } },
        { status: 422 },
      ),
    "GET /api/share-links": () => Response.json({ links, next_before: null }),
    "DELETE /api/share-links/l1": () => {
      links = links.slice(1);
      return new Response(null, { status: 204 });
    },
  });
  const region = await screen.findByRole("region", { name: "Public links" });
  fireEvent.click(within(region).getByLabelText("Allow public links"));
  fireEvent.input(within(region).getByLabelText(/^Sites that may show dashboards/), {
    target: { value: "https://a.example, b\nhttps://c.example\n" },
  });
  fireEvent.click(within(region).getByRole("button", { name: "Save" }));
  expect(await screen.findByText("Each site must be an address.")).toBeDefined();
  expect(server.sent("PUT /api/sharing")).toEqual([
    { enabled: true, embed_origins: ["https://a.example", "b", "https://c.example"] },
  ]);
  expect(within(region).getByText("Does not work")).toBeDefined();
  expect(within(region).getByText("Turned off")).toBeDefined();

  fireEvent.click(within(region).getAllByRole("button", { name: "Revoke the link to Sales" })[0] ?? region);
  press("Revoke link");
  await waitFor(() => {
    expect(screen.getAllByRole("button", { name: "Revoke the link to Sales" })).toHaveLength(1);
  });
});

it("asks for the tables of a link only when an administrator opens them", async () => {
  const { sent } = open("/settings", "administrator", {
    "GET /api/sharing": () =>
      Response.json({ enabled: true, enabled_source: "app", embed_origins: [], embed_origins_source: "app" }),
    "GET /api/share-links": () => Response.json({ links: [link], next_before: null }),
    "GET /api/share-links/l1/tables": () =>
      Response.json({
        connections: [
          {
            connection: { id: "c1", name: "Shop" },
            tables: [{ schema: "public", name: "orders" }],
            cards: [{ id: "a", tables: [0], doubt: "failed" }],
          },
        ],
      }),
  });
  const summary = await screen.findByText("Tables", { selector: "summary" });
  expect(sent("GET /api/share-links/l1/tables")).toEqual([]);
  const disclosure = summary.closest("details");
  if (disclosure !== null) {
    disclosure.open = true;
    fireEvent(disclosure, new Event("toggle"));
  }
  expect(within(await screen.findByRole("list", { name: "Tables of Shop" })).getByText("orders")).toBeDefined();
  expect(
    screen.getByText("There can be more: one card does not work now, so PostgreSQL does not say what it reads."),
  ).toBeDefined();
});

it("does not offer to change what the server sets", async () => {
  open("/settings", "administrator", {
    "GET /api/sharing": () =>
      Response.json({
        enabled: true,
        enabled_source: "environment",
        embed_origins: ["https://a.example"],
        embed_origins_source: "environment",
      }),
    "GET /api/share-links": () => Response.json({ links: [], next_before: null }),
  });
  const region = await screen.findByRole("region", { name: "Public links" });
  expect(within(region).getByLabelText<HTMLInputElement>("Allow public links").disabled).toBe(true);
  expect(within(region).queryByRole("button", { name: "Save" })).toBeNull();
  expect(within(region).getByText("PLOTGRES_EMBED_ORIGINS")).toBeDefined();
});

it("describes the events of the audit log", () => {
  const event = {
    id: "1",
    occurred_at: "",
    actor: null,
    connection: null,
    ip_address: null,
    changes: [],
    target: { kind: "dashboard", id: "d1", name: "Sales" },
  };
  expect(describeEvent({ ...event, action: "share_link_created" })).toBe("Created a public link to Sales");
  expect(describeChange({ field: "public_links", old: "false", new: "true" })).toBe("Public links: from no to yes");
  expect(describeChange({ field: "embed_origins", old: "", new: "https://a.example" })).toBe(
    "Sites that may show dashboards: from nobody to https://a.example",
  );
});
