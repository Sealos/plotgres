// What scripts/e2e.sh starts. The Makefile sets the variables.

function variable(name: string): string {
  const value = process.env[name];
  if (value === undefined || value === "") {
    throw new Error(`${name} is not set. Use the make commands in docs/development.md.`);
  }
  return value;
}

/** Address of Plotgres in the browser. */
export const url = variable("E2E_URL");
/** The path below which Plotgres is, such as /analytics, or nothing at the root of the host. */
export const path = process.env.E2E_PATH ?? "";
/** Whether the web app comes from Vite instead of the production build. */
export const development = process.env.E2E_DEV === "1";
/** Separates the output of environments that run at the same time. */
export const prefix = variable("DOCKER_PREFIX");
export const serverContainer = `${variable("E2E_PROJECT")}-server-1`;

/** The SMTP server. It shows what it got at its port 8025. */
export const mailContainer = `${variable("E2E_PROJECT")}-mail-1`;

export type Role = "administrator" | "editor" | "viewer";

export interface Account {
  email: string;
  name: string;
  password: string;
}

const password = "made-up password";
export const accounts: Record<Role, Account> = {
  administrator: { email: "admin@example.com", name: "Ada Admin", password },
  editor: { email: "editor@example.com", name: "Edda Editor", password },
  viewer: { email: "viewer@example.com", name: "Vico Viewer", password },
};

/** The people that an administrator adds after the setup. */
export const newUsers = (["editor", "viewer"] as const).map((role) => ({ ...accounts[role], role }));

/** Where Plotgres keeps its own data, for what only time could change otherwise. */
export const metadata = { database: "plotgres", login: { user: "plotgres", password: "plotgres" } };

/** The sample database, as Plotgres reaches it. Its content is in sample/shop.sql. */
export const sample = {
  host: "postgres",
  port: 5432,
  database: "shop",
  /** Can read everything except the table salaries. */
  reader: { user: "reader", password: "reader-password" },
  /** Can also write, which Plotgres should warn about. */
  writer: { user: "writer", password: "writer-password" },
  /** The same PostgreSQL, as this machine reaches it. */
  local: { host: "127.0.0.1", port: Number(variable("E2E_DB_PORT")) },
};
