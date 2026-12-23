-- The sample database: a fictional shop, from 1 July 2024 to 30 June 2026.
-- PostgreSQL runs this file once, when its container starts.
--
-- Every run must give the same data. Values come from pick(), which hashes the
-- row number, and dates count from a fixed day. Never use random() or now().
-- People, products and addresses are made up.

CREATE ROLE reader LOGIN PASSWORD 'reader-password';
CREATE ROLE writer LOGIN PASSWORD 'writer-password';
-- The metadata of Plotgres is in the same PostgreSQL.
REVOKE CONNECT ON DATABASE plotgres FROM PUBLIC;

CREATE DATABASE shop;
REVOKE ALL ON DATABASE shop FROM PUBLIC;
GRANT CONNECT ON DATABASE shop TO reader, writer;
ALTER DATABASE shop SET timezone = 'UTC';
\connect shop
COMMENT ON DATABASE shop IS 'Made-up data of a fictional shop';

REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE SCHEMA warehouse;
COMMENT ON SCHEMA warehouse IS 'Stock and returns';

-- A number from 0 to choices - 1 that looks random but depends only on the arguments.
CREATE FUNCTION pg_temp.pick(number bigint, purpose text, choices int) RETURNS int
  LANGUAGE sql IMMUTABLE
  RETURN ('x' || substr(md5(purpose || number::text), 1, 7))::bit(28)::int % choices;

-- When something happened, for a fraction from 0 to 1. The last days are twice as
-- busy as the first ones.
CREATE FUNCTION pg_temp.moment(fraction float8) RETURNS timestamptz
  LANGUAGE sql IMMUTABLE
  RETURN timestamptz '2024-07-01 00:00:00+00' + (sqrt(1 + 3 * fraction) - 1) * 730 * interval '1 day';

-- One of the customers who had signed up by then: they do so at a steady pace.
CREATE FUNCTION pg_temp.customer_at(moment timestamptz, number bigint, purpose text) RETURNS int
  LANGUAGE sql IMMUTABLE
  RETURN 1 + pg_temp.pick(number, purpose,
    1 + floor(extract(epoch FROM moment - timestamptz '2024-07-01 00:00:00+00') / 86400 * 2000 / 730)::int);

-- Tables

CREATE TYPE order_status AS ENUM ('pending', 'paid', 'shipped', 'delivered', 'returned', 'cancelled');

CREATE TABLE customers (
  id int PRIMARY KEY,
  name text NOT NULL,
  email text NOT NULL UNIQUE,
  country char(2) NOT NULL,
  birth_date date,
  referred_by int REFERENCES customers,
  interests text[] NOT NULL,
  preferences jsonb,
  newsletter boolean NOT NULL,
  created_at timestamptz NOT NULL
);
COMMENT ON TABLE customers IS 'People who have an account';
COMMENT ON COLUMN customers.country IS 'ISO 3166-1 alpha-2 code';
COMMENT ON COLUMN customers.referred_by IS 'The customer who invited this one';
COMMENT ON COLUMN customers.preferences IS 'Settings of the account. NULL if never changed';

CREATE TABLE products (
  id int PRIMARY KEY,
  sku text NOT NULL UNIQUE,
  name text NOT NULL,
  category text NOT NULL,
  price numeric(10, 2) NOT NULL CHECK (price > 0),
  colours text[],
  attributes jsonb NOT NULL,
  discontinued_on date
);
COMMENT ON TABLE products IS 'Everything the shop sells or has sold';
COMMENT ON COLUMN products.price IS 'Current price in euros (€), without tax';

CREATE TABLE orders (
  id int PRIMARY KEY,
  customer_id int NOT NULL REFERENCES customers,
  status order_status NOT NULL,
  ordered_at timestamptz NOT NULL,
  shipped_at timestamptz,
  discount_percent numeric(4, 1),
  note text
);
COMMENT ON TABLE orders IS 'One row per order. The products are in order_lines';
COMMENT ON COLUMN orders.note IS 'Free text from the customer';

CREATE TABLE order_lines (
  order_id int REFERENCES orders,
  line_number int,
  product_id int NOT NULL REFERENCES products,
  quantity int NOT NULL CHECK (quantity > 0),
  unit_price numeric(10, 2) NOT NULL,
  PRIMARY KEY (order_id, line_number)
);
COMMENT ON COLUMN order_lines.unit_price IS 'Price at the time of the order, in euros';

CREATE TABLE events (
  id int NOT NULL,
  session_id bigint NOT NULL,
  customer_id int,
  kind text NOT NULL,
  occurred_at timestamptz NOT NULL,
  duration_ms int,
  properties jsonb NOT NULL
);
COMMENT ON TABLE events IS 'What visitors do on the website. The large table';
COMMENT ON COLUMN events.session_id IS 'Too large for a JavaScript number';
COMMENT ON COLUMN events.customer_id IS 'NULL for visitors who are not signed in';

CREATE TABLE warehouse.stock (
  site text,
  product_id int REFERENCES products,
  quantity int NOT NULL,
  counted_on date,
  PRIMARY KEY (site, product_id)
);

CREATE TABLE warehouse.returns (
  id int PRIMARY KEY,
  order_id int NOT NULL,
  line_number int NOT NULL,
  reason text CHECK (reason IN ('Damaged', 'Wrong size', 'Changed my mind')),
  received_on date NOT NULL,
  FOREIGN KEY (order_id, line_number) REFERENCES order_lines
);
COMMENT ON TABLE warehouse.returns IS 'Order lines that were sent back';

CREATE TABLE "Kundenwünsche 2025" (
  "ID" int PRIMARY KEY,
  "Kunde" int NOT NULL REFERENCES customers,
  "order" int NOT NULL,
  "Größe (cm)" numeric(5, 1),
  "Is ""urgent""?" boolean NOT NULL,
  "希望日" date
);
COMMENT ON TABLE "Kundenwünsche 2025" IS 'Names that need quotes: capitals, spaces, reserved words, “ä” and 日本語';

CREATE TABLE salaries (
  employee text PRIMARY KEY,
  yearly_amount numeric(10, 2) NOT NULL
);
COMMENT ON TABLE salaries IS 'Neither reader nor writer may read this';

-- Data

INSERT INTO customers
SELECT
  id,
  (ARRAY['Avri', 'Bélu', 'Corvane', 'Dåmi', 'Elzo', 'Fenñi', 'Gryta', 'Høvi', 'Iłka', 'Jorvé'])[1 + pg_temp.pick(id, 'first', 10)]
    || ' '
    || (ARRAY['Quillmoor', 'Ostrawing', 'Väldrake', 'Threnby', 'Çorvask', 'Ombrefell', 'Zandrith', 'O''Wexley'])[1 + pg_temp.pick(id, 'last', 8)]
    || ' ' || id,
  'customer' || id || '@example.com',
  (ARRAY['DE', 'FR', 'IT', 'ES', 'NL', 'SE', 'JP'])[1 + greatest(pg_temp.pick(id, 'country', 12) - 5, 0)],
  CASE WHEN pg_temp.pick(id, 'has birth date', 3) > 0 THEN date '1950-01-01' + pg_temp.pick(id, 'birth date', 20000) END,
  CASE WHEN id > 10 AND pg_temp.pick(id, 'referred', 4) = 0 THEN 1 + pg_temp.pick(id, 'referrer', id - 1) END,
  (ARRAY['garden', 'kitchen', 'office', 'travel'])[1:pg_temp.pick(id, 'interests', 5)],
  CASE WHEN pg_temp.pick(id, 'preferences', 4) > 0 THEN jsonb_build_object(
    'language', (ARRAY['en', 'de', 'fr'])[1 + pg_temp.pick(id, 'language', 3)],
    'contact', jsonb_build_object('email', pg_temp.pick(id, 'by email', 2) = 0, 'phone', NULL)
  ) END,
  pg_temp.pick(id, 'newsletter', 5) < 2,
  timestamptz '2024-07-01 00:00:00+00' + (id - 1) * interval '730 days' / 2000
FROM generate_series(1, 2000) AS id;

INSERT INTO products
SELECT
  id,
  'SKU-' || lpad(id::text, 4, '0'),
  (ARRAY['Oak', 'Steel', 'Linen', 'Clay', 'Cork'])[1 + (id - 1) % 5] || ' '
    || (ARRAY['bowl', 'lamp', 'crate', 'stool', 'crêpe pan', 'planter', 'notebook', 'flask'])[1 + (id - 1) / 5 % 8]
    || ' No. ' || id,
  (ARRAY['Kitchen', 'Lighting', 'Storage', 'Furniture', 'Kitchen', 'Garden', 'Office', 'Travel'])[1 + (id - 1) / 5 % 8],
  5 + pg_temp.pick(id, 'price', 19500) / 100.0,
  CASE WHEN id % 7 > 0 THEN (ARRAY['green', 'white', 'black'])[1:1 + pg_temp.pick(id, 'colours', 3)] END,
  jsonb_build_object(
    'weight_g', 100 + pg_temp.pick(id, 'weight', 4900),
    'size', jsonb_build_object('width', 5 + pg_temp.pick(id, 'width', 90), 'height', 5 + pg_temp.pick(id, 'height', 90)),
    'labels', CASE WHEN id % 3 = 0 THEN '["new", "handmade"]'::jsonb ELSE '[]'::jsonb END
  ),
  CASE WHEN id % 20 = 0 THEN date '2025-01-01' + pg_temp.pick(id, 'discontinued', 500) END
FROM generate_series(1, 200) AS id;

INSERT INTO orders
SELECT
  id,
  pg_temp.customer_at(ordered_at, id, 'order customer'),
  status,
  ordered_at,
  CASE WHEN status IN ('shipped', 'delivered', 'returned')
    THEN ordered_at + (6 + pg_temp.pick(id, 'shipping', 60)) * interval '1 hour' END,
  CASE WHEN pg_temp.pick(id, 'has discount', 5) = 0 THEN 5 * (1 + pg_temp.pick(id, 'discount', 4)) END,
  -- The last two must be shown and exported as plain text.
  CASE id % 500
    WHEN 0 THEN 'Please leave it at the door.'
    WHEN 1 THEN E'Two lines,\nand a "quote" 🎁'
    WHEN 2 THEN '=1+1'
    WHEN 3 THEN '<b>Not bold</b>'
  END
FROM generate_series(1, 20000) AS id
CROSS JOIN LATERAL (SELECT pg_temp.moment((id - 1) / 20000.0)) AS a (ordered_at)
CROSS JOIN LATERAL (SELECT (CASE
  WHEN pg_temp.pick(id, 'status', 100) < 5 THEN 'cancelled'
  WHEN ordered_at >= timestamptz '2026-06-29 00:00:00+00' THEN 'pending'
  WHEN ordered_at >= timestamptz '2026-06-27 00:00:00+00' THEN 'paid'
  WHEN ordered_at >= timestamptz '2026-06-20 00:00:00+00' THEN 'shipped'
  WHEN pg_temp.pick(id, 'status', 100) < 10 THEN 'returned'
  ELSE 'delivered'
END)::order_status) AS b (status);

INSERT INTO order_lines
SELECT
  o.id,
  line,
  p.id,
  1 + pg_temp.pick(o.id * 10 + line, 'quantity', 3),
  -- Prices rose once.
  CASE WHEN o.ordered_at < timestamptz '2025-07-01 00:00:00+00' THEN round(p.price * 0.9, 2) ELSE p.price END
FROM orders AS o
CROSS JOIN LATERAL generate_series(1, 1 + pg_temp.pick(o.id, 'lines', 4)) AS line
-- The lower of two numbers, so that some products are more popular.
JOIN products AS p ON p.id = 1 + least(
  pg_temp.pick(o.id * 10 + line, 'product', 200), pg_temp.pick(o.id * 10 + line, 'other product', 200));

INSERT INTO events
SELECT
  id,
  9007199254740993 + id / 8,
  CASE WHEN pg_temp.pick(id / 8, 'signed in', 5) > 1 THEN pg_temp.customer_at(started_at, id / 8, 'event customer') END,
  kind,
  occurred_at,
  CASE WHEN kind = 'page_view' THEN 200 + pg_temp.pick(id, 'duration', 60000) END,
  CASE kind
    WHEN 'search' THEN jsonb_build_object('query', (ARRAY['lamp', 'oak bowl', 'crêpe', 'gift'])[1 + id % 4], 'results', id % 30)
    ELSE jsonb_build_object('path', '/products/' || 1 + id % 200, 'device', (ARRAY['phone', 'desktop', 'tablet'])[1 + id % 3])
  END
FROM generate_series(1, 500000) AS id
CROSS JOIN LATERAL (SELECT
  pg_temp.moment((id - 1) / 500000.0),
  (ARRAY['page_view', 'page_view', 'page_view', 'page_view', 'page_view', 'page_view', 'search', 'search', 'add_to_cart', 'checkout'])
    [1 + pg_temp.pick(id, 'kind', 10)]
) AS e (occurred_at, kind)
-- The time of the first event of the session, so that all its events have the same customer.
CROSS JOIN LATERAL (SELECT pg_temp.moment((greatest(id / 8 * 8, 1) - 1) / 500000.0)) AS s (started_at);
-- Faster after loading.
ALTER TABLE events ADD PRIMARY KEY (id), ADD FOREIGN KEY (customer_id) REFERENCES customers;
CREATE INDEX ON events (occurred_at);

INSERT INTO warehouse.stock
SELECT site, id, pg_temp.pick(id, site, 250), CASE WHEN id % 9 > 0 THEN date '2026-06-01' + id % 30 END
FROM products CROSS JOIN unnest(ARRAY['North', 'South']) AS site;

INSERT INTO warehouse.returns
SELECT
  row_number() OVER (ORDER BY id),
  id,
  1,
  (ARRAY['Damaged', 'Wrong size', 'Changed my mind', NULL])[1 + pg_temp.pick(id, 'reason', 4)],
  shipped_at::date + 3 + pg_temp.pick(id, 'return', 5)
FROM orders WHERE status = 'returned';

INSERT INTO "Kundenwünsche 2025"
SELECT
  id,
  1 + pg_temp.pick(id, 'wish customer', 2000),
  id,
  CASE WHEN id % 4 > 0 THEN 10 + pg_temp.pick(id, 'wish size', 1500) / 10.0 END,
  id % 10 = 0,
  CASE WHEN id % 5 > 0 THEN date '2025-01-01' + pg_temp.pick(id, 'wish date', 365) END
FROM generate_series(1, 100) AS id;

INSERT INTO salaries SELECT 'Employee ' || id, 30000 + 1000 * id FROM generate_series(1, 10) AS id;

CREATE MATERIALIZED VIEW monthly_sales AS
SELECT
  date_trunc('month', o.ordered_at)::date AS month,
  p.category,
  count(DISTINCT o.id) AS orders,
  sum(l.quantity) AS units,
  sum(round(l.quantity * l.unit_price * (1 - coalesce(o.discount_percent, 0) / 100), 2)) AS revenue
FROM orders AS o
JOIN order_lines AS l ON l.order_id = o.id
JOIN products AS p ON p.id = l.product_id
WHERE o.status <> 'cancelled'
GROUP BY 1, 2
ORDER BY 1, 2;
COMMENT ON MATERIALIZED VIEW monthly_sales IS 'Revenue in euros per month and category, without cancelled orders';

-- Permissions

GRANT USAGE ON SCHEMA public, warehouse TO reader, writer;
GRANT SELECT ON ALL TABLES IN SCHEMA public, warehouse TO reader, writer;
GRANT INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public, warehouse TO writer;
REVOKE ALL ON salaries FROM reader, writer;

-- Also sets the statistics, so that query plans do not depend on autovacuum.
VACUUM (ANALYZE);
