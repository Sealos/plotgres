-- The database that the examples ask. Its orders end today, so that relative dates find some.
CREATE DATABASE redash;
CREATE DATABASE shop;
CREATE ROLE reader LOGIN PASSWORD 'reader';
\c shop
CREATE TABLE customers (id int PRIMARY KEY, name text NOT NULL, country text NOT NULL, created_at timestamptz NOT NULL);
CREATE TABLE orders (id int PRIMARY KEY, customer_id int REFERENCES customers, status text NOT NULL, total numeric(10, 2) NOT NULL, created_at timestamptz NOT NULL, shipped_on date);
INSERT INTO customers
SELECT i, 'Customer ' || i, (ARRAY['Italy', 'France', 'Sweden'])[1 + i % 3], '2026-01-01'::timestamptz + i * interval '1 day' FROM generate_series(1, 60) i;
INSERT INTO orders
SELECT i, 1 + i % 60, (ARRAY['paid', 'open', 'refunded'])[1 + i % 3], (i * 7) % 200 + 0.5, now() - i * interval '15 hours', current_date - i / 2 FROM generate_series(1, 500) i;
GRANT USAGE ON SCHEMA public TO reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO reader;
ANALYZE;
