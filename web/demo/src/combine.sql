-- Adds the table of the support to the shop. An installation would use postgres_fdw, which
-- PGlite does not have. file_fdw reads a file instead, and /support/tickets is one that the
-- other database writes at the moment when it is read. See bridge.ts.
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
  'In the database Support, which is asked at each query. The demo does it with file_fdw, because its PostgreSQL runs in the browser. An installation uses postgres_fdw.';
COMMENT ON COLUMN support.tickets.customer_id IS 'The customer in the database Shop';
COMMENT ON COLUMN support.tickets.order_id IS 'The order in the database Shop, if it is about one';
COMMENT ON COLUMN support.tickets.topic IS 'Late delivery, Damaged, Return or Question';
COMMENT ON COLUMN support.tickets.status IS 'open or closed';
COMMENT ON COLUMN support.tickets.rating IS 'From 1 to 5, by the customer, if they gave one';
ANALYZE support.tickets;
GRANT USAGE ON SCHEMA support TO plotgres_reader;
GRANT SELECT ON support.tickets TO plotgres_reader;
