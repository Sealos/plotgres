/* Signs the visitor in, and fills a new Plotgres with what the demo shows, all through its API. */

export type Call = (method: string, path: string, body?: object) => Promise<{ status: number; body: object }>;

/* Not secrets: this Plotgres is reachable only from the browser that it runs in. */
const operator = { email: "operator@example.com", password: "only in this browser" };
const visitor = { email: "visitor@example.com", password: "also only in this browser" };

/* The server checks what is sent, so these types only help to write it. docs/api.md has all of it. */
interface Visualization {
  type: "table" | "line" | "area" | "bar" | "pie";
  x_column: string | null;
  group_column: string | null;
  stacked: boolean;
  show_legend: boolean;
  show_labels: boolean;
  series: { column: string; label: string; color: number | null }[];
}

const chart = (type: Visualization["type"], x: string, series: Record<string, string>, more: Partial<Visualization> = {}): Visualization => ({
  type,
  x_column: x,
  group_column: null,
  stacked: false,
  show_legend: Object.keys(series).length > 1 || type === "pie" || more.group_column !== undefined,
  show_labels: false,
  series: Object.entries(series).map(([column, label]) => ({ column, label, color: null })),
  ...more,
});
const table: Visualization = {
  type: "table", x_column: null, group_column: null, stacked: false, show_legend: true, show_labels: false, series: [],
};

type Place = readonly [x: number, y: number, width: number, height: number];
interface Parameter { name: string; label: string; type: string; default_value: string | null; required: boolean }
type Question = { name: string; description?: string; visualization: Visualization; place?: Place; parameters?: readonly Parameter[] } & (
  | { sql: string }
  | { definition: object }
);

/** The filter of the dashboard. It acts on every question that has it as a parameter. */
const country: Parameter = { name: "country", label: "Country", type: "text", default_value: null, required: false };
const ofCountry = { alias: "customers", column: "country", operator: "equals", parameter: country.name } as const;

const orders = { alias: "orders", schema: "public", table: "orders" };
const joinCustomers = {
  type: "inner", left_alias: "orders", alias: "customers", schema: "public", table: "customers",
  left_columns: ["customer_id"], right_columns: ["id"],
} as const;
const notCancelled = { alias: "orders", column: "status", operator: "not_equals", operands: ["cancelled"] } as const;

const questions: readonly Question[] = [
  {
    name: "Revenue per month by category",
    sql: `SELECT date_trunc('month', ordered_at)::date AS month,
  sum(quantity * unit_price) FILTER (WHERE category = 'Coffee') AS coffee,
  sum(quantity * unit_price) FILTER (WHERE category = 'Tea') AS tea,
  sum(quantity * unit_price) FILTER (WHERE category = 'Accessories') AS accessories
FROM orders
JOIN order_lines ON order_id = orders.id
JOIN products ON products.id = product_id
JOIN customers ON customers.id = customer_id
WHERE status <> 'cancelled'
  AND ordered_at >= date_trunc('month', now()) - {{months}} * interval '1 month'
  AND ({{country}}::text IS NULL OR country = {{country}})
GROUP BY month
ORDER BY month`,
    parameters: [{ name: "months", label: "Months", type: "integer", default_value: "12", required: true }, country],
    visualization: chart("bar", "month", { coffee: "Coffee", tea: "Tea", accessories: "Accessories" }, { stacked: true }),
    place: [0, 0, 7, 6],
  },
  {
    name: "Orders per day",
    description: "The last 90 full days, and the average of the 7 days up to each",
    sql: `SELECT day::date, count(orders.id) AS orders,
  round(avg(count(orders.id)) OVER (ORDER BY day ROWS 6 PRECEDING), 1) AS average
FROM generate_series(current_date - interval '90 days', current_date - interval '1 day', interval '1 day') AS day
LEFT JOIN (orders JOIN customers ON customers.id = customer_id)
  ON ordered_at >= day AND ordered_at < day + interval '1 day'
  AND ({{country}}::text IS NULL OR country = {{country}})
GROUP BY day
ORDER BY day`,
    parameters: [country],
    visualization: chart("line", "day", { orders: "Orders", average: "Average of 7 days" }),
    place: [7, 0, 5, 6],
  },
  {
    name: "Revenue by country",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [
        { alias: "customers", column: "country", label: "Country" },
        { alias: "orders", column: "total", aggregate: "sum", label: "Revenue" },
      ],
      filters: [notCancelled],
      sorts: [{ column: 1, descending: true }],
    },
    visualization: chart("bar", "Country", { Revenue: "" }, { show_labels: true }),
    place: [0, 6, 5, 5],
  },
  {
    name: "Orders by channel",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [{ alias: "orders", column: "channel", label: "Channel" }, { aggregate: "count", label: "Orders" }],
      filters: [ofCountry],
      sorts: [{ column: 1, descending: true }],
    },
    parameters: [country],
    visualization: chart("pie", "Channel", { Orders: "" }),
    place: [5, 6, 3, 5],
  },
  {
    name: "New customers per month",
    definition: {
      source: { alias: "customers", schema: "public", table: "customers" },
      columns: [
        { alias: "customers", column: "joined_at", time_bucket: "month", label: "Month" },
        { aggregate: "count", label: "Customers" },
      ],
      filters: [ofCountry],
      sorts: [{ column: 0 }],
    },
    parameters: [country],
    visualization: chart("area", "Month", { Customers: "" }),
    place: [8, 6, 4, 5],
  },
  {
    name: "Best sellers",
    description: "The last 30 days, compared with the 30 days before",
    sql: `SELECT products.name AS product, category,
  sum(quantity) FILTER (WHERE ordered_at >= now() - interval '30 days') AS sold,
  sum(quantity) FILTER (WHERE ordered_at < now() - interval '30 days') AS sold_before
FROM orders
JOIN order_lines ON order_id = orders.id
JOIN products ON products.id = product_id
JOIN customers ON customers.id = customer_id
WHERE status <> 'cancelled' AND ordered_at >= now() - interval '60 days'
  AND ({{country}}::text IS NULL OR country = {{country}})
GROUP BY products.id
ORDER BY sold DESC NULLS LAST`,
    parameters: [country],
    visualization: table,
    place: [0, 11, 6, 6],
  },
  {
    name: "Orders to send",
    description: "The oldest first",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [
        { alias: "orders", column: "id", label: "Order" },
        { alias: "orders", column: "ordered_at", label: "Ordered" },
        { alias: "customers", column: "name", label: "Customer" },
        { alias: "customers", column: "country", label: "Country" },
        { alias: "orders", column: "total", label: "Total" },
      ],
      filters: [{ alias: "orders", column: "status", operator: "equals", operands: ["new"] }, ofCountry],
      sorts: [{ column: 1 }],
      row_limit: 100,
    },
    parameters: [country],
    visualization: table,
    place: [6, 11, 6, 6],
  },
  {
    name: "Orders of a customer",
    description: "Not on the dashboard, because it needs a name",
    sql: `SELECT customers.name, country, ordered_at, channel, status, total
FROM orders
JOIN customers ON customers.id = customer_id
WHERE customers.name ILIKE {{name}} || '%'
ORDER BY ordered_at DESC
LIMIT 200`,
    parameters: [{ name: "name", label: "Name starts with", type: "text", default_value: "Robin", required: true }],
    visualization: table,
  },
];

const tickets = { alias: "tickets", schema: "support", table: "tickets" };

/** With tables of both databases. */
const combined: readonly Question[] = [
  {
    name: "Tickets by country",
    description: "The tickets are in the database Support, and the countries in the shop",
    definition: {
      source: tickets,
      joins: [{ ...joinCustomers, left_alias: "tickets" }],
      columns: [
        { alias: "customers", column: "country", label: "Country" },
        { alias: "tickets", column: "topic", label: "Topic" },
        { aggregate: "count", label: "Tickets" },
      ],
      filters: [],
      sorts: [{ column: 2, descending: true }],
    },
    visualization: chart("bar", "Country", { Tickets: "" }, { group_column: "Topic", stacked: true }),
  },
  {
    name: "Tickets per 100 orders",
    description: "The tickets are in the database Support, and the orders in the shop",
    sql: `SELECT category, count(DISTINCT orders.id) AS orders, count(DISTINCT tickets.id) AS tickets,
  round(100.0 * count(DISTINCT tickets.id) / count(DISTINCT orders.id), 1) AS per_100_orders
FROM orders
JOIN order_lines ON order_lines.order_id = orders.id
JOIN products ON products.id = product_id
LEFT JOIN support.tickets ON tickets.order_id = orders.id
GROUP BY category
ORDER BY per_100_orders DESC`,
    visualization: table,
  },
];

const welcome = "An invented shop, with orders until today. Try Italy as the country, or press Edit.";

const dashboardName = "Coffee and tea";

/** Fails unless the request succeeds. */
const strict = (call: Call) => async (method: string, path: string, body?: object) => {
  const answer = await call(method, path, body);
  if (answer.status >= 300) {
    throw new Error(`${method} ${path} answered ${String(answer.status)}: ${JSON.stringify(answer.body)}`);
  }
  return answer.body as { id: string };
};

async function fill(call: Call, timeZone: string) {
  const request = strict(call);
  const connection = (zone: string, second = false) => ({
    name: second ? "Support" : "Shop", host: "127.0.0.1", port: second ? 5434 : 5433,
    database: second ? "support" : "shop", username: second ? "support_reader" : "plotgres_reader", password: "",
    tls_mode: "disable", ca_certificate: "", default_access: "sql", max_connections: 1, statement_timeout_seconds: 20,
    row_limit: 10_000, byte_limit_megabytes: 20, time_zone: zone, expose_user_identity: false,
  });
  // PostgreSQL may not know the name that the browser has for the time zone.
  const known = await call("POST", "/api/connections/test", connection(timeZone));
  const zone = known.status === 200 ? timeZone : "UTC";
  const { id: connectionId } = await request("POST", "/api/connections", connection(zone));
  await request("POST", "/api/connections", connection(zone, true));
  await request("POST", "/api/users", { ...visitor, name: "Visitor", role: "editor" });

  await request("POST", "/api/session", visitor);
  const cards: object[] = [{ kind: "text", title: "", body: welcome, x: 0, y: 0, width: 12, height: 1 }];
  for (const { name, description = "", visualization, place, ...question } of [...questions, ...combined]) {
    const { id } = await request("POST", "/api/questions", {
      connection_id: connectionId, name, description, visualization, parameters: [],
      kind: "sql" in question ? "sql" : "builder", ...question,
    });
    if (place !== undefined) {
      const [x, y, width, height] = place;
      cards.push({ kind: "question", question_id: id, title: "", x, y: y + 1, width, height,
        mappings: question.parameters?.includes(country) === true ? [{ parameter: country.name, filter: country.name }] : [],
      });
    }
  }
  await request("POST", "/api/dashboards", {
    name: dashboardName, description: "How the shop is doing", refresh_seconds: null, cards,
    filters: [{ name: country.name, label: country.label, type: country.type, default_value: null }],
  });
}

/** Signs the visitor in. With a token for the setup, everything is new and has to be made first. */
export async function signIn(call: Call, setupToken: string | undefined, timeZone: string) {
  const request = strict(call);
  if (setupToken !== undefined) {
    await request("POST", "/api/setup", { token: setupToken, ...operator, name: "Operator" });
    await fill(call, timeZone);
    return;
  }
  if ((await call("POST", "/api/session", visitor)).status === 200) {
    return;
  }
  // The visitor chose another password.
  await request("POST", "/api/session", operator);
  const { users } = (await request("GET", "/api/users")) as unknown as { users: { id: string; email: string }[] };
  const { id } = users.find(({ email }) => email === visitor.email) ?? { id: "" };
  await request("PUT", `/api/users/${id}/password`, { password: visitor.password });
  await request("POST", "/api/session", visitor);
}

/** The dashboard of the example, unless the visitor renamed or deleted it. */
export async function findHome(call: Call): Promise<string | undefined> {
  const { dashboards } = (await strict(call)("GET", "/api/dashboards")) as unknown as { dashboards: { id: string; name: string }[] };
  const found = dashboards.find(({ name }) => name === dashboardName);
  return found && `dashboards/${found.id}`;
}
