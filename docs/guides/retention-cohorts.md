# Calculate retention (cohorts) in PostgreSQL

<!--
title: Retention and cohort analysis in PostgreSQL with SQL
description: Build a retention table in PostgreSQL step by step, with sample data to try: cohorts by first month, the percentage who came back, and common mistakes.
-->

A retention table shows how many new customers come back. Customers who first bought in the same month form a **cohort**. For each month after that, the table counts how many of them bought again, including those who skipped a month in between.

You need a table with a customer ID and a timestamp. The same query works for sign-ins or any other event.

## Sample data

This creates a table with 1,000 customers who bought something in the last six complete months. Run it in a test database:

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

If you create the sample data in December 2026, the first rows are:

| cohort | months_later | customers | percent |
|---|---:|---:|---:|
| 2026-06-01 | 0 | 181 | 100.0 |
| 2026-06-01 | 1 | 69 | 38.1 |
| 2026-06-01 | 2 | 54 | 29.8 |

Of the 181 customers who made their first purchase in June, 69 (38.1%) bought again in July.

1. `months` removes duplicates, so a customer who buys five times in a month counts once.
2. `cohorts` finds the month of each customer's first purchase.
3. `counted` counts how many customers of each cohort bought something in each month. `age` returns years and months, so the query multiplies the years by 12 and adds the months to get `months_later`.
4. The final `SELECT` divides each count by the size of the cohort, which is its count in month 0.

## One row for each cohort

Retention is usually shown as a triangle: one row per cohort, and one column for each month since the first purchase. Newer cohorts have fewer months to show. Save the query above as a view, with `CREATE VIEW retention AS …`, and pivot it:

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

Read across a row to follow one cohort over time. Read down a column to see whether newer customers come back more often. Here they do: 38.1% of the June cohort bought again in the following month, compared with 50.5% of the October cohort.

## Common mistakes

- Filtering by date too early. With `WHERE purchased_at >= '2026-09-01'` inside `months`, older customers look new because their first purchase is cut off. Filter by `cohort` in the final `SELECT` instead.
- Comparing the current month with complete ones. Its numbers are still growing, so mark it or leave it out. To leave it out, add `WHERE purchased_at < date_trunc('month', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'` inside `months`, with the same time zone as for the cohorts.
- Depending on the time zone of the session. `date_trunc` uses it for a `timestamptz`, so two people can get different months. The query avoids this with `AT TIME ZONE 'UTC'`. Replace `UTC` with the time zone of your business.
- Confusing zero with missing data. If nobody in a cohort came back in a month, the query returns no row, and the cell in the triangle is empty. Months that haven't started yet look the same. To tell them apart, generate a row for every cohort and month so far, for example with `generate_series`, and join the counts with a `LEFT JOIN`.
- Averaging the percentages. That gives a cohort of 10 people the same weight as one of 1,000. For each column, add up the customers who came back and divide by the total size of all cohorts that are old enough, including those where nobody came back.

## Weekly cohorts

In `months`, use `date_trunc('week', …)` and name the column `week`. In the rest of the query, use this column instead of `month`, and calculate the number of weeks with `(week::date - cohort::date) / 7` instead of `age`. Weeks begin on Monday.

## Large tables

The query reads the whole table, because a customer's first purchase can be years ago. With an index on both columns, PostgreSQL can read the index instead of the table:

```sql
CREATE INDEX CONCURRENTLY ON purchases (customer_id, purchased_at);
```

If that is still too slow, store the rows of `months` in a materialized view and refresh it every night.

## Without writing the SQL

[Plotgres](../who-it-is-for.md) is a small, self-hosted analytics tool for PostgreSQL. In its visual query builder, choose the `purchases` table and press **Show cohorts**. Then set **Who** to `customer_id` and **When they came** to `purchased_at`:

![Retention in Plotgres. On the left, the purchases table is selected, with customer_id as Who and purchased_at as When they came. On the right, a table has a row for each first month and the percentage of people who came back in each month after it.](../images/retention.webp)

Numbers for a month that isn't over yet are pale. 0% means that nobody came back, and an empty cell is a month that hasn't started. The average is weighted by the size of each cohort and leaves out the pale numbers.

You can add the result to a dashboard. With SQL access, **Continue in SQL** opens the query as a new question that you can edit. [Retention in the query builder](../daily-use.md#retention-cohorts) explains how to read the table and what counts as the first time.
