# Row-level security for dashboards in PostgreSQL

<!--
title: PostgreSQL row-level security for dashboards, with SQL
description: Show each person only their own rows on a shared dashboard: example policies, how to pass the current user to PostgreSQL, and what policies can't protect.
-->

With **row-level security** in PostgreSQL, everyone can use the same dashboard and see only their own rows. You put a policy on the table, and PostgreSQL applies it to every query, however the query is written.

Most dashboard tools connect as one database user for everyone, so you also have to tell PostgreSQL which person is running the query.

## A policy to try

Run this in a test database, either as a superuser or as the owner of the database if that role has `CREATEROLE`:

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

`app.user` is a name made up for this example. Your application sets it before each query, and the policy compares it with the `seller` column. Because of the `true` in `current_setting`, a query returns no rows instead of an error when `app.user` isn't set.

Now connect as `dashboard` and query the table:

```sql
SELECT count(*) FROM sales; -- 0: no user is set

BEGIN;
SELECT set_config('app.user', 'ada@example.com', true);
SELECT * FROM sales;        -- the two rows of ada@example.com
COMMIT;

SELECT count(*) FROM sales; -- 0 again
```

The `true` at the end of `set_config` limits the setting to the current transaction. Always pass `true` if you use a connection pool. With `false`, the next person can get a connection that is still set to the previous person's email, and see their rows.

Keep the `SELECT` around `current_setting` in the policy as well, so that PostgreSQL reads the setting once per query instead of once per row.

## Let some people see everything

If a table has more than one policy, a row is visible when any of them allows it. To let managers see all sales, connect as the owner of `sales` again and add a second policy:

```sql
CREATE TABLE managers (email text PRIMARY KEY);
GRANT SELECT ON managers TO dashboard;

CREATE POLICY managers_see_all ON sales FOR SELECT TO dashboard
  USING (EXISTS (SELECT FROM managers WHERE email = current_setting('app.user', true)));
```

## Where policies do not help

- Anyone who can write their own SQL can change the setting with `SELECT set_config('app.user', 'bo@example.com', false)`. A setting like this only protects dashboards whose viewers can't run SQL of their own.
- Policies don't apply to superusers, roles with `BYPASSRLS` or the owner of the table, so never let dashboards connect as the owner. `ALTER TABLE … FORCE ROW LEVEL SECURITY` applies them to the owner as well, but not to the other two.
- A view reads tables with the privileges of its owner, so a view on `sales` shows all rows to anyone who can query it. In PostgreSQL 15 and later, create the view `WITH (security_invoker = true)`. PostgreSQL 14 doesn't have this option.
- Materialized views can't have policies. They contain whatever their owner could see when they were last refreshed.
- A query for "my share of all sales" gets the total wrong, because it only adds up the rows that the person can see. The total also reveals something about the hidden rows. If people are allowed to know it, put only the total in a view without `security_invoker`.

PostgreSQL adds the policy as a condition to every query on the table, so index the columns that your policies filter on.

To see which tables have policies, and whether they apply to the owner:

```sql
SELECT c.oid::regclass AS table_name, c.relrowsecurity AS enabled, c.relforcerowsecurity AS also_for_owner,
  (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid) AS policies
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname = 'public'
ORDER BY 1;
```

If a table has policies but row-level security isn't enabled, everyone who can read the table sees every row. If row-level security is enabled but there are no policies, they see no rows.

The PostgreSQL documentation has [all the rules for policies](https://www.postgresql.org/docs/current/ddl-rowsecurity.html).

## With Plotgres

[Plotgres](../who-it-is-for.md) is a small analytics tool for PostgreSQL that you run yourself. It can tell your database who runs each query, so your policies decide what each person sees.

1. Connect Plotgres to the database with a read-only role that doesn't own the tables. In the connection settings, turn on **Tell the database who runs a query**.
2. In your policies, read the person's email with `current_setting('plotgres.user', true)`.
3. Check the result: as an administrator, open a user who isn't one and click **See as this user**. The dashboards now show that person's rows.

People who write their own SQL can still change `plotgres.user`. To prevent that, also turn on **Let the database check it**: Plotgres signs the email, and a function in your database checks the signature. Your policies have to call that function instead of reading `plotgres.user`. See [the steps, and what this does not cover](../security.md#let-the-database-check-it).

A connection that tells the database who runs a query can't have schedules, stored results, alerts, reports, public links or signed embedding, because these run without a signed-in person. Use [a second connection](../security.md#two-connections-for-row-level-security-and-automation) for those.

You don't need policies to show dashboards to your customers inside your own application. There, [your server signs a token that says which customer it is](embed-customer-dashboards.md).
