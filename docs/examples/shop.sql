-- The example of docs/getting-started.md: a small shop with invented orders, and a role that can only read it.
-- For psql, as somebody who may create databases and roles.

-- Without this, psql would go on after an error: if there is a database shop already, in that one.
\set ON_ERROR_STOP on
-- Before anything is made, so that no half of it stays.
DO $$
BEGIN
  IF EXISTS (SELECT FROM pg_database WHERE datname = 'shop') THEN
    RAISE EXCEPTION 'There is a database shop already, so nothing was changed. If it is from this example, remove it first. If not, write another name in this file.';
  END IF;
  IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'plotgres_reader') THEN
    RAISE EXCEPTION 'There is a role plotgres_reader already, so nothing was changed. If it is from this example, remove it first with DROP ROLE plotgres_reader. If not, write another name in this file.';
  END IF;
END $$;
CREATE DATABASE shop;
\connect shop
CREATE TABLE products (
  id int PRIMARY KEY, name text NOT NULL, category text NOT NULL, price numeric(8, 2) NOT NULL
);
CREATE TABLE orders (
  id int PRIMARY KEY, product_id int NOT NULL REFERENCES products,
  country text NOT NULL, quantity int NOT NULL, ordered_at timestamptz NOT NULL
);
INSERT INTO products VALUES
  (1, 'House blend', 'Coffee', 9.50), (2, 'Green tea', 'Tea', 7.20), (3, 'Dark roast', 'Coffee', 11.00),
  (4, 'Two mugs', 'Accessories', 24.00), (5, 'Black tea', 'Tea', 6.80), (6, 'Hand grinder', 'Accessories', 48.00);
INSERT INTO orders
SELECT n, 1 + floor(6 * power(n * 7 % 101 / 101.0, 1.5 - n / 25000.0)), (ARRAY['Italy', 'France', 'Spain', 'Germany', 'Austria'])[1 + n * 5 % 13 % 8 % 5], 1 + n * 3 % 7 % 4,
  timestamptz '2025-01-01 08:00+00' + interval '540 days' * (power(n / 20000.0, 0.8) + 0.012 * sin(n / 800.0))
FROM generate_series(1, 20000) AS n;
ANALYZE;

CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
-- PostgreSQL lets everybody make temporary tables, and before version 15 also tables in public.
REVOKE TEMPORARY ON DATABASE shop FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
