# Alerts from a PostgreSQL query to Slack, email or Teams

<!--
title: Alerts from PostgreSQL to Slack, email or Teams
description: Get a message in Slack, email or Microsoft Teams when a PostgreSQL query finds a problem. Includes the setup and example queries for orders and jobs.
-->

You can get a message when a query shows that orders have stopped, a number has dropped or a job hasn't run. PostgreSQL can't send email or post to Slack by itself, so you need a tool that runs the query regularly and checks the result. [Plotgres](../who-it-is-for.md) is a small, self-hosted analytics tool for PostgreSQL that does this.

## Set up an alert

Before Plotgres can send messages, an administrator has to set up [email](../configuration.md#email), [Slack](../configuration.md#slack), [Microsoft Teams](../configuration.md#microsoft-teams) or a [webhook](../configuration.md#webhooks).

Every required parameter of the question needs a default value. You can't add alerts to questions on a connection that [tells the database who runs a query](row-level-security.md#with-plotgres).

1. Create a question with your query and save it.
2. Press the bell on the question's page, then **New alert**.
3. Enter a name and choose the condition. An alert can compare a number with a limit or a range, or check whether the question returns rows, returns no rows or fails.
4. Press **Try it** to run the question now and see whether the condition is met. No message is sent.
5. Choose how often to check and where to send messages: email addresses, Slack or Teams channels, or a [webhook](../webhooks.md). Then press **Save alert**.

![The form for a new alert in Plotgres. The alert checks every hour whether the number of orders is below 1, and sends one message until it is normal again.](../images/alert.webp)

By default, recipients get one message when the condition is met and another when everything is back to normal. They also get a message if a check fails, because Plotgres then can't tell whether the condition is met. The history lists every check with its value. If an administrator doesn't allow stored results for the connection, the values are left out of the history and the messages. See [Alerts](../daily-use.md#alerts) for all the options.

## Queries worth an alert

Before you add an alert, decide what someone should do when it arrives. If there is nothing to do, put the number on a dashboard instead.

If no orders have arrived in the last hour, the shop or the import may be broken. Alert when `orders` is below 1:

```sql
SELECT count(*) AS orders
FROM orders
WHERE ordered_at > now() - interval '1 hour';
```

To catch a drop, compare the orders since midnight with the same period a week ago. Alert when `percent` is below 50:

```sql
SELECT round(100.0 * count(*) FILTER (WHERE ordered_at >= date_trunc('day', now()))
  / nullif(count(*) FILTER (WHERE ordered_at < now() - interval '7 days'), 0)) AS percent
FROM orders
WHERE ordered_at >= date_trunc('day', now())
  OR (ordered_at >= date_trunc('day', now()) - interval '7 days' AND ordered_at < now() - interval '7 days');
```

If there were no orders in that period last week, the result is `NULL` and the check fails. If that is normal for you, wrap the whole `round(…)` in `coalesce(…, 100)`, so that the query returns 100 instead.

If your jobs write a row when they finish, you can check how many hours ago a job last finished. For a nightly job, alert when `hours` is above 26. The 2 extra hours allow for a run that takes longer than usual:

```sql
SELECT round(extract(epoch FROM now() - max(finished_at)) / 3600, 1) AS hours
FROM job_runs
WHERE job = 'nightly-import';
```
