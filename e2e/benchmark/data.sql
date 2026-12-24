-- A shop with 1,000,000 orders in three years, or with fewer in a trial. Every value comes from a hash of its number and a seed, so the data is
-- the same on every machine. The benchmark prints a checksum of it.
CREATE EXTENSION pg_stat_statements;
CREATE FUNCTION pick(n bigint, seed bigint, choices bigint) RETURNS bigint LANGUAGE sql IMMUTABLE PARALLEL SAFE
  AS $$ SELECT (hashint8extended(n, seed) & 9223372036854775807) % choices $$;

CREATE TABLE customers (id integer PRIMARY KEY, name text NOT NULL, country text NOT NULL);
INSERT INTO customers SELECT n, 'Customer ' || n, (ARRAY['Austria', 'Denmark', 'Finland', 'France', 'Germany', 'Italy', 'Norway', 'Poland', 'Spain', 'Sweden'])[1 + pick(n, 20, 10)]
  FROM generate_series(1, 10000) n;

CREATE TABLE products (id integer PRIMARY KEY, name text NOT NULL, category text NOT NULL);
INSERT INTO products SELECT n, 'Product ' || n, (ARRAY['Books', 'Garden', 'Kitchen', 'Music', 'Office', 'Toys'])[1 + pick(n, 21, 6)] FROM generate_series(1, 500) n;

CREATE TABLE orders (id bigint PRIMARY KEY, customer_id integer NOT NULL, product_id integer NOT NULL, status text NOT NULL, quantity integer NOT NULL, total numeric(10, 2) NOT NULL, created_at timestamp NOT NULL);
INSERT INTO orders SELECT n, 1 + pick(n, 22, 10000), 1 + pick(n, 23, 500), (ARRAY['paid', 'paid', 'paid', 'open', 'returned'])[1 + pick(n, 24, 5)], 1 + pick(n, 25, 5),
    (100 + pick(n, 26, 50000)) / 100.0, timestamp '2023-01-01' + (n::double precision / :orders) * interval '94600000 seconds'
  FROM generate_series(1, :orders) n;
CREATE INDEX ON orders (created_at);
CREATE INDEX ON orders (customer_id);

CREATE ROLE reader LOGIN PASSWORD 'reader';
GRANT pg_read_all_data TO reader;
VACUUM (ANALYZE, FREEZE);
