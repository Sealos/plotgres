/* Signs the visitor in, and fills a new Plotgres with what the demo shows, all through its API. */
import { addPeople } from "./people";

export type Call = (method: string, path: string, body?: object) => Promise<{ status: number; body: object }>;

/* Not secrets: this Plotgres is reachable only from the browser that it runs in. */
export const operator = { email: "operator@example.com", password: "only in this browser" };
export const visitor = { email: "visitor@example.com", password: "also only in this browser" };

/* The server checks what is sent, so these types only help to write it. docs/api.md has all of it. */
interface Visualization {
  type: "table" | "line" | "area" | "bar" | "pie" | "kpi" | "map" | "cohort" | "funnel" | "gauge" | "boxplot" | "histogram" | "sankey" | "sunburst" | "treemap" | "waterfall" | "regions";
  x_column: string | null;
  group_column: string | null;
  level_columns?: readonly string[];
  latitude_column?: string;
  longitude_column?: string;
  size_column?: string;
  y_min?: number;
  y_max?: number;
  number_suffix?: string;
  number_prefix?: string;
  compare_column?: string;
  date_style?: "month";
  goals?: { label: string; value: number }[];
  ranges?: { from: number; label: string; color: "red" | "orange" | "green" }[];
  stacked: boolean;
  show_legend: boolean;
  show_labels: boolean;
  show_totals?: boolean;
  decimals?: number;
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
interface Question {
  name: string;
  description?: string;
  visualization: Visualization;
  /** Where it is on its tab. Without it, it is on no dashboard. */
  place?: Place;
  /** The first one if it is left out. */
  tab?: string;
  click?: object;
  parameters?: readonly Parameter[];
}
type Asked = Question & (
  | { sql: string }
  | { definition: object }
);

/** The filter of both dashboards. It acts on every question that has it as a parameter. */
const country: Parameter = { name: "country", label: "Country", type: "text", default_value: null, required: false };
const ofCountry = { alias: "customers", column: "country", operator: "equals", parameter: country.name } as const;

const orders = { alias: "orders", schema: "public", table: "orders" };
const joinCustomers = {
  type: "inner", left_alias: "orders", alias: "customers", schema: "public", table: "customers",
  left_columns: ["customer_id"], right_columns: ["id"],
} as const;
const notCancelled = { alias: "orders", column: "status", operator: "not_equals", operands: ["cancelled"] } as const;

const questions: readonly Asked[] = [
  {
    name: "Revenue last month",
    sql: `SELECT round(sum(total) FILTER (WHERE ordered_at >= date_trunc('month', now()) - interval '1 month')) AS revenue,
  round(sum(total) FILTER (WHERE ordered_at < date_trunc('month', now()) - interval '1 month')) AS "the month before"
FROM orders
JOIN customers ON customers.id = customer_id
WHERE status <> 'cancelled'
  AND ordered_at >= date_trunc('month', now()) - interval '2 months'
  AND ordered_at < date_trunc('month', now())
  AND ({{country}}::text IS NULL OR country = {{country}})`,
    parameters: [country],
    visualization: { ...chart("kpi", "", { revenue: "Revenue" }), x_column: null, compare_column: "the month before", number_prefix: "€" },
    place: [8, 0, 4, 3],
  },
  {
    name: "Revenue by month",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [
        { alias: "orders", column: "ordered_at", time_bucket: "month", label: "Month" },
        { alias: "orders", column: "total", aggregate: "sum", label: "Revenue" },
      ],
      filters: [notCancelled, ofCountry],
      sorts: [{ column: 0 }],
    },
    parameters: [country],
    visualization: chart("bar", "Month", { Revenue: "" }, { number_prefix: "€" }),
    place: [0, 3, 7, 5],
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
    visualization: chart("bar", "Country", { Revenue: "" }, { show_labels: true, number_prefix: "€" }),
    click: { kind: "filter", values: [{ column: "Country", filter: country.name }] },
    place: [7, 3, 5, 5],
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
    place: [0, 8, 7, 6],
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
    place: [7, 8, 5, 6],
  },
  {
    name: "Revenue by month and category",
    definition: {
      source: { alias: "order_lines", schema: "public", table: "order_lines" },
      joins: [
        { type: "inner", left_alias: "order_lines", alias: "orders", schema: "public", table: "orders", left_columns: ["order_id"], right_columns: ["id"] },
        { type: "inner", left_alias: "order_lines", alias: "products", schema: "public", table: "products", left_columns: ["product_id"], right_columns: ["id"] },
        joinCustomers,
      ],
      formulas: [{
        name: "revenue",
        operands: [{ alias: "order_lines", column: "quantity" }, { operator: "times", alias: "order_lines", column: "unit_price" }],
      }],
      columns: [
        { alias: "orders", column: "ordered_at", time_bucket: "month", label: "Month" },
        { alias: "products", column: "category", label: "Category" },
        { formula: "revenue", aggregate: "sum", label: "Revenue" },
      ],
      filters: [notCancelled, ofCountry],
      sorts: [{ column: 0 }, { column: 1 }],
    },
    parameters: [country],
    visualization: chart("bar", "Month", { Revenue: "" }, { group_column: "Category", stacked: true, number_prefix: "€" }),
    tab: "Sales",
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
    tab: "Sales",
    place: [7, 0, 5, 6],
  },
  {
    name: "Order value by country",
    description: "Each box holds the middle half of the orders",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [{ alias: "customers", column: "country", label: "Country" }],
      filters: [notCancelled, ofCountry],
      box: { alias: "orders", column: "total" },
    },
    parameters: [country],
    visualization: { ...table, type: "boxplot", x_column: "Country", number_prefix: "€" },
    tab: "Sales",
    place: [0, 6, 6, 7],
  },
  {
    name: "Orders by value",
    description: "How many orders are worth how much",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [],
      filters: [notCancelled, ofCountry],
      histogram: { alias: "orders", column: "total" },
    },
    parameters: [country],
    visualization: { ...table, type: "histogram", number_prefix: "€" },
    tab: "Sales",
    place: [0, 13, 12, 6],
  },
  {
    name: "Revenue by category and product",
    definition: {
      source: { alias: "order_lines", schema: "public", table: "order_lines" },
      joins: [
        { type: "inner", left_alias: "order_lines", alias: "orders", schema: "public", table: "orders", left_columns: ["order_id"], right_columns: ["id"] },
        { type: "inner", left_alias: "order_lines", alias: "products", schema: "public", table: "products", left_columns: ["product_id"], right_columns: ["id"] },
        joinCustomers,
      ],
      formulas: [{
        name: "revenue",
        operands: [{ alias: "order_lines", column: "quantity" }, { operator: "times", alias: "order_lines", column: "unit_price" }],
      }],
      columns: [
        { alias: "products", column: "category", label: "Category" },
        { alias: "products", column: "name", label: "Product" },
        { formula: "revenue", aggregate: "sum", label: "Revenue" },
      ],
      filters: [notCancelled, ofCountry],
      sorts: [{ column: 2, descending: true }],
    },
    parameters: [country],
    visualization: chart("treemap", "Category", { Revenue: "" }, { group_column: "Product", number_prefix: "€" }),
    tab: "Sales",
    place: [0, 25, 12, 7],
  },
  {
    name: "Where last month's revenue came from",
    description: "Starts with the month before and adds the change in each country. The total is last month.",
    sql: `WITH months AS (
  SELECT country,
    coalesce(sum(total) FILTER (WHERE ordered_at < date_trunc('month', now()) - interval '1 month'), 0) AS before,
    coalesce(sum(total) FILTER (WHERE ordered_at >= date_trunc('month', now()) - interval '1 month'), 0) AS after
  FROM orders
  JOIN customers ON customers.id = customer_id
  WHERE status <> 'cancelled'
    AND ordered_at >= date_trunc('month', now()) - interval '2 months'
    AND ordered_at < date_trunc('month', now())
    AND ({{country}}::text IS NULL OR country = {{country}})
  GROUP BY country
)
SELECT step, change FROM (
  SELECT 0 AS place, 'Month before' AS step, sum(before) AS change FROM months
  UNION ALL SELECT 1, country, after - before FROM months
) AS steps
ORDER BY place, change DESC`,
    parameters: [country],
    visualization: chart("waterfall", "step", { change: "Revenue" }, { show_legend: true, show_totals: true, decimals: 0, number_prefix: "€" }),
    tab: "Sales",
    place: [0, 19, 12, 6],
  },
  {
    name: "Where orders come from",
    description: "Channel, country and category, from the middle outwards",
    definition: {
      source: { alias: "order_lines", schema: "public", table: "order_lines" },
      joins: [
        { type: "inner", left_alias: "order_lines", alias: "orders", schema: "public", table: "orders", left_columns: ["order_id"], right_columns: ["id"] },
        { type: "inner", left_alias: "order_lines", alias: "products", schema: "public", table: "products", left_columns: ["product_id"], right_columns: ["id"] },
        joinCustomers,
      ],
      columns: [
        { alias: "orders", column: "channel", label: "Channel" },
        { alias: "customers", column: "country", label: "Country" },
        { alias: "products", column: "category", label: "Category" },
        { alias: "order_lines", column: "quantity", aggregate: "sum", label: "Items sold" },
      ],
      filters: [notCancelled, ofCountry],
      sorts: [{ column: 3, descending: true }],
    },
    parameters: [country],
    visualization: chart("sunburst", "Channel", { "Items sold": "" }, { group_column: "Country", level_columns: ["Category"] }),
    tab: "Sales",
    place: [0, 32, 12, 7],
  },
  {
    name: "Revenue by country on a map",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [
        { alias: "customers", column: "country", label: "Country" },
        { alias: "orders", column: "total", aggregate: "sum", label: "Revenue" },
      ],
      filters: [notCancelled, ofCountry],
      sorts: [{ column: 1, descending: true }],
    },
    parameters: [country],
    visualization: chart("regions", "Country", { Revenue: "" }, { number_prefix: "€" }),
    tab: "Sales",
    place: [6, 6, 6, 7],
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
    tab: "Customers",
    place: [0, 0, 5, 7],
  },
  {
    name: "Customers on a map",
    description: "Size: number of customers. Colour: revenue per customer",
    sql: `SELECT places.country, count(DISTINCT customers.id) AS customers,
  round(sum(total) / count(DISTINCT customers.id), 2) AS "revenue per customer", latitude, longitude
FROM (VALUES ('Germany', 51.1, 10.4), ('France', 46.6, 2.5), ('Italy', 42.8, 12.8), ('Spain', 40.2, -3.6), ('Netherlands', 52.2, 5.5), ('Austria', 47.6, 14.1))
  AS places (country, latitude, longitude)
JOIN customers ON customers.country = places.country
JOIN orders ON customer_id = customers.id AND status <> 'cancelled'
GROUP BY places.country, latitude, longitude
ORDER BY customers DESC`,
    visualization: {
      ...table, type: "map", latitude_column: "latitude", longitude_column: "longitude", size_column: "customers", group_column: "revenue per customer",
      series: [{ column: "country", label: "Country", color: null }],
    },
    tab: "Customers",
    place: [5, 0, 7, 7],
  },
  {
    name: "Repeat customers",
    description: "By the month of their first order, how many ordered again in each later month",
    definition: {
      source: orders,
      joins: [joinCustomers],
      columns: [],
      filters: [notCancelled, ofCountry],
      cohort: { who: { alias: "orders", column: "customer_id" }, time: { alias: "orders", column: "ordered_at" }, period: "month", periods: 9 },
    },
    parameters: [country],
    visualization: { ...table, type: "cohort", series: [{ column: "percent", label: "", color: null }] },
    tab: "Customers",
    place: [0, 7, 12, 6],
  },
  {
    name: "Order funnel",
    sql: `SELECT step, orders FROM (
  SELECT count(*) AS ordered,
    count(*) FILTER (WHERE status <> 'cancelled') AS kept,
    count(*) FILTER (WHERE status IN ('shipped', 'delivered', 'returned')) AS sent,
    count(*) FILTER (WHERE status IN ('delivered', 'returned')) AS arrived,
    count(*) FILTER (WHERE status = 'delivered') AS not_returned
  FROM orders JOIN customers ON customers.id = customer_id
  WHERE {{country}}::text IS NULL OR country = {{country}}
) AS counts
CROSS JOIN LATERAL (VALUES (1, 'Ordered', ordered), (2, 'Not cancelled', kept), (3, 'Sent', sent), (4, 'Arrived', arrived), (5, 'Not returned', not_returned))
  AS steps (place, step, orders)
ORDER BY place`,
    parameters: [country],
    visualization: chart("funnel", "step", { orders: "Orders" }),
    tab: "Delivery",
    place: [0, 0, 7, 7],
  },
  {
    name: "Delivery rate",
    description: "Of the orders from 2 to 6 weeks ago",
    sql: `SELECT round(100.0 * count(*) FILTER (WHERE status IN ('delivered', 'returned')) / nullif(count(*), 0), 1) AS arrived
FROM orders
JOIN customers ON customers.id = customer_id
WHERE ordered_at BETWEEN now() - interval '6 weeks' AND now() - interval '2 weeks'
  AND ({{country}}::text IS NULL OR country = {{country}})`,
    parameters: [country],
    visualization: {
      ...table, type: "gauge", series: [{ column: "arrived", label: "Arrived", color: null }], y_min: 0, y_max: 100, number_suffix: " %", goals: [{ label: "Goal", value: 95 }],
      ranges: [{ from: 0, label: "Too few", color: "red" }, { from: 70, label: "Fair", color: "orange" }, { from: 90, label: "Good", color: "green" }],
    },
    tab: "Delivery",
    place: [7, 0, 5, 7],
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
    tab: "Delivery",
    place: [0, 7, 12, 6],
  },
  {
    name: "What became of the orders",
    description: "From the channel to the customer, and some of them back",
    sql: `WITH chosen AS (
  SELECT channel, status FROM orders JOIN customers ON customers.id = customer_id
  WHERE {{country}}::text IS NULL OR country = {{country}}
)
SELECT channel AS source, CASE status WHEN 'new' THEN 'Not sent yet' WHEN 'cancelled' THEN 'Cancelled' ELSE 'Sent' END AS target, count(*) AS orders
FROM chosen GROUP BY 1, 2
UNION ALL
SELECT 'Sent', CASE status WHEN 'shipped' THEN 'On the way' WHEN 'delivered' THEN 'Delivered' ELSE 'Returned' END, count(*)
FROM chosen WHERE status IN ('shipped', 'delivered', 'returned') GROUP BY 1, 2`,
    parameters: [country],
    visualization: chart("sankey", "source", { orders: "Orders" }, { group_column: "target" }),
    tab: "Delivery",
    place: [0, 13, 12, 7],
  },
  {
    name: "Orders of a customer",
    description: "Not on a dashboard, because it needs a name",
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
const customersOfTickets = { ...joinCustomers, left_alias: "tickets" };

/** Each joins support.tickets, which is in the other database, with tables of the shop. */
const combinedQuestions: readonly Asked[] = [
  {
    name: "Tickets by country and topic",
    description: "Tickets from Support, with the countries of the customers from Shop",
    definition: {
      source: tickets,
      joins: [customersOfTickets],
      columns: [
        { alias: "customers", column: "country", label: "Country" },
        { alias: "tickets", column: "topic", label: "Topic" },
        { aggregate: "count", label: "Tickets" },
      ],
      filters: [ofCountry],
      sorts: [{ column: 0 }, { column: 1 }],
    },
    parameters: [country],
    visualization: chart("bar", "Country", { Tickets: "" }, { group_column: "Topic", stacked: true }),
    place: [0, 2, 7, 6],
  },
  {
    name: "Damage tickets by product",
    description: "Tickets from Support, with the products of their orders from Shop. One order can have several products",
    definition: {
      source: tickets,
      joins: [
        customersOfTickets,
        {
          type: "inner", left_alias: "tickets", alias: "order_lines", schema: "public", table: "order_lines",
          left_columns: ["order_id"], right_columns: ["order_id"],
        },
        {
          type: "inner", left_alias: "order_lines", alias: "products", schema: "public", table: "products",
          left_columns: ["product_id"], right_columns: ["id"],
        },
      ],
      columns: [{ alias: "products", column: "name", label: "Product" }, { aggregate: "count", label: "Tickets" }],
      filters: [{ alias: "tickets", column: "topic", operator: "equals", operands: ["Damaged"] }, ofCountry],
      sorts: [{ column: 1, descending: true }],
    },
    parameters: [country],
    visualization: chart("bar", "Product", { Tickets: "" }, { show_labels: true }),
    place: [7, 2, 5, 6],
  },
  {
    name: "Repeat orders by support rating",
    description: "Of 100 closed tickets, after how many the customer ordered again within 90 days",
    sql: `SELECT rating, count(*) AS tickets,
  round(100 * avg(CASE WHEN EXISTS (
    SELECT FROM orders
    WHERE orders.customer_id = tickets.customer_id AND status <> 'cancelled'
      AND ordered_at > closed_at AND ordered_at <= closed_at + interval '90 days'
  ) THEN 1 ELSE 0 END)) AS ordered_again
FROM support.tickets -- In the database Support
JOIN customers ON customers.id = customer_id
WHERE rating IS NOT NULL
  AND closed_at + interval '90 days' <= now() -- The others still have time.
  AND ({{country}}::text IS NULL OR country = {{country}})
GROUP BY rating
ORDER BY rating`,
    parameters: [country],
    visualization: chart("bar", "rating", { ordered_again: "Ordered again, of 100" }, { show_labels: true }),
    place: [0, 8, 5, 6],
  },
  {
    name: "Late and damaged per 100 orders",
    description: "Tickets from Support, about the orders of each month from Shop. The latest months can still get more",
    sql: `SELECT date_trunc('month', ordered_at)::date AS month,
  round(100.0 * count(*) FILTER (WHERE topic = 'Late delivery') / count(DISTINCT orders.id), 1) AS late,
  round(100.0 * count(*) FILTER (WHERE topic = 'Damaged') / count(DISTINCT orders.id), 1) AS damaged
FROM orders
JOIN customers ON customers.id = customer_id
LEFT JOIN support.tickets ON tickets.order_id = orders.id -- In the database Support
WHERE orders.status <> 'cancelled'
  AND ordered_at >= date_trunc('month', now()) - interval '12 months'
  AND ({{country}}::text IS NULL OR country = {{country}})
GROUP BY month
ORDER BY month`,
    parameters: [country],
    visualization: chart("line", "month", { late: "Late", damaged: "Damaged" }, { date_style: "month" }),
    place: [5, 8, 7, 6],
  },
];

/** The folder that everybody sees. It is there from the beginning. */
const teamFolder = "00000000-0000-4000-8000-000000000001";

/** What happened to the sample shop, this many days ago. The charts over time show it. */
const events = [
  { daysAgo: 47, name: "New packaging", description: "Fewer broken teapots, we hope" },
  { daysAgo: 130, name: "Opened the phone app to everyone", description: "" },
];

/** The dashboards that a text can lead to, by their identifiers. */
interface Others { visits: string; combined: string }
interface Text { body: (others: Others) => string; tab?: string; place: Place }
interface Dashboard { name: string; description: string; tabs?: readonly string[]; texts: readonly Text[]; questions: readonly Asked[] }

/** What the first dashboard is about. Each step works with a mouse, a finger and the keyboard, and e2e/demo follows them. */
const walkthrough = ({ visits }: Others) => `### Why did revenue change, and where?
1. In **Revenue by month**, click last month, then **What changed?** Of all countries, Italy grew the most.
2. In **Revenue by country**, click Italy. The other cards follow.
3. Open [My visits](/dashboards/${visits}) and see it as another person.

Then [install Plotgres for your own database](https://plotgres.com/#install)`;

const home: Dashboard = {
  name: "Coffee and tea",
  description: "A sample shop, with orders up to today",
  tabs: ["Overview", "Sales", "Customers", "Delivery"],
  texts: [
    { body: walkthrough, place: [0, 0, 8, 3] },
    {
      tab: "Delivery",
      body: ({ combined }) => `Tickets about late and damaged parcels are in another database. The dashboard [Shop and support](/dashboards/${combined}) joins the two.`,
      place: [0, 20, 12, 2],
    },
  ],
  questions,
};

const combined: Dashboard = {
  name: "Shop and support",
  description: "Questions that join two databases",
  texts: [{
    body: () => `Each question uses two databases: support.tickets is in the database Support, and customers, orders and products are in the database Shop. Try Spain as the country.
This demo reads the other database with file_fdw. An installation uses postgres_fdw: see [Combine databases](https://plotgres.com/combine-databases/).`,
    place: [0, 0, 12, 2],
  }],
  questions: combinedQuestions,
};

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
  const shop = { name: "Shop", port: 5433, database: "shop", username: "plotgres_reader" };
  const support = { name: "Support", port: 5434, database: "support", username: "support_reader" };
  const connection = (database: typeof shop, zone: string) => ({
    ...database, host: "127.0.0.1", password: "",
    tls_mode: "disable", ca_certificate: "", default_access: "sql", max_connections: 1, statement_timeout_seconds: 20,
    row_limit: 10_000, byte_limit_megabytes: 20, time_zone: zone, expose_user_identity: false,
  });
  // PostgreSQL may not know the name that the browser has for the time zone.
  const known = await call("POST", "/api/connections/test", connection(shop, timeZone));
  const zone = known.status === 200 ? timeZone : "UTC";
  const { id: connectionId } = await request("POST", "/api/connections", connection(shop, zone));
  await request("POST", "/api/connections", connection(support, zone));
  await request("POST", "/api/users", { ...visitor, name: "Visitor", role: "editor" });
  const visits = await addPeople(request, connection(shop, zone));

  await request("POST", "/api/session", visitor);
  for (const { daysAgo, ...event } of events) {
    const day = new Date(Date.now() - daysAgo * 86_400_000).toISOString().slice(0, 10);
    await request("POST", "/api/events", { ...event, day, folder_id: teamFolder });
  }
  const add = async ({ name, description, tabs = [], texts, questions }: Dashboard, others: Others) => {
    const cards: object[] = texts.map(({ body, tab, place: [x, y, width, height] }) => ({ kind: "text", title: "", body: body(others), tab: tab ?? tabs[0], x, y, width, height }));
    for (const { place, tab, click, ...question } of questions) {
      const { id } = await request("POST", "/api/questions", {
        connection_id: connectionId, description: "", parameters: [], kind: "sql" in question ? "sql" : "builder", ...question,
      });
      if (place !== undefined) {
        const [x, y, width, height] = place;
        cards.push({
          kind: "question", question_id: id, title: "", tab: tab ?? tabs[0], click, x, y, width, height,
          mappings: question.parameters?.includes(country) === true ? [{ parameter: country.name, filter: country.name }] : [],
        });
      }
    }
    const { id } = await request("POST", "/api/dashboards", {
      name, description, refresh_seconds: null, tabs: tabs.map((tab) => ({ name: tab })), cards,
      filters: [{
        name: country.name, label: country.label, type: country.type, default_value: null,
        choices: { from: "column", connection_id: connectionId, schema: "public", table: "customers", value_column: "country", only: true },
      }],
    });
    return id;
  };
  await add(home, { visits, combined: await add(combined, { visits, combined: "" }) });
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
  const found = dashboards.find(({ name }) => name === home.name);
  return found && `dashboards/${found.id}`;
}
