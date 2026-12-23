-- Adds the tables of the support to the shop. postgres_fdw would do this in an installation,
-- but PGlite does not have it. file_fdw reads a file instead, and /support/tickets is one
-- that the other database writes at the moment when it is read. See bridge.ts.
CREATE EXTENSION file_fdw;
CREATE SERVER support FOREIGN DATA WRAPPER file_fdw;
CREATE SCHEMA support;
CREATE FOREIGN TABLE support.tickets (
  id int NOT NULL,
  customer_id int NOT NULL,
  order_id int,
  topic text NOT NULL,
  status text NOT NULL,
  opened_at timestamptz NOT NULL,
  closed_at timestamptz,
  rating int
) SERVER support OPTIONS (filename '/support/tickets');
COMMENT ON FOREIGN TABLE support.tickets IS
  'From the database Support, which is asked each time. An installation uses postgres_fdw for it, and this demo file_fdw, because its PostgreSQL runs in the browser.';
ANALYZE support.tickets;
GRANT USAGE ON SCHEMA support TO plotgres_reader;
GRANT SELECT ON support.tickets TO plotgres_reader;
