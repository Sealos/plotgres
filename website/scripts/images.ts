// Draws the image that other sites show for a link to the website, and takes the
// screenshots of the website and the guides. It needs a new Plotgres without a user,
// installed with Compose as in docs/installation.md, and the example database of
// docs/getting-started.md. It sets Plotgres up itself.
// usage: SETUP_TOKEN=<token from the log> node scripts/images.ts [address of Plotgres]
import { randomBytes } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";

import { example } from "../src/examples.ts";
import { docsRoot } from "../src/site.ts";
import { type Page, withPage } from "./browser.ts";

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
    chart: { type: "pie", x: "country", series: ["revenue"] },
    place: { x: 0, y: 5, width: 5, height: 5 },
  },
  {
    name: "Latest orders",
    sql: "SELECT orders.id, name AS product, country, quantity, quantity * price AS total\nFROM orders JOIN products ON products.id = product_id\nORDER BY ordered_at DESC LIMIT 50",
    place: { x: 5, y: 5, width: 7, height: 5 },
  },
];

/** Sends requests from the page, which has the session. */
const client =
  (page: Page) =>
  async <T extends { id: string }>(path: string, body: object, method = "POST"): Promise<T> => {
    const request = { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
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

  const take = async (name: string) => {
    // Charts are drawn with an animation.
    await page.evaluate("new Promise((done) => setTimeout(done, 2500))");
    const { data } = await page.send<{ data: string }>("Page.captureScreenshot", { format: "webp", quality: 80 });
    writeFileSync(`${docsRoot}images/${name}.webp`, Buffer.from(data, "base64"));
    console.log(name, `${Math.round((data.length * 3) / 4096)} KiB`);
  };

  await page.setTheme("light");
  await page.open(app);
  const send = client(page);
  const password = () => randomBytes(18).toString("base64url");
  await send("/api/setup", { token, email: "ada@example.com", name: "Ada", password: password() });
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
        type: chart?.type ?? "table",
        x_column: chart?.x ?? null,
        group_column: null,
        stacked: chart?.stacked ?? false,
        show_legend: true,
        show_labels: false,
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
  const grace = await send("/api/users", { email: "grace@example.com", name: "Grace", role: "viewer", password: password() });
  await send(`/api/connections/${connectionId}/grants/${grace.id}`, { access: "view" }, "PUT");
  // The SQL of the guide is short, so the answer gets more room.
  await page.evaluate(`localStorage.setItem("plotgres.workspace", JSON.stringify({ browser: 220, editor: 26 }))`);

  for (const theme of ["light", "dark"] as const) {
    await page.setTheme(theme);
    await page.resize(1200, 780, 2);
    await page.open(`${app}/dashboards/${dashboard.id}`);
    await take(`dashboard-${theme}`);
    await page.resize(1200, 700, 2);
    await page.open(`${app}/questions/${first!}`);
    await take(`question-${theme}`);
  }

  await page.setTheme("light");
  await page.resize(1000, 400, 2);
  await page.open(`${app}/users/${grace.id}/access`);
  await take("access");
  // The whole form for a new connection, with the result of the test at its end.
  await page.resize(1000, 1180, 2);
  await page.open(`${app}/connections/new`);
  const { name, host, database, username, password: secret, tls_mode: tlsMode } = connection;
  await page.evaluate(`{
    for (const [name, value] of Object.entries(${JSON.stringify({ name, host, database, username, password: secret, tlsMode })})) {
      const field = document.querySelector(\`form [name="\${name}"]\`);
      // React notices only a change that is made without its own setter.
      Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), "value").set.call(field, value);
      field.dispatchEvent(new Event("change", { bubbles: true }));
    }
    [...document.querySelectorAll("button")].find((button) => button.textContent === "Test connection").click();
  }`);
  await take("connection");
});
