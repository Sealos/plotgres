# Calculate retention (cohorts) in PostgreSQL

<!--
title: Retention and cohort analysis in PostgreSQL with SQL
description: The SQL for a retention table in PostgreSQL, step by step, with sample data to try it: first month, months later, percent, and the usual mistakes.
-->

Do new customers come back? A retention table answers that. It puts everyone who bought for the first time in the same month into one group, a **cohort**, and counts how many of them bought again one month later, two months later, and so on.

You need one table with two columns: who, and when. Purchases, sign-ins and events all work.

## Data to try it

This makes a table with 1,000 customers over the last six complete months. Use a database for tests:

```sql
CREATE TABLE purchases (
  customer_id int NOT NULL,
  purchased_at timestamptz NOT NULL
);

INSERT INTO purchases
SELECT customer, date_trunc('month', now())
  + make_interval(months => joined + later - 6, days => 1 + customer * 5 % 26)
FROM generate_series(1, 1000) AS customer,
  LATERAL (SELECT customer % 11 % 6 AS joined) AS start,
  generate_series(0, 5) AS later
WHERE joined + later < 6
  AND (later = 0 OR (customer * 37 + later * 53) % 101 < 42 + joined * 3 - later * 5);
```

## The query

```sql
WITH months AS (
  -- Each customer once for each month in which they bought something.
  SELECT DISTINCT customer_id,
    date_trunc('month', purchased_at AT TIME ZONE 'UTC') AS month
  FROM purchases
), cohorts AS (
  -- The first of these months decides the cohort.
  SELECT customer_id, min(month) AS cohort
  FROM months
  GROUP BY customer_id
), counted AS (
  SELECT cohort, count(*) AS customers,
    (extract(year FROM age(month, cohort)) * 12
      + extract(month FROM age(month, cohort)))::int AS months_later
  FROM months JOIN cohorts USING (customer_id)
  GROUP BY cohort, month
)
SELECT cohort::date, months_later, customers,
  round(100.0 * customers / max(customers) FILTER (WHERE months_later = 0)
    OVER (PARTITION BY cohort), 1) AS percent
FROM counted
ORDER BY cohort, months_later;
```

The result starts like this. Your months depend on when you run it:

| cohort | months_later | customers | percent |
|---|---:|---:|---:|
| 2026-06-01 | 0 | 181 | 100.0 |
| 2026-06-01 | 1 | 69 | 38.1 |
| 2026-06-01 | 2 | 54 | 29.8 |

181 customers bought for the first time in June, and 69 of them bought again in July.

1. `months` removes repeated purchases, so that someone who buys five times in a month counts once.
2. `cohorts` finds the first month of each customer.
3. `counted` counts the customers of a cohort in each month. `age` gives the distance between two months, in years and months.
4. The last step divides by the size of the cohort, which is its number in month 0.

## One row for each cohort

People read retention as a triangle. Give the result above a name, for example with `CREATE VIEW retention AS …`, and turn the months into columns:

```sql
SELECT cohort,
  max(customers) FILTER (WHERE months_later = 0) AS customers,
  max(percent) FILTER (WHERE months_later = 1) AS "1",
  max(percent) FILTER (WHERE months_later = 2) AS "2",
  max(percent) FILTER (WHERE months_later = 3) AS "3",
  max(percent) FILTER (WHERE months_later = 4) AS "4",
  max(percent) FILTER (WHERE months_later = 5) AS "5"
FROM retention
GROUP BY cohort
ORDER BY cohort;
```

| cohort | customers | 1 | 2 | 3 | 4 | 5 |
|---|---:|---:|---:|---:|---:|---:|
| 2026-06-01 | 181 | 38.1 | 29.8 | 29.8 | 17.7 | 18.8 |
| 2026-07-01 | 182 | 42.3 | 33.5 | 30.8 | 25.8 | |
| 2026-08-01 | 182 | 37.9 | 41.8 | 28.6 | | |
| 2026-09-01 | 182 | 47.8 | 36.8 | | | |
| 2026-10-01 | 182 | 50.5 | | | | |
| 2026-11-01 | 91 | | | | | |

- **Read a row to the right** to see what became of one cohort.
- **Read a column downwards** to see whether newer customers come back more often. Here they do: after one month it was 38.1% for the first cohort, and 50.5% for that of October.

## What often goes wrong

- **Filtering by date too early.** `WHERE purchased_at >= '2026-09-01'` inside `months` makes old customers look new, because their first purchase is cut off. Filter the cohorts in the last step.
- **The current month.** It is not over, so its numbers are too low. Mark it, or leave it out, with the same time zone as in the cohorts: `WHERE purchased_at < date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`.
- **The time zone.** `date_trunc` uses the time zone of the session. `AT TIME ZONE` with the zone of your business makes the result the same for everyone.
- **Missing or zero.** If nobody in a cohort came back in a month, the query returns no row for it. In the triangle, that looks like a month that has not started yet.
- **The average of the percentages.** A cohort of 10 people then counts as much as one of 1,000. Divide the sum of the customers who came back by the sum of the sizes of their cohorts.
- **Weeks:** `date_trunc('week', …)` works the same, but the distance is `(week::date - cohort::date) / 7`.

The query reads the whole table, because a first purchase can be long ago. An index with both columns lets PostgreSQL read only the index:

```sql
CREATE INDEX CONCURRENTLY ON purchases (customer_id, purchased_at);
```

On a very large table, keep the rows of `months` in a materialized view, and refresh it every night.

## Without writing the SQL

[Plotgres](../who-it-is-for.md) is a small analytics tool for PostgreSQL that you run yourself. In its visual query builder, choose the table, press **Show cohorts**, and pick the columns for the customer and the date. This is the same table as above:

![Retention in Plotgres. On the left, the table purchases, the column for who and the column for when are chosen. On the right, a table has a row for each first month and the percent of people who came back in each month after it.](../images/retention.webp)

It marks the month that is not over, shows the difference between zero and a month that has not started, and calculates the average by people. The result can go on a dashboard, and **Continue in SQL** shows the query behind it. [How to read it, and what counts as the first time](../daily-use.md#retention-cohorts).
