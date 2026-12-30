-- The sample shop of the demo. It is made in the browser each time the demo opens,
-- so it always ends now. Nobody can change it, so nothing of it has to be kept.
--
-- What can be found in it: since the beginning of last month, Italy orders more than twice as much as before. So Italy
-- grew the most last month, in any season. The first dashboard asks for it, and shop.test.ts checks it for many days.
SET timezone = 'UTC';
-- When last month began in the time zone of the connection, see shop.ts. It can be another month than in UTC.
SELECT set_config('shop.last_month', (date_trunc('month', now()) - interval '1 month')::text, false), set_config('shop.known_zone', 'UTC', false);
DO $$
BEGIN
  PERFORM set_config('timezone', coalesce(current_setting('shop.time_zone', true), 'UTC'), false);
  PERFORM set_config('shop.last_month', (date_trunc('month', now()) - interval '1 month')::text, false);
  PERFORM set_config('shop.known_zone', current_setting('timezone'), false);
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

-- 24 full months of orders and this one, so that a year can be compared with the one before: more over time, before the holidays and at weekends.
CREATE TEMP TABLE placed AS
WITH growth AS MATERIALIZED (
  SELECT current_setting('shop.last_month')::timestamptz AS begins
), days AS MATERIALIZED (
  SELECT day, 6 + 14 * greatest(540 - ago, 0) / 540.0
    * CASE WHEN extract(isodow FROM day) >= 6 THEN 1.35 ELSE 1 END
    * CASE extract(month FROM day) WHEN 12 THEN 1.5 WHEN 11 THEN 1.25 WHEN 7 THEN 0.8 WHEN 8 THEN 0.75 ELSE 1 END
    * (0.8 + 0.4 * random()) AS orders
  FROM generate_series(0, 770) AS ago, LATERAL (SELECT date_trunc('day', now()) - ago * interval '1 day' AS day) AS dates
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
WHERE ordered_at <= now() AND ordered_at >= (SELECT begins FROM growth) - interval '23 months';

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

-- What docs/chart-examples.md asks about besides orders. Nothing here is by chance, so that nothing above changes.
CREATE TABLE cities (
  name text PRIMARY KEY,
  country text NOT NULL,
  latitude numeric(6, 3) NOT NULL,
  longitude numeric(6, 3) NOT NULL
);
CREATE TABLE deliveries (
  order_id int PRIMARY KEY REFERENCES orders,
  carrier text NOT NULL,
  city text NOT NULL REFERENCES cities,
  sent_at timestamptz NOT NULL,
  promised_at timestamptz NOT NULL,
  arrived_at timestamptz,
  days numeric(4, 1)
);
CREATE TABLE stock (
  product_id int PRIMARY KEY REFERENCES products,
  on_hand int NOT NULL,
  restock_days int NOT NULL
);
CREATE TABLE targets (
  month date PRIMARY KEY,
  revenue numeric(10, 2) NOT NULL
);
CREATE TABLE web_visits (
  day date NOT NULL,
  device text NOT NULL,
  visits int NOT NULL,
  baskets int NOT NULL,
  checkouts int NOT NULL,
  payments int NOT NULL,
  PRIMARY KEY (day, device)
);
COMMENT ON TABLE deliveries IS 'The parcel of each order that was sent';
COMMENT ON COLUMN deliveries.arrived_at IS 'Empty while the parcel is on its way';
COMMENT ON COLUMN deliveries.days IS 'From sending to arriving';
COMMENT ON COLUMN stock.restock_days IS 'How long the supplier needs';
COMMENT ON TABLE web_visits IS 'Visits to the web shop on each day, and how far they got';

INSERT INTO cities VALUES
  ('Berlin', 'Germany', 52.520, 13.405), ('Hamburg', 'Germany', 53.551, 9.994), ('Munich', 'Germany', 48.137, 11.575), ('Cologne', 'Germany', 50.938, 6.960),
  ('Paris', 'France', 48.857, 2.352), ('Lyon', 'France', 45.764, 4.836), ('Bordeaux', 'France', 44.838, -0.579), ('Lille', 'France', 50.629, 3.057),
  ('Milan', 'Italy', 45.464, 9.190), ('Rome', 'Italy', 41.903, 12.496), ('Naples', 'Italy', 40.852, 14.268), ('Bari', 'Italy', 41.117, 16.872),
  ('Madrid', 'Spain', 40.417, -3.704), ('Barcelona', 'Spain', 41.387, 2.170), ('Seville', 'Spain', 37.389, -5.984), ('Valencia', 'Spain', 39.470, -0.376),
  ('Amsterdam', 'Netherlands', 52.368, 4.904), ('Rotterdam', 'Netherlands', 51.924, 4.478), ('Utrecht', 'Netherlands', 52.091, 5.122), ('Groningen', 'Netherlands', 53.219, 6.567),
  ('Vienna', 'Austria', 48.208, 16.374), ('Graz', 'Austria', 47.071, 15.440), ('Linz', 'Austria', 48.307, 14.286), ('Salzburg', 'Austria', 47.810, 13.055);

-- The days and months of what follows are those of the connection, as in the questions about them.
SELECT set_config('timezone', current_setting('shop.known_zone'), false);

-- Each order has numbers between 0 and 1 of its own, which look like chance. The largest city of a country has half of the customers.
-- What can be found: Quickbird is fast, but not always. Parcels to Spain and those before the holidays take longer, as in support.sql.
INSERT INTO deliveries
WITH numbers AS MATERIALIZED (
  SELECT orders.*, country, mod(id * 0.6180339887, 1) AS a, mod(id * 0.7548776662, 1) AS b, mod(id * 0.5698402910, 1) AS c,
    (ARRAY[1, 1, 1, 1, 2, 2, 3, 4])[1 + customer_id % 8] AS nth
  FROM orders JOIN (SELECT id AS customer_id, country FROM customers) AS customers USING (customer_id)
  WHERE status IN ('shipped', 'delivered', 'returned')
), sent AS (
  SELECT *, (ARRAY['Nordpost', 'Nordpost', 'Nordpost', 'Quickbird', 'Quickbird', 'Blue Parcel', 'Blue Parcel', 'Postino'])[1 + floor(8 * a)::int] AS carrier,
    ordered_at + interval '4 hours' + b * interval '24 hours' AS sent_at
  FROM numbers
), arriving AS (
  SELECT *, sent_at + interval '1 day' * CASE carrier
      WHEN 'Quickbird' THEN 0.5 + 0.9 * c + CASE WHEN b > 0.92 THEN 5 * c + 2 ELSE 0 END
      WHEN 'Nordpost' THEN 1.2 + 1.6 * c + CASE WHEN b > 0.97 THEN 3 ELSE 0 END
      WHEN 'Blue Parcel' THEN 1.6 + 2.6 * c * c + b
      ELSE 2.2 + 3.4 * c END
    * CASE WHEN country = 'Spain' THEN 1.6 ELSE 1 END * CASE WHEN extract(month FROM ordered_at) >= 11 THEN 1.3 ELSE 1 END AS arrived_at
  FROM sent
), arrived AS (
  -- An order that is four days old has arrived, see above.
  SELECT *, CASE WHEN status <> 'shipped' THEN least(arrived_at, now() - b * interval '6 hours') END AS here_at FROM arriving
)
SELECT id, carrier, cities.name, sent_at, date_trunc('day', ordered_at) + interval '6 days', here_at, round((extract(epoch FROM here_at - sent_at) / 86400)::numeric, 1)
FROM arrived JOIN (
  SELECT name, country, row_number() OVER (PARTITION BY country ORDER BY name IN ('Berlin', 'Paris', 'Milan', 'Madrid', 'Amsterdam', 'Vienna') DESC, name) AS nth FROM cities
) AS cities USING (country, nth);

-- For how many days the stock lasts is different for each product, and three run out before the supplier can deliver.
INSERT INTO stock
SELECT id, ceil(lasts * greatest(sold, 1) / 30.0)::int, restock
FROM products JOIN (VALUES (1, 24, 10), (2, 6, 10), (3, 48, 10), (4, 15, 10), (5, 31, 21), (6, 12, 21), (7, 66, 21), (8, 38, 21), (9, 53, 14), (10, 4, 28), (11, 80, 7), (12, 35, 28))
  AS chosen (product, lasts, restock) ON product = id
JOIN (SELECT product_id, sum(quantity) AS sold FROM order_lines JOIN orders ON orders.id = order_id WHERE ordered_at >= now() - interval '30 days' GROUP BY product_id)
  AS sales ON product_id = id;

-- Somebody planned these, so they are round and not always reached.
INSERT INTO targets
SELECT month::date, round(revenue * (0.9 + 0.05 * (extract(month FROM month)::int * 7 % 5)), -2)
FROM (SELECT date_trunc('month', ordered_at) AS month, sum(total) AS revenue FROM orders WHERE status <> 'cancelled' GROUP BY 1) AS months
WHERE month < date_trunc('month', now());

INSERT INTO web_visits
WITH paid AS (
  SELECT ordered_at::date AS day, count(*) AS payments FROM orders WHERE channel = 'Web shop' AND ordered_at >= date_trunc('month', now()) - interval '12 months' GROUP BY 1
), devices AS (
  -- The computers have what is left, so that the devices together have every payment.
  SELECT *, CASE device WHEN 'Computer' THEN payments - round(payments * 0.35)::int - round(payments * 0.1)::int ELSE round(payments * share)::int END AS bought
  FROM paid, (VALUES ('Phone', 0.35, 44), ('Computer', 0.55, 21), ('Tablet', 0.1, 30)) AS devices (device, share, visitors)
)
SELECT day, device, visits, greatest(bought, round(visits * 0.13)::int), greatest(bought, round(visits * 0.06)::int), bought
FROM devices, LATERAL (SELECT (visitors * (4 + bought + 3 * share * abs(sin(extract(doy FROM day)))))::int AS visits) AS counted;

CREATE INDEX ON orders (ordered_at);
CREATE INDEX ON orders (customer_id);
DROP TABLE placed, bought, lines;
ANALYZE;

-- Plotgres connects as this role, as docs/security.md recommends.
CREATE ROLE plotgres_reader LOGIN;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
RESET timezone;
