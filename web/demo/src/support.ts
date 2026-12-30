/* The second database of the demo, and how the two read each other. */
import combine from "./combine.sql?raw";
import type { SecondDatabase } from "./messages";
import sql from "./support.sql?raw";

export const support: SecondDatabase = {
  sql,
  combine,
  analyze: "ANALYZE support.tickets",
  // Only while the support is made.
  filesThere: {
    "/shop/orders": `SELECT id, customer_id, status, ordered_at, country,
  EXISTS (SELECT FROM order_lines JOIN products ON products.id = product_id WHERE order_id = orders.id AND name = 'Glass teapot'),
  lead(ordered_at) OVER (PARTITION BY customer_id ORDER BY ordered_at, id)
FROM orders JOIN (SELECT id AS customer_id, country FROM customers) AS customers USING (customer_id)
ORDER BY id`,
  },
  filesHere: {
    "/support/tickets":
      "SELECT id, customer_id, order_id, topic, status, opened_at, closed_at, rating FROM public.tickets",
  },
};
