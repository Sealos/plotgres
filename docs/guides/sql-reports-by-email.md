# Send SQL reports by email on a schedule

<!--
title: Send PostgreSQL query results by email on a schedule
description: Email the results of your PostgreSQL queries every morning or every Monday, with charts, tables and CSV files. How to set it up, and what makes a report useful.
-->

Every Monday someone runs a query, copies the result into a spreadsheet and sends it around. [Plotgres](../who-it-is-for.md) does that for you. It is a small analytics tool for PostgreSQL that you run yourself, and a report there is a dashboard that is sent on a schedule.

## Set up a report

1. Make a dashboard with the questions that belong together, with or without SQL.
2. Press the envelope on its page. Choose the filters, such as the country of a team, and when it is sent, with a time zone.
3. Choose up to 10 recipients. They need no account.
4. **Preview** shows the email, and **Send a test to me** sends it only to you.

The email has the key figures, pictures of the charts and up to 20 rows of each table, and can have CSV files. The pictures are inside the message, so nothing is loaded when someone opens it.

A report can also go to Slack, Microsoft Teams or a [webhook](../webhooks.md). For email, Plotgres needs [a mail server](../configuration.md#email). [Everything about reports](../daily-use.md#reports).

## What makes a report useful

- **Leave out the period that is not over.** The query below ends with the last complete month. Otherwise the newest number always looks like a drop.
- **Put the newest or the most important rows first**, and add a limit. Nobody reads row 400 in an email. The CSV file is for the rest.
- **Say what the numbers are:** which orders count, and in which time zone a day begins.
- **Think about where it goes.** An email is forwarded easily, and stays in mailboxes for years. Leave out names and addresses that the readers do not need.
- **If a report matters only when something is wrong**, make an [alert](postgresql-alerts.md) in its place.

For example, orders and revenue of the last six complete months:

```sql
SELECT to_char(ordered_at, 'YYYY-MM') AS month, count(*) AS orders, sum(total) AS revenue
FROM orders
WHERE ordered_at >= date_trunc('month', now()) - interval '6 months'
  AND ordered_at < date_trunc('month', now())
GROUP BY 1
ORDER BY 1;
```
