-- The second database of the demo: the support of the shop. It runs after shop.sql, on a
-- PostgreSQL server of its own. While it is made, /shop/orders is an answer of the shop, so
-- that tickets are about customers and orders that exist.
SET timezone = 'UTC';
SELECT setseed(0.42);

CREATE TABLE tickets (
  id int PRIMARY KEY,
  customer_id int NOT NULL,
  order_id int,
  topic text NOT NULL,
  status text NOT NULL,
  opened_at timestamptz NOT NULL,
  closed_at timestamptz,
  rating int
);
COMMENT ON COLUMN tickets.customer_id IS 'The customer in the shop';
COMMENT ON COLUMN tickets.order_id IS 'The order in the shop, if it is about one';
COMMENT ON COLUMN tickets.rating IS 'From 1 to 5, by the customer';

CREATE TEMP TABLE orders (id int, customer_id int, status text, ordered_at timestamptz);
COPY orders FROM '/shop/orders';

INSERT INTO tickets
SELECT row_number() OVER (ORDER BY opened_at), customer_id, CASE WHEN topic <> 'Question' THEN id END, topic,
  CASE WHEN closed_at <= now() THEN 'closed' ELSE 'open' END, opened_at,
  CASE WHEN closed_at <= now() THEN closed_at END,
  CASE WHEN closed_at <= now() AND random() < 0.6 THEN greatest(1, 5 - floor(extract(epoch FROM closed_at - opened_at) / 86400 + 2 * random())::int) END
FROM (
  SELECT id, customer_id, opened_at, opened_at + interval '1 hour' + power(random(), 3) * interval '6 days' AS closed_at,
    CASE WHEN status = 'returned' THEN 'Return' WHEN kind < 0.45 THEN 'Late delivery' WHEN kind < 0.7 THEN 'Damaged' ELSE 'Question' END AS topic
  FROM (SELECT *, ordered_at + random() * interval '5 days' AS opened_at, random() AS kind, random() AS chance FROM orders) AS placed
  WHERE status = 'returned' OR chance < 0.09
) AS asked
WHERE opened_at <= now();

DROP TABLE orders;
ANALYZE;
CREATE ROLE support_reader LOGIN;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO support_reader;
RESET timezone;
