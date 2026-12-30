# Send SQL reports by email on a schedule

<!--
title: Send PostgreSQL query results by email on a schedule
description: Email PostgreSQL query results every morning or every Monday, with charts, tables and CSV files. How to set up a report, and what to put in it.
-->

If you run the same query every Monday and paste the result into a spreadsheet for your team, [Plotgres](../who-it-is-for.md) can run it and email the result for you. It's a small self-hosted analytics tool for PostgreSQL. You put your queries on a dashboard, and a report emails that dashboard on a schedule.

## Set up a report

To send email, Plotgres needs [an SMTP server](../configuration.md#email), which is configured with environment variables.

1. Create a dashboard with the questions you want to send. You can build them in SQL or with the visual query builder.
2. Click the envelope on the dashboard page, then **New report**.
3. Fill in the dashboard's filters if it has any, for example to send a team only the orders from its own country. Then choose when to send the report, and in which time zone.
4. Add up to 10 recipients. They don't need an account, and they see everything in the report.
5. To attach the results as CSV files, tick **Add a CSV file for each result**.
6. Check the email with **Preview**, or click **Send a test to me** to get it in your own inbox. Then click **Save report**.

The email shows the key figures, images of the charts and up to 20 rows of each table. The images are embedded, so nothing is loaded from a server when someone opens the email.

Reports can also go to Slack, Microsoft Teams or a [webhook](../webhooks.md), but without chart images or CSV files. See [Reports](../daily-use.md#reports) for all options and limits.

## What makes a report useful

Leave out the current period until it's over, or the latest number will usually look like a drop. This query returns orders and revenue for the last six complete months:

```sql
SELECT to_char(ordered_at, 'YYYY-MM') AS month, count(*) AS orders, sum(total) AS revenue
FROM orders
WHERE ordered_at >= date_trunc('month', now()) - interval '6 months'
  AND ordered_at < date_trunc('month', now())
GROUP BY 1
ORDER BY 1;
```

Sort long tables so that the newest or most important rows come first, because the email cuts off the rest. You don't need to reverse a time series that starts with the oldest row: the email shows its latest rows. If people need every row, attach the CSV file (up to 2 MB) and don't put a `LIMIT` in the query, because it applies to the file too.

While editing the dashboard, use **Add text** to explain the numbers, such as which orders count and which time zone the dates use.

Emails get forwarded and stay in mailboxes for years, so leave out names and addresses that the recipients don't need.

If people only need a message when something is wrong, use an [alert](postgresql-alerts.md) instead.
