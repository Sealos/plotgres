# An alternative to Metabase for PostgreSQL

<!--
title: A Metabase alternative for PostgreSQL: when it fits
description: When to stay with Metabase and when Plotgres fits better: features, prices, memory and licences with sources, how to move, and what you would lose.
-->

Plotgres is a small analytics tool for people whose data is only in PostgreSQL. It has a visual query builder, SQL, dashboards, alerts and reports, as Metabase does, and it can import from there. It is also newer, works only with PostgreSQL, and does not have every feature of Metabase. This page compares the two.

We make Plotgres and are not affiliated with Metabase. The comparison is for Metabase 0.66, and links to its documentation and prices.

## Stay with Metabase if

- **your data is not only in PostgreSQL.** Metabase [connects to about 20 kinds of databases](https://github.com/metabase/metabase/blob/v0.66.3/docs/databases/connecting.md), such as MySQL, BigQuery and Snowflake.
- **most of your team does not write SQL.** Its [query builder](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/query-builder/editor.md) has more features than ours.
- **you do not want to run a server.** Metabase offers [a hosted version and support](https://www.metabase.com/pricing/). Plotgres has neither.
- **you need its other languages, sign-in with LDAP, or charts that we do not have**: [Sankey, waterfall and sunburst charts, treemaps and histograms](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/visualizations/visualizing-results.md).
- **you need an open-source licence.** The free edition of Metabase is [open source under the AGPL](https://github.com/metabase/metabase/blob/v0.66.3/LICENSE.txt). Plotgres is source-available: you can use it for free, but not sell it.

**If memory is your only concern**, try a smaller Java heap for Metabase first. Set `-Xmx` [in the variable `JAVA_OPTS`](https://github.com/metabase/metabase/blob/v0.66.3/docs/troubleshooting-guide/running.md). By default, it depends on the memory of the server.

## Try Plotgres if

- your data is in PostgreSQL 14 or later, in one database or several
- you want features that are paid in Metabase, and can run a server yourself
- you want it to run on a small server, next to your other applications

## What is different

| | Plotgres | Metabase, on your own server |
|---|---|---|
| Databases | PostgreSQL 14 and later | [About 20 kinds](https://github.com/metabase/metabase/blob/v0.66.3/docs/databases/connecting.md) |
| Price | Free, everything included | Free, or [Pro](https://www.metabase.com/pricing/) for 575 dollars a month with 10 people, and 12 dollars for each additional person |
| Sign-in with OpenID Connect or SAML | Included | [Pro](https://www.metabase.com/pricing.md). Sign-in with Google is free, and with LDAP in its basic form |
| Two-factor authentication | Included | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/two-factor-authentication.md) |
| Each person sees only their own rows | Included, with [policies in your PostgreSQL](row-level-security.md). Such a connection [has no alerts, reports or embedding](row-level-security.md#with-plotgres) | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/permissions/row-and-column-security.md), with rules in Metabase |
| Dashboards for your customers, signed | [Included, without our branding](embed-customer-dashboards.md) | [Free with a Metabase banner](https://github.com/metabase/metabase/blob/v0.66.3/docs/embedding/guest-embedding.md), Pro without |
| Dashboards by email | Each report with its own filters | [Free. Own filters for each are Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/dashboards/subscriptions.md) |
| Alerts | Email, Slack, Microsoft Teams, webhooks | [Email, Slack, webhooks](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/alerts.md) |
| Who did what | Audit log included | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/usage-and-performance-tools/usage-analytics.md) |
| MCP server for AI applications | [Included](postgresql-mcp-server.md) | [Included](https://github.com/metabase/metabase/blob/v0.66.3/docs/ai/mcp.md) |
| [Memory when idle](bi-tool-memory.md) | 39 MB | 1,627 MB, with a heap of 2 GB |

[Is it for you?](../who-it-is-for.md#compared-with-others) compares more products, and has [what Plotgres is missing](../who-it-is-for.md#who-its-not-for).

![A dashboard in Plotgres with four cards: orders per month as a line, revenue by category as stacked bars, revenue by country on a map, and the latest orders as a table.](../images/dashboard-light.webp)

## Move step by step

You can run both side by side on the same database. The import only reads from Metabase and changes nothing there.

1. [Install Plotgres](../installation.md) beside it, and give it [a database user that can only read](../security.md#a-read-only-role-for-your-data).
2. In Metabase, make an API key for the group of administrators.
3. In Plotgres, open **Library**, its menu, and **Import from Metabase or Redash**. Nothing is imported yet. A report says for each question and dashboard whether it stays the same, changes or is skipped.
4. Read the report. It shows what will be missing before you import anything.
5. Import, and compare the numbers that matter.

**What is not imported:** passwords, people and their access, alerts, subscriptions, public links and embedded dashboards. You need to set these up again. Questions that were built without SQL become questions in SQL, so only people who write SQL can change them. [What the import keeps, in detail](../import.md).
