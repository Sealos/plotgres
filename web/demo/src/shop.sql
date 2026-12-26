-- The sample shop of the demo. It is made in the browser each time the demo opens,
-- so it always ends now. Nobody can change it, so nothing of it has to be kept.
--
-- What can be found in it: since the beginning of last month, Italy orders more than twice as much as before. So Italy
-- grew the most last month, in any season. The first dashboard asks for it, and shop.test.ts checks it for many days.
SET timezone = 'UTC';
-- When last month began in the time zone of the connection, see shop.ts. It can be another month than in UTC.
SELECT set_config('shop.last_month', (date_trunc('month', now()) - interval '1 month')::text, false);
DO $$
BEGIN
  PERFORM set_config('timezone', coalesce(current_setting('shop.time_zone', true), 'UTC'), false);
  PERFORM set_config('shop.last_month', (date_trunc('month', now()) - interval '1 month')::text, false);
EXCEPTION WHEN invalid_parameter_value THEN
  NULL; -- PostgreSQL does not know it, so the connection has UTC too.
END
$$;
SET timezone = 'UTC';
SELECT setseed(0.42); -- The same shop for everyone, apart from its dates.

CREATE TABLE products (
  id int PRIMARY KEY,
  name text NOT NULL,
  category text NOT NULL,
  price numeric(8, 2) NOT NULL
);
CREATE TABLE customers (
  id int PRIMARY KEY,
  name text NOT NULL,
  country text NOT NULL,
  newsletter boolean NOT NULL,
  joined_at timestamptz NOT NULL
);
CREATE TABLE orders (
  id int PRIMARY KEY,
  customer_id int NOT NULL REFERENCES customers,
  channel text NOT NULL,
  status text NOT NULL,
  total numeric(10, 2) NOT NULL,
  ordered_at timestamptz NOT NULL
);
CREATE TABLE order_lines (
  order_id int NOT NULL REFERENCES orders,
  product_id int NOT NULL REFERENCES products,
  quantity int NOT NULL,
  unit_price numeric(8, 2) NOT NULL,
  PRIMARY KEY (order_id, product_id)
);
COMMENT ON COLUMN orders.status IS 'new, shipped, delivered, returned or cancelled';
COMMENT ON COLUMN orders.total IS 'In euros, with tax';

INSERT INTO products VALUES
  (1, 'House blend', 'Coffee', 9.50), (2, 'Dark roast', 'Coffee', 11.00), (3, 'Decaf', 'Coffee', 10.50),
  (4, 'Espresso beans', 'Coffee', 12.80), (5, 'Green tea', 'Tea', 7.20), (6, 'Black tea', 'Tea', 6.80),
  (7, 'Mint tea', 'Tea', 5.90), (8, 'Rooibos', 'Tea', 6.40), (9, 'Two mugs', 'Accessories', 24.00),
  (10, 'Hand grinder', 'Accessories', 48.00), (11, 'Paper filters', 'Accessories', 4.50), (12, 'Glass teapot', 'Accessories', 32.00);

-- 540 days of orders: more over time, before the holidays and at weekends.
CREATE TEMP TABLE placed AS
WITH growth AS MATERIALIZED (
  SELECT current_setting('shop.last_month')::timestamptz AS begins
), days AS MATERIALIZED (
  SELECT day, 6 + 14 * (540 - ago) / 540.0
    * CASE WHEN extract(isodow FROM day) >= 6 THEN 1.35 ELSE 1 END
    * CASE extract(month FROM day) WHEN 12 THEN 1.5 WHEN 11 THEN 1.25 WHEN 7 THEN 0.8 WHEN 8 THEN 0.75 ELSE 1 END
    * (0.8 + 0.4 * random()) AS orders
  FROM generate_series(0, 540) AS ago, LATERAL (SELECT date_trunc('day', now()) - ago * interval '1 day' AS day) AS dates
), times AS MATERIALIZED (
  SELECT date_trunc('minute', day + interval '7 hours' * random() + interval '17 hours' * random()) AS ordered_at, false AS from_italy
  FROM days, generate_series(1, orders::int)
), more AS MATERIALIZED (
  -- A fifth of the other orders is from Italy.
  SELECT date_trunc('minute', day + interval '7 hours' * random() + interval '17 hours' * random()) AS ordered_at, true AS from_italy
  FROM days, generate_series(1, (0.32 * orders)::int)
  WHERE day >= (SELECT begins FROM growth) - interval '1 day'
)
SELECT row_number() OVER (ORDER BY ordered_at, from_italy)::int AS id, ordered_at, from_italy,
  random() AS who, random() AS way, random() AS fate
FROM (SELECT * FROM times UNION ALL SELECT * FROM more WHERE ordered_at >= (SELECT begins FROM growth)) AS times
WHERE ordered_at <= now();

-- Each customer joins with a first order. Later ones come from anybody who is there by then.
CREATE TEMP TABLE bought AS
SELECT id, ordered_at, from_italy, way, fate, who < 0.32 OR id <= 20 AS first,
  count(*) FILTER (WHERE who < 0.32 OR id <= 20) OVER (ORDER BY id)::int AS known, power(random(), 1.3) AS which
FROM placed;

INSERT INTO customers
SELECT known,
  (ARRAY['Alex', 'Robin', 'Kim', 'Sam', 'Noa', 'Charlie', 'Jo', 'Luca', 'Mika', 'Sasha', 'Toni', 'Andrea', 'Nico', 'Jules', 'Marin', 'Elia'])[1 + floor(16 * random())::int]
    || ' ' || chr(65 + floor(26 * random())::int) || '.',
  CASE WHEN from_italy THEN 'Italy' ELSE (ARRAY['Germany', 'Germany', 'Germany', 'France', 'France', 'Italy', 'Italy', 'Spain', 'Netherlands', 'Austria'])[1 + floor(10 * random())::int] END,
  random() < 0.4,
  ordered_at - interval '20 minutes' * random()
FROM bought WHERE first;

CREATE TEMP TABLE lines AS
SELECT DISTINCT ON (order_id, product_id) order_id, product_id, quantity FROM (
  SELECT id AS order_id, 1 + floor(12 * power(random(), 1.25))::int AS product_id, 1 + floor(3 * power(random(), 2))::int AS quantity
  FROM bought, generate_series(1, 1 + (fate * 1000)::int % 3)
) AS chosen;

INSERT INTO orders
WITH italians AS MATERIALIZED (
  SELECT id AS known, count(*) FILTER (WHERE country = 'Italy') OVER (ORDER BY id) AS there FROM customers
)
SELECT id, CASE
    WHEN first THEN known
    WHEN from_italy THEN (SELECT array_agg(id ORDER BY id) FROM customers WHERE country = 'Italy')[1 + floor(there * which)::int]
    ELSE 1 + floor(known * which)::int
  END,
  CASE WHEN way < 0.55 THEN 'Web shop' WHEN way < 0.8 THEN 'Phone app' WHEN way < 0.93 THEN 'Market' ELSE 'Phone call' END,
  CASE
    WHEN fate < 0.03 THEN 'cancelled'
    WHEN ordered_at > now() - interval '30 hours' THEN 'new'
    WHEN ordered_at > now() - interval '4 days' THEN 'shipped'
    WHEN fate > 0.96 THEN 'returned'
    ELSE 'delivered'
  END,
  sum, ordered_at
FROM bought JOIN italians USING (known) JOIN (
  SELECT order_id, sum(quantity * price) FROM lines JOIN products ON products.id = product_id GROUP BY order_id
) AS totals ON order_id = id;

INSERT INTO order_lines
SELECT order_id, product_id, quantity, price FROM lines JOIN products ON products.id = product_id;

CREATE INDEX ON orders (ordered_at);
CREATE INDEX ON orders (customer_id);
DROP TABLE placed, bought, lines;
ANALYZE;

-- Plotgres connects as this role, as docs/security.md recommends.
CREATE ROLE plotgres_reader LOGIN;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
RESET timezone;
