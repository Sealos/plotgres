# Row-level security for dashboards in PostgreSQL

<!--
title: PostgreSQL row-level security for dashboards, with SQL
description: Let each person see only their own rows on a dashboard: policies in PostgreSQL that you can try, how the database learns who asks, and where they do not help.
-->

One dashboard for everyone, and each person sees only their own rows. PostgreSQL can do that itself with **row-level security**: a policy on the table decides which rows a query gets, whatever the query says.

The difficult part is not the policy. A dashboard tool usually signs in to the database with one user for all people, so the database has to be told who is asking. This page shows both parts, and where they do not help.

## A policy to try

Run this in a database for tests, as a superuser, or as its owner if that role has `CREATEROLE`:

```sql
CREATE TABLE sales (id int PRIMARY KEY, seller text NOT NULL, country text NOT NULL, total numeric NOT NULL);
INSERT INTO sales VALUES
  (1, 'ada@example.com', 'Italy', 120),
  (2, 'ada@example.com', 'France', 80),
  (3, 'bo@example.com', 'Spain', 200);

-- The user with which the dashboards sign in.
CREATE ROLE dashboard LOGIN PASSWORD 'change-me';
GRANT SELECT ON sales TO dashboard;

ALTER TABLE sales ENABLE ROW LEVEL SECURITY;
CREATE POLICY own_sales ON sales FOR SELECT TO dashboard
  USING (seller = (SELECT current_setting('app.user', true)));
```

`app.user` is a setting with a name of our own. The program that asks sets it before each query, and the policy compares it with the column. With `true`, a setting that is missing gives null and not an error, so nobody means no rows.

Sign in as `dashboard`, and try it:

```sql
SELECT count(*) FROM sales; -- 0: nobody asks

BEGIN;
SELECT set_config('app.user', 'ada@example.com', true);
SELECT * FROM sales;        -- the two rows of ada@example.com
COMMIT;

SELECT count(*) FROM sales; -- 0 again
```

The last argument of `set_config` makes the setting end with the transaction. That matters with a pool of connections: otherwise the next person gets the connection with the name of the one before.

The `SELECT` around `current_setting` lets PostgreSQL read it once for each query, and not once for each row.

## People who may see everything

Several policies on a table are joined with "or". So a second one can add rows for some people. Sign in as the owner of `sales` again to make it:

```sql
CREATE TABLE managers (email text PRIMARY KEY);
GRANT SELECT ON managers TO dashboard;

CREATE POLICY managers_see_all ON sales FOR SELECT TO dashboard
  USING (EXISTS (SELECT FROM managers WHERE email = current_setting('app.user', true)));
```

## Where policies do not help

- **Whoever writes SQL can set the name.** `SELECT set_config('app.user', 'bo@example.com', false)` is allowed for everyone. A setting like this protects dashboards whose SQL other people wrote. It does not protect against someone who can type a query of their own.
- **The owner of the table sees everything**, and so do superusers and roles with `BYPASSRLS`. Never let dashboards sign in as the owner. `ALTER TABLE … FORCE ROW LEVEL SECURITY` holds for the owner too, but not for superusers.
- **Views read with the rights of their owner.** So a view on `sales` shows all rows to everyone who may read the view. From PostgreSQL 15 on, make it with `WITH (security_invoker = true)`. PostgreSQL 14 has no such option.
- **Materialized views have no policies.** They keep what their owner saw when they were filled.
- **Totals can tell something.** "My share of all sales" needs a total over rows that the person may not see. Give it to them on purpose, in a view with only the total.
- **Speed.** The policy becomes a condition of every query on the table. Put an index on its column.

This shows which tables have policies, and whether they hold for the owner:

```sql
SELECT c.oid::regclass AS table_name, c.relrowsecurity AS enabled, c.relforcerowsecurity AS also_for_owner,
  (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid) AS policies
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname = 'public'
ORDER BY 1;
```

A table with policies that is not enabled shows everything. One that is enabled and has no policies shows nothing.

The documentation of PostgreSQL has [all rules for policies](https://www.postgresql.org/docs/current/ddl-rowsecurity.html).

## With Plotgres

[Plotgres](../who-it-is-for.md) is a small analytics tool for PostgreSQL that you run yourself. It can tell your database who runs a query, so that your policies decide which rows each person sees.

1. Connect the database with a role that can only read and does not own the tables. In the settings of the connection, turn on **Tell the database who runs a query**.
2. Read the email of the person in your policy, with `current_setting('plotgres.user', true)`.
3. As an administrator, open a user and press **See as this user**. You see the dashboards with the rows of that person.

People who write their own SQL could still set the name themselves. For that, choose **Let the database check it**: Plotgres signs the email, and a function in your database checks the signature. [The steps, and what this does not cover](../security.md#let-the-database-check-it).

There is a price. Such a connection has no schedules, alerts, reports, public links or signed embedding, because nobody is there to ask for. [A second connection](../security.md#two-connections-for-row-level-security-and-automation) is for those.

If the people are your customers, and see the dashboard in your own application, you need no policies: [your server signs who the customer is](embed-customer-dashboards.md).
