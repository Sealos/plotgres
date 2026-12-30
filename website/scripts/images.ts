// Draws the image that other sites show for a link to the website, and takes the
// screenshots of the website and the guides. scripts/website-images.sh runs it with a
// new Plotgres without a user, installed with Compose as in docs/installation.md, and the
// example database of docs/getting-started.md. It sets Plotgres up itself.
// usage: SETUP_TOKEN=<token from the log> node scripts/images.ts [address of Plotgres]
import { randomBytes } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { setTimeout } from "node:timers/promises";

import { themes } from "../src/chart-examples.ts";
import { example } from "../src/examples.ts";
import { docsRoot } from "../src/site.ts";
import { type Page, withPage } from "./browser.ts";
import { takeChartExamples } from "./chart-pictures.ts";

const app = process.argv[2] ?? "http://localhost:8080";
const token = process.env.SETUP_TOKEN;
if (token === undefined) {
  throw new Error("SETUP_TOKEN is missing. The log of a new Plotgres has it.");
}

const connection = {
  name: "Shop",
  host: "postgres",
  port: 5432,
  database: "shop",
  username: "plotgres_reader",
  password: "change-me",
  tls_mode: "disable",
  ca_certificate: "",
  default_access: "none",
  max_connections: 5,
  statement_timeout_seconds: 60,
  row_limit: 10_000,
  byte_limit_megabytes: 50,
  time_zone: "UTC",
  expose_user_identity: false,
};

const byCategory = ["Coffee", "Tea", "Accessories"]
  .map((name) => `  sum(quantity * price) FILTER (WHERE category = '${name}') AS ${name.toLowerCase()}`)
  .join(",\n");

/** The places are those on the dashboard. The first one is the question of the guide. */
const questions = [
  {
    name: "Orders per month",
    sql: example("getting-started.md", "SELECT date_trunc('month', ordered_at)::date AS month, count(*) AS orders"),
    parameters: [{ name: "since", label: "Since", type: "date", default_value: "2025-07-01", required: false }],
    chart: { type: "line", x: "month", series: ["orders"] },
    place: { x: 0, y: 0, width: 6, height: 5 },
  },
  {
    name: "Revenue by category",
    sql: `SELECT date_trunc('month', ordered_at)::date AS month,\n${byCategory}\nFROM orders JOIN products ON products.id = product_id\nGROUP BY month ORDER BY month`,
    chart: { type: "bar", x: "month", series: ["coffee", "tea", "accessories"], stacked: true },
    place: { x: 6, y: 0, width: 6, height: 5 },
  },
  {
    name: "Revenue by country",
    sql: "SELECT country, sum(quantity * price) AS revenue\nFROM orders JOIN products ON products.id = product_id\nGROUP BY country ORDER BY revenue DESC",
    chart: { type: "regions", x: "country", series: ["revenue"] },
    place: { x: 0, y: 5, width: 5, height: 5 },
  },
  {
    name: "Latest orders",
    sql: "SELECT orders.id, name AS product, country, quantity, quantity * price AS total\nFROM orders JOIN products ON products.id = product_id\nORDER BY ordered_at DESC LIMIT 50",
    place: { x: 5, y: 5, width: 7, height: 5 },
  },
];

const table = {
  type: "table",
  x_column: null,
  group_column: null,
  stacked: false,
  show_legend: true,
  show_labels: false,
  series: [],
};

/** Enters a value in a field, in the page. React notices only a change that is made without its own setter. */
const fill = `(field, value) => {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), "value").set.call(field, value);
  field.dispatchEvent(new Event("input", { bubbles: true }));
  field.dispatchEvent(new Event("change", { bubbles: true }));
}`;

/** Sends requests from the page, which has the session. */
const client =
  (page: Page) =>
  async <T extends object = { id: string }>(
    path: string,
    body: object,
    method = "POST",
    accessToken?: string,
  ): Promise<T> => {
    const headers = {
      "Content-Type": "application/json",
      ...(accessToken === undefined ? {} : { Authorization: `Bearer ${accessToken}` }),
    };
    const request = { method, headers, ...(method === "GET" ? {} : { body: JSON.stringify(body) }) };
    const { status, text } = await page.evaluate<{ status: number; text: string }>(
      `fetch(${JSON.stringify(path)}, ${JSON.stringify(request)}).then(async (answer) => ({ status: answer.status, text: await answer.text() }))`,
    );
    if (status >= 300) {
      throw new Error(`${method} ${path} answered ${status}: ${text}`);
    }
    return (text === "" ? {} : JSON.parse(text)) as T;
  };

const icon = readFileSync("../web/public/icon.svg", "utf8").replace(/<rect[^>]*>/, "");
const socialImage = `<!doctype html><style>
  body { margin: 0; display: flex; align-items: center; gap: 64px; box-sizing: border-box; width: 1200px;
    height: 630px; padding: 0 80px; background: #fbe38e; color: #2b2618; font-family: system-ui, sans-serif }
  svg { flex: none; width: 400px; height: 400px }
  h1 { margin: 0 0 20px; font-size: 104px; line-height: 1; letter-spacing: -0.04em }
  p { margin: 0; font-size: 44px; line-height: 1.25; letter-spacing: -0.015em }
</style>${icon}<div><h1>Plotgres</h1><p>Simply PostgreSQL analytics</p></div>`;

await withPage(async (page) => {
  await page.resize(1200, 630);
  await page.open(`data:text/html,${encodeURIComponent(socialImage)}`);
  const social = await page.send<{ data: string }>("Page.captureScreenshot", { format: "png" });
  writeFileSync("public/social.png", Buffer.from(social.data, "base64"));

  const waitFor = async (what: string, ready: string) => {
    const deadline = Date.now() + 30_000;
    while (!(await page.evaluate<boolean>(`Boolean(${ready})`))) {
      if (Date.now() > deadline) {
        throw new Error(
          `There is no ${what}. The page says:\n${await page.evaluate<string>("document.body.innerText")}`,
        );
      }
      await setTimeout(200);
    }
  };
  /** The workflow of the website lists the names. Takes a picture once the page has everything, so that none shows something that is loading or went wrong. With a selector for a part, of that part alone. */
  const take = async (name: string, has: { charts?: string[]; text: string }, part?: string) => {
    for (const chart of has.charts ?? []) {
      await waitFor(
        `${chart} on ${name}`,
        `document.querySelector(${JSON.stringify(`:is([role=img], [role=application])[aria-label*="${chart}"]`)})`,
      );
    }
    await waitFor(`"${has.text}" on ${name}`, `document.body.innerText.includes(${JSON.stringify(has.text)})`);
    await page.evaluate("document.fonts.ready.then(() => undefined)");
    await setTimeout(1000); // For what is drawn on a canvas.
    const clip =
      part === undefined
        ? undefined
        : await page.evaluate<object>(
            `(({ x, y, width, height }) => ({ x, y, width, height, scale: 1 }))(document.querySelector(${JSON.stringify(part)}).getBoundingClientRect())`,
          );
    const { data } = await page.send<{ data: string }>("Page.captureScreenshot", { format: "webp", quality: 80, clip });
    writeFileSync(`${docsRoot}images/${name}.webp`, Buffer.from(data, "base64"));
    console.log(name, `${Math.round((data.length * 3) / 4096)} KiB`);
  };

  await page.setTheme("light");
  await page.open(app);
  const send = client(page);
  const password = () => randomBytes(18).toString("base64url");
  const ownPassword = password();
  await send("/api/setup", { token, email: "ada@example.com", name: "Ada", password: ownPassword });
  const { id: connectionId } = await send("/api/connections", connection);
  const cards = [];
  let first: string | undefined;
  for (const { name, sql, parameters = [], chart, place } of questions) {
    const { id } = await send("/api/questions", {
      connection_id: connectionId,
      name,
      description: "",
      kind: "sql",
      sql,
      parameters,
      visualization: {
        ...table,
        type: chart?.type ?? "table",
        x_column: chart?.x ?? null,
        stacked: chart?.stacked ?? false,
        series: (chart?.series ?? []).map((column) => ({ column, label: "", color: null })),
      },
    });
    first ??= id;
    cards.push({ kind: "question", question_id: id, title: "", ...place });
  }
  const dashboard = await send("/api/dashboards", {
    name: "Sales",
    description: "Invented orders of a small shop",
    refresh_seconds: null,
    cards,
  });
  const grace = await send("/api/users", {
    email: "grace@example.com",
    name: "Grace",
    role: "viewer",
    password: password(),
  });
  await send(`/api/connections/${connectionId}/grants/${grace.id}`, { access: "view" }, "PUT");
  // The SQL of the guide is short, so the answer gets more room.
  await page.evaluate(`localStorage.setItem("plotgres.workspace", JSON.stringify({ browser: 220, editor: 26 }))`);

  for (const theme of themes) {
    await page.setTheme(theme, true); // Without animations, so that a chart is complete at once.
    await page.resize(1200, 780, 2);
    await page.open(`${app}/dashboards/${dashboard.id}`);
    await take(`dashboard-${theme}`, { charts: ["Line chart", "Bar chart", "5 places"], text: "House blend" });
    await page.resize(1200, 700, 2);
    await page.open(`${app}/questions/${first!}`);
    await take(`question-${theme}`, { charts: ["Line chart"], text: "products" });
  }

  await page.setTheme("light");
  await page.resize(1000, 400, 2);
  await page.open(`${app}/users/${grace.id}/access`);
  await take("access", { text: "Shop" });
  // The whole form for a new connection, with the result of the test at its end.
  await page.resize(1000, 1490, 2);
  await page.open(`${app}/connections/new`);
  await waitFor("form for a connection", `document.querySelector('form [name="tlsMode"]')`);
  const { name, host, database, username, password: secret, tls_mode: tlsMode } = connection;
  await page.evaluate(`{
    for (const [name, value] of Object.entries(${JSON.stringify({ name, host, database, username, password: secret, tlsMode })})) {
      (${fill})(document.querySelector(\`form [name="\${name}"]\`), value);
    }
    [...document.querySelectorAll("button")].find((button) => button.textContent === "Test connection").click();
  }`);
  await waitFor("result of the test", `document.body.innerText.includes("The connection works")`);
  // As high as the form is, whatever fields it has by now.
  const end = await page.evaluate<number>(
    `Math.max(...[...document.querySelectorAll("main button")].map((button) => button.getBoundingClientRect().bottom))`,
  );
  await page.resize(1000, Math.ceil(end) + 40, 2);
  await take("connection", { text: "The connection works" });

  // For the guides. Their data is in another database, so that the pictures above have only the tables of the shop.
  const press = async (button: string) => {
    const found = `[...document.querySelectorAll("button")].findLast((each) => (each.ariaLabel ?? each.textContent).trim() === ${JSON.stringify(button)} && !each.disabled)`;
    await waitFor(`button ${button}`, found);
    await page.evaluate(`${found}.click()`);
  };
  const customers = await send("/api/connections", { ...connection, name: "Customers", database: "customers" });
  const purchases = (column: string) => ({ alias: "purchases", column });
  const retention = await send("/api/questions", {
    connection_id: customers.id,
    name: "Customers who come back",
    description: "",
    kind: "builder",
    parameters: [],
    definition: {
      source: { alias: "purchases", schema: "public", table: "purchases" },
      columns: [],
      filters: [],
      cohort: { who: purchases("customer_id"), time: purchases("purchased_at"), period: "month", periods: 6 },
    },
    visualization: { ...table, type: "cohort", series: [{ column: "percent", label: "", color: null }] },
  });
  await page.resize(1400, 560, 2);
  await page.open(`${app}/questions/${retention.id}`);
  await take("retention", { text: "Average" });

  const newOrders = await send("/api/questions", {
    connection_id: connectionId,
    name: "Orders in the last hour",
    description: "",
    kind: "sql",
    sql: example("guides/postgresql-alerts.md", "SELECT count(*) AS orders"),
    parameters: [],
    visualization: { ...table, type: "kpi", series: [{ column: "orders", label: "", color: null }] },
  });
  await page.resize(1000, 1100, 2);
  await page.open(`${app}/questions/${newOrders.id}`);
  await press("Alerts");
  await press("New alert");
  for (const [name, value] of Object.entries({ condition: "below", lower: "1", name: "No orders in the last hour" })) {
    const field = `document.querySelector('dialog [name="${name}"]')`;
    await waitFor(`field ${name} of an alert`, field);
    await page.evaluate(`(${fill})(${field}, ${JSON.stringify(value)})`);
  }
  await press("Try it");
  await take("alert", { text: "The condition is met now." }, "dialog[open]");

  await takeChartExamples({ app, page, send, take, waitFor, connection, password: ownPassword });
});
