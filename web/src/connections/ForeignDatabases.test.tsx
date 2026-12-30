import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, it } from "vitest";

import type { ConnectionDetails, ConnectionSummary } from "../api/types";
import type { Resource } from "../api/useResource";
import { ConnectionsContext } from "../app/connections";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { parseTables, simpleName } from "./foreign";
import { ForeignDatabases } from "./ForeignDatabases";

const connection = (id: string, name: string, changes: Partial<ConnectionDetails> = {}) =>
  ({
    id,
    name,
    host: `${id}.example.com`,
    port: 5432,
    database: `${id}_data`,
    username: "secret_reader",
    tls_mode: "disable",
    has_password: true,
    access: "sql",
    ...changes,
  }) as ConnectionDetails;
const shop = connection("shop", "Shop");
const stock = connection("stock", "Größe & Lager", { port: 6000 });
const table = (name: string, kind = "table") => ({ name, kind, columns: [] });
const scripts = {
  there: "CREATE ROLE x PASSWORD <password>;",
  here: "CREATE SERVER y;",
  undo_here: "DROP SERVER y;",
  undo_there: "DROP ROLE x;",
  setup: "abc123",
  remote_role: "plotgres_x_abc123",
  notices: ["Mind this."],
};

function open(other: ConnectionDetails = stock) {
  const server = serve({
    "GET /api/connections/shop/foreign-servers": () =>
      Response.json({
        available: true,
        servers: [
          { name: "archive", host: "old.example.com", port: "5432", database: "old", tables: 3, readable_tables: 2 },
        ],
      }),
    "GET /api/connections/stock/schema": () =>
      Response.json({
        loaded_at: "",
        schemas: [
          {
            name: "public",
            tables: [
              table("items"),
              table("places"),
              table("elsewhere", "foreign_table"),
              { ...table("employees"), some_columns: true },
            ],
          },
          { name: "old", tables: [table("items")] },
        ],
      }),
    "POST /api/connections/shop/foreign-servers/sql": () => Response.json(scripts),
    "POST /api/connections/shop/foreign-servers/check": () =>
      Response.json({
        works: false,
        findings: [
          { state: "ok", message: "It is there." },
          {
            state: "failed",
            message: "It cannot be reached.",
            advice: "Open the firewall.",
            detail: "timeout expired",
          },
        ],
      }),
  });
  const connections = { data: { connections: [shop, other] } } as unknown as Resource<{
    connections: readonly ConnectionSummary[];
  }>;
  render(
    <MemoryRouter>
      <ToastProvider>
        <SessionContext
          value={testSession({ user: { id: "a", name: "Ada", email: "ada@example.com", role: "administrator" } })}
        >
          <ConnectionsContext value={connections}>
            <ForeignDatabases connection={shop} />
          </ConnectionsContext>
        </SessionContext>
      </ToastProvider>
    </MemoryRouter>,
  );
  return server;
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const field = (label: string) => screen.getByLabelText<HTMLInputElement>(label);
const type = (label: string, value: string) => {
  fireEvent.input(field(label), { target: { value } });
};
const sql = "POST /api/connections/shop/foreign-servers/sql";

it("does not promise that the new user can read nothing else", () => {
  open();
  expect(screen.getByText(/may read the chosen tables, and what every user there may/)).toBeDefined();
});

it("says what it means for access before there is any SQL", () => {
  open();
  expect(screen.getByRole("heading", { name: "What this means for access" })).toBeDefined();
  expect(screen.getByText(/whatever access they have to the other database/)).toBeDefined();
  expect(screen.queryByText(/Part 1/)).toBeNull();
});

it("writes the SQL for tables of another connection, without its user", async () => {
  const { sent } = open();
  fireEvent.change(field("Other database"), { target: { value: "stock" } });
  press("Write the SQL");
  expect(await screen.findByText("Choose at least one table.")).toBeDefined();
  expect(sent(sql)).toEqual([]);

  const old = await screen.findByRole("group", { name: "old" });
  expect(screen.queryByLabelText("elsewhere")).toBeNull();
  // Its hidden columns would become visible.
  expect(screen.queryByLabelText("employees")).toBeNull();
  expect(screen.getByText(/^Not offered.*public\.employees/)).toBeDefined();
  fireEvent.click(within(old).getByLabelText("All in old (1)"));
  fireEvent.click(screen.getByLabelText("places"));
  press("Write the SQL");
  expect(await screen.findByDisplayValue(/CREATE ROLE x/)).toBeDefined();
  expect(screen.getByText("Mind this.")).toBeDefined();
  expect(sent(sql)).toEqual([
    {
      host: "stock.example.com",
      port: 6000,
      database: "stock_data",
      tls_mode: "disable",
      certificate_file: "",
      setup: "",
      remote_role: "",
      server: "grosse_lager_server",
      local_schema: "grosse_lager",
      schemas: [
        { name: "public", tables: ["places"] },
        { name: "old", tables: ["items"] },
      ],
    },
  ]);

  expect(screen.getByText(/undoes only this setup, abc123/)).toBeDefined();
  expect(screen.getByText("It removes the user plotgres_x_abc123.")).toBeDefined();

  // Once more without a change is the same setup, so that both parts belong together.
  press("Write the SQL");
  await waitFor(() => {
    expect(sent(sql)).toHaveLength(2);
  });
  expect(sent(sql)[1]).toMatchObject({ setup: "abc123" });

  // The SQL is never that of other fields.
  type("New schema for them here", "warehouse");
  expect(screen.queryByDisplayValue(/CREATE ROLE x/)).toBeNull();
  press("Write the SQL");
  await waitFor(() => {
    expect(sent(sql)).toHaveLength(3);
  });
  expect(sent(sql)[2]).toMatchObject({ setup: "", local_schema: "warehouse" });
  // An earlier setup, for its undo.
  type("Code of an earlier setup (optional)", " xyz789 ");
  press("Write the SQL");
  await waitFor(() => {
    expect(sent(sql)).toHaveLength(4);
  });
  expect(sent(sql)[3]).toMatchObject({ setup: "xyz789" });
});

it("does not offer a host that only an SSH server knows", () => {
  open(connection("stock", "Stock", { host: "localhost", ssh_host: "bastion" }));
  fireEvent.change(field("Other database"), { target: { value: "stock" } });
  expect(field("Host").value).toBe("");
  expect(screen.getByText(/through the SSH server bastion.*does not use that tunnel/)).toBeDefined();
});

it("writes the SQL for a server that is no connection", async () => {
  const { sent } = open();
  type("Host", "db.example.com");
  type("Database", "crm");
  type("Schemas and tables", "public\nsales.a.b");
  press("Write the SQL");
  expect(await screen.findByText(/“sales.a.b” is not a schema or a table/)).toBeDefined();
  type("Schemas and tables", 'public\nsales."a.b"');
  type("Certificate file (optional)", "/etc/ca.crt");
  press("Write the SQL");
  await waitFor(() => {
    expect(sent(sql)).toHaveLength(1);
  });
  expect(sent(sql)[0]).toMatchObject({
    host: "db.example.com",
    tls_mode: "verify-full",
    certificate_file: "/etc/ca.crt",
    schemas: [
      { name: "public", tables: [] },
      { name: "sales", tables: ["a.b"] },
    ],
  });
});

it("puts what the server refuses at its field", async () => {
  const { routes } = open();
  routes[sql] = () =>
    Response.json({ error: { code: "invalid_schemas", message: "Both have a table items." } }, { status: 422 });
  type("Host", "db.example.com");
  type("Database", "crm");
  type("Schemas and tables", "public");
  press("Write the SQL");
  await waitFor(() => {
    expect(field("Schemas and tables").getAttribute("aria-invalid")).toBe("true");
  });
  expect(screen.getByText("Both have a table items.")).toBeDefined();
});

it("shows what a check found and what to do", async () => {
  const { sent } = open();
  expect(await screen.findByText("old on old.example.com, port 5432. 2 of 3 tables can be used.")).toBeDefined();
  press("Check archive");
  expect(await screen.findByText("It does not work yet.")).toBeDefined();
  expect(screen.getByText("Open the firewall.")).toBeDefined();
  expect(screen.getByText("timeout expired")).toBeDefined();
  expect(sent("POST /api/connections/shop/foreign-servers/check")).toEqual([{ server: "archive" }]);
});

describe("parseTables", () => {
  it("takes a whole schema before its tables, and each table once", () => {
    expect(parseTables('a.x\na.x\n b \nb.y\n"C ""d"""."e.f"\n\n')).toEqual({
      schemas: [
        { name: "a", tables: ["x"] },
        { name: "b", tables: [] },
        { name: 'C "d"', tables: ["e.f"] },
      ],
    });
  });
  it("reads capitals as PostgreSQL does", () => {
    expect(parseTables('Public.Orders\nSales."Orders"\nÄrzte')).toEqual({
      schemas: [
        { name: "public", tables: ["orders"] },
        { name: "sales", tables: ["Orders"] },
        { name: "Ärzte", tables: [] },
      ],
    });
  });
  it.each(["a.b.c", "a.", ".b", '"a', 'a"b".c"'])("refuses %s", (line) => {
    expect(parseTables(line)).toEqual({ wrong: line });
  });
});

it("proposes names without quotes", () => {
  expect(["CRM (new)", "Übersicht", "2025", "pg_stats", "店"].map((name) => simpleName(name, "other"))).toEqual([
    "crm_new",
    "ubersicht",
    "other",
    "other",
    "other",
  ]);
});
