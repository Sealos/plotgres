# Alerts from a PostgreSQL query to Slack, email or Teams

<!--
title: Alerts from PostgreSQL to Slack, email or Teams
description: Send a message to Slack, email or Microsoft Teams when a PostgreSQL query finds something: how to set it up, queries worth an alert, and what to watch out for.
-->

Orders that wait too long, a job that did not run, a number that drops: often one query can tell. PostgreSQL does not send messages by itself, so something has to run the query regularly and tell people. [Plotgres](../who-it-is-for.md) does that. It is a small analytics tool for PostgreSQL that you run yourself.

## Set up an alert

1. Write the query as a question, and save it.
2. Press the bell. Choose the condition: a number is above, below or outside a range, there are rows, there are none, or the query fails.
3. **Try it** shows what the alert would find now, and sends nothing.
4. Choose how often to check, and who gets the message: email addresses, channels of Slack or Microsoft Teams, or a [webhook](../webhooks.md). An administrator [sets these up](../configuration.md#email) once.

![The form for an alert in Plotgres. It alerts when the number of orders is below 1, checks every hour, and sends a message once until it is normal again.](../images/alert.webp)

People are told once, and again when all is normal. If the query cannot be checked, the alert says so and never counts it as normal. The history has each check, and its value unless an administrator does not allow stored results for the connection. [Everything about alerts](../daily-use.md#alerts).

A question can have alerts if each parameter that it needs has a default, and if its connection does not [tell the database who runs a query](row-level-security.md#with-plotgres).

## Queries worth an alert

**Nothing new arrives.** The import or the shop may be broken. It alerts when the number is below 1:

```sql
SELECT count(*) AS orders
FROM orders
WHERE ordered_at > now() - interval '1 hour';
```

**Less than usual.** Today until now, compared with the same time of the day a week ago. It alerts below 50 percent:

```sql
SELECT round(100.0 * count(*) FILTER (WHERE ordered_at >= date_trunc('day', now()))
  / nullif(count(*) FILTER (WHERE ordered_at < now() - interval '7 days'), 0)) AS percent
FROM orders
WHERE ordered_at >= date_trunc('day', now())
  OR (ordered_at >= date_trunc('day', now()) - interval '7 days' AND ordered_at < now() - interval '7 days');
```

It gives null if there was nothing a week ago. Then nobody can tell. `coalesce(…, 100)` around it counts that as normal.

**A job did not finish.** For jobs that write a row when they end, the hours since the last one. It alerts above 26:

```sql
SELECT round(extract(epoch FROM now() - max(finished_at)) / 3600, 1) AS hours
FROM job_runs
WHERE job = 'nightly-import';
```

26 and not 24, so that a run that takes a little longer is no alert.

**Before you add one**, ask what someone will do when it arrives. If the answer is "nothing", it belongs on a dashboard.
