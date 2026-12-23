-- The second database of the demo: the support of the shop. It runs after shop.sql, on a
-- PostgreSQL server of its own. While it is made, /shop/orders is an answer of the shop, so
-- that the tickets are about customers and orders that exist. See support.ts.
--
-- What can be found in it: the glass teapot often arrives damaged, parcels to Spain and those
-- before the holidays are often late, and who is not happy with an answer rarely orders again.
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
COMMENT ON COLUMN tickets.customer_id IS 'The customer in the database Shop';
COMMENT ON COLUMN tickets.order_id IS 'The order in the database Shop, if it is about one';
COMMENT ON COLUMN tickets.topic IS 'Late delivery, Damaged, Return or Question';
COMMENT ON COLUMN tickets.status IS 'open or closed';
COMMENT ON COLUMN tickets.rating IS 'From 1 to 5, by the customer, if they gave one';

CREATE TEMP TABLE orders (
  id int, customer_id int, status text, ordered_at timestamptz, country text, has_teapot boolean, next_order_at timestamptz
);
COPY orders FROM '/shop/orders';

INSERT INTO tickets
WITH chances AS MATERIALIZED (
  SELECT *,
    CASE WHEN country = 'Spain' THEN 0.17 ELSE 0.02 END * CASE WHEN extract(month FROM ordered_at) >= 11 THEN 2 ELSE 1 END AS late,
    CASE WHEN has_teapot THEN 0.2 ELSE 0.01 END AS damaged,
    coalesce(next_order_at < ordered_at + interval '100 days', false) AS comes_back,
    random() AS fate, random() AS wait, random() AS work, random() AS mood, random() AS answers
  FROM orders WHERE status <> 'cancelled'
), asked AS (
  SELECT *, CASE
    WHEN status = 'returned' THEN 'Return'
    WHEN fate < late THEN 'Late delivery'
    WHEN fate < late + damaged THEN 'Damaged'
    WHEN fate > 0.98 THEN 'Question'
  END AS topic
  FROM chances
), times AS (
  SELECT *, date_trunc('second', ordered_at + CASE topic
    WHEN 'Late delivery' THEN interval '6 days' + wait * interval '5 days'
    WHEN 'Damaged' THEN interval '4 days' + wait * interval '3 days'
    WHEN 'Return' THEN interval '4 days' + wait * interval '4 days'
    ELSE wait * interval '2 days'
  END) AS opened_at
  FROM asked WHERE topic IS NOT NULL
), answered AS (
  SELECT *, date_trunc('second', opened_at + interval '1 hour'
    + power(work, 2) * CASE topic WHEN 'Late delivery' THEN interval '14 days' WHEN 'Damaged' THEN interval '9 days' ELSE interval '5 days' END) AS closed_at
  FROM times WHERE opened_at <= now()
)
SELECT row_number() OVER (ORDER BY opened_at, id), customer_id, CASE WHEN topic <> 'Question' THEN id END, topic,
  CASE WHEN closed_at <= now() THEN 'closed' ELSE 'open' END, opened_at,
  CASE WHEN closed_at <= now() THEN closed_at END,
  CASE WHEN closed_at <= now() AND answers < 0.75 THEN greatest(1, least(5, round(
    CASE topic WHEN 'Late delivery' THEN 2.7 WHEN 'Damaged' THEN 3 ELSE 4.1 END
    + CASE WHEN comes_back THEN 0.8 ELSE -0.8 END + 4.6 * (mood - 0.5))))::int END
FROM answered;

DROP TABLE orders;
ANALYZE;
CREATE ROLE support_reader LOGIN;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO support_reader;
RESET timezone;
