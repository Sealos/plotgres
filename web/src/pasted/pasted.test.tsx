import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { describe, expect, it, vi } from "vitest";

import { routes as pages } from "../routes";
import { type Handler, serve } from "../test/server";
import { lostColumns, nameFrom, textOfFile, typesLike } from "./reading";
import type { PastedList, Reading } from "./types";

const ada = { id: "u1", name: "Ada" };
const shop = { id: "c1", name: "Shop" };
const vip: PastedList = {
  id: "l1",
  name: "vip",
  connection: shop,
  private: true,
  owner: ada,
  columns: [
    { name: "kunde", type: "integer" },
    { name: "ziel", type: "number" },
  ],
  row_count: 200,
  version: 3,
  updated_at: "2026-01-31T09:00:00Z",
  updated_by: ada,
  may_change: true,
};
const reading: Reading = {
  separator: "tab",
  header: true,
  columns: [
    { name: "kunde", type: "integer" },
    { name: "ziel", type: "number" },
  ],
  asks_numbers: false,
  numbers: "",
  asks_days: false,
  days: "",
  row_count: 2,
  rows: [
    ["1", "2.5"],
    ["2", null],
  ],
  problems: [],
  problem_count: 0,
};

function open(routes: Record<string, Handler>, access = "explore") {
  const server = serve({
    "GET /api/account": () => Response.json({ ...ada, email: "ada@example.com", role: "editor" }),
    "GET /api/connections": () =>
      Response.json({
        connections: [
          { ...shop, access },
          { id: "c2", name: "Looked at", access: "view" },
        ],
      }),
    "GET /api/lists": () => Response.json({ lists: [] }),
    "POST /api/lists/read": () => Response.json(reading),
    ...routes,
  });
  render(<RouterProvider router={createMemoryRouter(pages, { initialEntries: ["/lists"] })} />);
  return server;
}
const press = (name: string | RegExp, role = "button") => {
  fireEvent.click(screen.getByRole(role, { name }));
};
const fill = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};
const bodies = (server: ReturnType<typeof open>, route: string) => server.sent(route) as Record<string, unknown>[];

describe("a new list", () => {
  it("shows what was pasted, and saves exactly that", async () => {
    const server = open({ "POST /api/lists": () => Response.json(vip, { status: 201 }) });
    fireEvent.click(await screen.findByRole("button", { name: "New lookup table" }));
    fill("Cells", "kunde\tziel\n1\t2,5\n2\t");
    const preview = within(await screen.findByRole("region", { name: "Preview" }));
    expect(preview.getAllByRole("row")).toHaveLength(3);
    expect(preview.getByText("empty")).toBeDefined();
    expect(screen.queryByLabelText("Numbers are written")).toBeNull();
    fill("Type of kunde", "text");
    await waitFor(() => {
      expect(bodies(server, "POST /api/lists/read").at(-1)?.columns).toEqual([
        { name: "kunde", type: "text" },
        { name: "ziel", type: "number" },
      ]);
    });
    fill("Name", "VIP Kunden");
    fireEvent.click(screen.getByLabelText("Only for me"));
    // Only connections that this person may explore.
    expect([...screen.getByLabelText<HTMLSelectElement>("Connection").options].map(({ text }) => text)).toEqual([
      "Shop",
    ]);
    await screen.findByDisplayValue("vip_kunden");
    press("Save lookup table");
    await waitFor(() => {
      expect(bodies(server, "POST /api/lists")).toHaveLength(1);
    });
    expect(bodies(server, "POST /api/lists")[0]).toMatchObject({
      connection_id: "c1",
      name: "vip_kunden",
      private: true,
      text: "kunde\tziel\n1\t2,5\n2\t",
      header: true,
      separator: "tab",
      is_file: false,
    });
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "New lookup table" })).toBeNull();
    });
  });

  it("asks how numbers and days are written, and names what does not fit", async () => {
    const unclear: Reading = {
      ...reading,
      asks_numbers: true,
      asks_days: true,
      problem_count: 3,
      problems: [
        { row: 2, column: "ziel", value: "1.234", message: "can mean 1.234 or 1234. Choose how numbers are written" },
      ],
    };
    const server = open({ "POST /api/lists/read": () => Response.json(unclear) });
    fireEvent.click(await screen.findByRole("button", { name: "New lookup table" }));
    fill("Cells", "x");
    expect(await screen.findByText(/Row 2, ziel: “1.234” can mean 1.234 or 1234/)).toBeDefined();
    expect(screen.getByText(/3 values do not fit their columns/)).toBeDefined();
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save lookup table" }).disabled).toBe(true);
    server.routes["POST /api/lists/read"] = () => Response.json({ ...reading, asks_numbers: true, numbers: "comma" });
    fill("Numbers are written", "comma");
    await waitFor(() => {
      expect(bodies(server, "POST /api/lists/read").at(-1)).toMatchObject({ numbers: "comma" });
    });
    await waitFor(() => {
      expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save lookup table" }).disabled).toBe(false);
    });
  });

  it("keeps the preview when a choice does not work, so that it can be changed", async () => {
    const server = open({});
    fireEvent.click(await screen.findByRole("button", { name: "New lookup table" }));
    fill("Cells", "x");
    await screen.findByRole("region", { name: "Preview" });
    server.routes["POST /api/lists/read"] = () =>
      Response.json(
        { error: { code: "invalid_list", message: "Two columns are called kunde. Give them different names." } },
        { status: 422 },
      );
    fill("Column 2", "kunde");
    expect(await screen.findByText(/Two columns are called kunde/)).toBeDefined();
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save lookup table" }).disabled).toBe(true);
    const asked = server.sent("POST /api/lists/read").length;
    fill("Column 2", "Kunde's");
    expect(await screen.findByText(/The name of the column Kunde's cannot have an apostrophe/)).toBeDefined();
    expect(server.sent("POST /api/lists/read")).toHaveLength(asked);
    server.routes["POST /api/lists/read"] = (body) =>
      Response.json({ ...reading, columns: (body as { columns: unknown }).columns });
    fill("Column 2", "kunde_2");
    await waitFor(() => {
      expect(screen.queryByText(/Two columns are called kunde/)).toBeNull();
    });
    await waitFor(() => {
      expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save lookup table" }).disabled).toBe(false);
    });
  });

  it("opens a file, whose name it takes, and says why something cannot be read", async () => {
    const server = open({});
    fireEvent.click(await screen.findByRole("button", { name: "New lookup table" }));
    const file = new File([new Uint8Array([0x4d, 0xfc, 0x6c, 0x6c, 0x65, 0x72])], "Kunden März 2026.csv");
    fireEvent.change(screen.getByLabelText("CSV file"), { target: { files: [file] } });
    await waitFor(() => {
      expect(bodies(server, "POST /api/lists/read")[0]).toEqual({ text: "Müller", is_file: true });
    });
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("kunden_marz_2026");
    expect(await screen.findByLabelText("Cells are separated by")).toBeDefined();
    server.routes["POST /api/lists/read"] = () =>
      Response.json(
        { error: { code: "invalid_list", message: "A list can have at most 20 columns. This one has 21." } },
        { status: 422 },
      );
    fill("Cells", "y");
    expect(await screen.findByText("A list can have at most 20 columns. This one has 21.")).toBeDefined();
  });

  it("is not offered to whoever may explore no connection", async () => {
    open({}, "view");
    expect(await screen.findByText(/Ask an administrator for access/)).toBeDefined();
    expect(screen.queryByRole("button", { name: "New lookup table" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Connect a database" })).toBeNull();
  });

  it("leads an administrator to a first connection", async () => {
    open({
      "GET /api/account": () => Response.json({ ...ada, email: "ada@example.com", role: "administrator" }),
      "GET /api/connections": () => Response.json({ connections: [] }),
    });
    expect((await screen.findByRole("link", { name: "Connect a database" })).getAttribute("href")).toBe(
      "/connections/new",
    );
    expect(
      screen.getByText("Lookup tables belong to a connection. Connect a PostgreSQL database first."),
    ).toBeDefined();
    expect(screen.queryByText(/Ask an administrator/)).toBeNull();
  });
});

describe("a list that is there", () => {
  const act = async (what: string) => {
    fireEvent.click(await screen.findByRole("button", { name: "Actions for vip" }));
    press(what, "menuitem");
  };

  it("shows its rows, and copies its name for SQL", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    open(
      {
        "GET /api/lists": () => Response.json({ lists: [vip] }),
        "GET /api/lists/l1": () => Response.json({ ...vip, rows: [["1", "2.5"]] }),
      },
      "sql",
    );
    fireEvent.click(await screen.findByRole("button", { name: "vip" }));
    expect(await screen.findByText("The first 1 of 200 rows")).toBeDefined();
    expect(within(screen.getByRole("region", { name: "Rows of vip" })).getByText("Whole number")).toBeDefined();
    press("Close");
    await act("Copy for SQL");
    expect(writeText).toHaveBeenCalledWith("{{list:vip}}");
  });

  it("keeps its types when it is replaced, and warns about a column that is gone", async () => {
    const server = open({
      "GET /api/lists": () => Response.json({ lists: [vip] }),
      "POST /api/lists/read": (body) =>
        Response.json({
          ...reading,
          columns: (body as { columns?: unknown }).columns ?? [{ name: "kunde", type: "text" }],
          rows: [["1"]],
        }),
      "PUT /api/lists/l1": () => Response.json(vip),
      "GET /api/lists/l1/usage": () =>
        Response.json({
          questions: [],
          dashboards: [{ id: "d1", name: "For partners", public_link: true, embedded: true }],
        }),
    });
    await act("Replace");
    expect(screen.queryByLabelText("Name")).toBeNull();
    expect(await screen.findByText("For partners, with a public link and in another site")).toBeDefined();
    fill("Cells", "kunde\n1");
    expect(await screen.findByText(/ziel is not there any more/)).toBeDefined();
    press("Replace lookup table");
    await waitFor(() => {
      expect(bodies(server, "PUT /api/lists/l1")[0]).toMatchObject({
        version: 3,
        columns: [{ name: "kunde", type: "integer" }],
      });
    });
  });

  it("can only be used by whoever may not change it", async () => {
    open(
      {
        "GET /api/lists": () =>
          Response.json({ lists: [{ ...vip, private: false, may_change: false, owner: { id: "u2", name: "Bo" } }] }),
        "GET /api/lists/l1": () => Response.json({ ...vip, rows: [] }),
      },
      "sql",
    );
    fireEvent.click(await screen.findByRole("button", { name: "Actions for vip" }));
    expect(screen.getAllByRole("menuitem").map(({ textContent }) => textContent)).toEqual(["Copy for SQL"]);
    press("vip");
    expect(
      await screen.findByText(
        /It belongs to Bo\. Bo, administrators and people with the access SQL to Shop can change it/,
      ),
    ).toBeDefined();
  });

  it("does not speak of SQL to whoever cannot write it", async () => {
    const own = { ...vip, id: "l2", name: "mine" };
    open({
      "GET /api/lists": () => Response.json({ lists: [{ ...vip, private: false, may_change: false }, own] }),
      "GET /api/lists/l1": () => Response.json({ ...vip, rows: [] }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Actions for mine" }));
    expect(screen.getAllByRole("menuitem").map(({ textContent }) => textContent)).toEqual([
      "Replace",
      "Share with the team",
      "Delete",
    ]);
    // Nothing is left for the other one.
    expect(screen.queryByRole("button", { name: "Actions for vip" })).toBeNull();
    press("vip");
    expect(await screen.findByText(/^The visual query builder can add it as a table/)).toBeDefined();
    expect(screen.queryByText("{{list:vip}}")).toBeNull();
  });

  it("says who can use the name again before one of the team is deleted", async () => {
    open({
      "GET /api/lists": () => Response.json({ lists: [{ ...vip, private: false }] }),
      "GET /api/lists/l1/usage": () => Response.json({ questions: [], dashboards: [] }),
    });
    await act("Delete");
    expect(
      await screen.findByText(
        "After that, only administrators and people with SQL access can create a team lookup table with this name.",
      ),
    ).toBeDefined();
  });

  it("names what uses it before it is deleted", async () => {
    const server = open({
      "GET /api/lists": () => Response.json({ lists: [vip] }),
      "GET /api/lists/l1/usage": () =>
        Response.json({
          questions: [
            { id: "q1", name: "Orders of VIPs", gives_events: false },
            { id: "q2", name: "Contracts", gives_events: true },
          ],
          dashboards: [],
        }),
      "DELETE /api/lists/l1": () => new Response(null, { status: 204 }),
      "POST /api/lists/l1/share": () => Response.json({ ...vip, private: false }),
    });
    await act("Delete");
    expect(await screen.findByText("Orders of VIPs")).toBeDefined();
    expect(screen.getByText("Contracts, with the events on charts, which are its rows")).toBeDefined();
    expect(screen.queryByText(/create a team lookup table with this name/)).toBeNull();
    press("Delete lookup table");
    await waitFor(() => {
      expect(server.sent("DELETE /api/lists/l1")).toHaveLength(1);
    });
    await act("Share with the team");
    press("Share");
    await waitFor(() => {
      expect(server.sent("POST /api/lists/l1/share")).toHaveLength(1);
    });
  });
});

describe("the text of a file", () => {
  it("is read in the encodings of spreadsheets", () => {
    expect(textOfFile(new TextEncoder().encode("Müller;1"))).toBe("Müller;1");
    expect(textOfFile(new Uint8Array([0x4d, 0xfc]))).toBe("Mü");
    expect(textOfFile(new Uint8Array([0xff, 0xfe, 0x4d, 0x00, 0xfc, 0x00]))).toBe("Mü");
  });

  it("gives a name that SQL can have", () => {
    expect(nameFrom("Größte Kunden (2026).csv")).toBe("grosste_kunden_2026");
    expect(nameFrom("2026.csv")).toBe("_2026");
    expect(nameFrom("x".repeat(80))).toHaveLength(50);
  });
});

it("compares the columns of a list with those before", () => {
  expect(
    typesLike(
      [
        { name: "a", type: "text" },
        { name: "b", type: "text" },
      ],
      [{ name: "a", type: "integer" }],
    ),
  ).toEqual([
    { name: "a", type: "integer" },
    { name: "b", type: "text" },
  ]);
  expect(lostColumns({ columns: [{ name: "a", type: "text" }] }, vip.columns)).toEqual(["kunde", "ziel"]);
});
