# An alternative to Metabase for PostgreSQL

<!--
title: A Metabase alternative for PostgreSQL: when it fits
description: When to stay with Metabase and when Plotgres fits better: features, prices, memory and licences with sources, how to move, and what you would lose.
-->

Plotgres is a small analytics tool for people whose data is only in PostgreSQL. It has a visual query builder, SQL, dashboards, alerts and reports, as Metabase does, and it can import from there. It is also new, reads no other database and can do less in several places. This page says where the differences are.

We make Plotgres and have nothing to do with Metabase. The facts about it are from its own documentation, prices and code, for version 0.66, read on 29 December 2026.

## Stay with Metabase if

- **your data is not only in PostgreSQL.** Metabase [connects to about 20 kinds of databases](https://github.com/metabase/metabase/blob/v0.66.3/docs/databases/connecting.md), such as MySQL, BigQuery and Snowflake.
- **most people ask without SQL.** Its [query builder](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/query-builder/editor.md) can do more than ours.
- **nobody wants to run a server.** Metabase offers [a hosted version and support](https://www.metabase.com/pricing/). Plotgres has neither.
- **you need its other languages, sign-in with LDAP, or charts that we do not have**: [Sankey, waterfall and sunburst charts, treemaps and histograms](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/visualizations/visualizing-results.md).
- **you want something that many people have used for years.** Metabase exists since 2015, and Plotgres since December 2026. Nobody from outside has audited the security of Plotgres.
- **the licence matters to you.** The free Metabase is [open source under the AGPL](https://github.com/metabase/metabase/blob/v0.66.3/LICENSE.txt). Plotgres is source-available: free to use, and not to be sold.

**If memory is your only reason**, try a smaller heap first. Metabase takes `-Xmx` [through the variable `JAVA_OPTS`](https://github.com/metabase/metabase/blob/v0.66.3/docs/troubleshooting-guide/running.md). Without it, Java decides how much it takes from the memory of the machine.

## Try Plotgres if

- your data is in PostgreSQL 14 or later, in one database or several
- you need features that cost money in Metabase, and can look after a server yourself
- it should fit on a small server, beside other programs

## What is different

| | Plotgres | Metabase, on your own server |
|---|---|---|
| Databases | PostgreSQL 14 and later | [About 20 kinds](https://github.com/metabase/metabase/blob/v0.66.3/docs/databases/connecting.md) |
| Price | Free, everything included | Free, or [Pro](https://www.metabase.com/pricing/) for 575 dollars a month with 10 people, and 12 dollars for each other one |
| Sign-in with OpenID Connect or SAML | Included | [Pro](https://www.metabase.com/pricing.md). Sign-in with Google is free, and with LDAP in its basic form |
| Two-factor authentication | Included | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/two-factor-authentication.md) |
| Each person sees only their own rows | Included, with [policies in your PostgreSQL](row-level-security.md). Such a connection [has no alerts, reports or embedding](row-level-security.md#with-plotgres) | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/permissions/row-and-column-security.md), with rules in Metabase |
| Dashboards for your customers, signed | [Included, without our name](embed-customer-dashboards.md) | [Free with a banner of Metabase](https://github.com/metabase/metabase/blob/v0.66.3/docs/embedding/guest-embedding.md), Pro without |
| Dashboards by email | Each report with its own filters | [Free. Own filters for each are Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/dashboards/subscriptions.md) |
| Alerts | Email, Slack, Microsoft Teams, webhooks | [Email, Slack, webhooks](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/alerts.md) |
| Who did what | Audit log included | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/usage-and-performance-tools/usage-analytics.md) |
| MCP server for AI applications | [Included](postgresql-mcp-server.md) | [Included](https://github.com/metabase/metabase/blob/v0.66.3/docs/ai/mcp.md) |
| Memory when idle, [as we measured it](bi-tool-memory.md) | 39 MB | 1,627 MB, with a heap of 2 GB |

[Is it for you?](../who-it-is-for.md#compared-with-others) compares more products, and has [what Plotgres is missing](../who-it-is-for.md#who-its-not-for).

![A dashboard in Plotgres with four cards: orders per month as a line, revenue by category as stacked bars, revenue by country on a map, and the latest orders as a table.](../images/dashboard-light.webp)

## Move step by step

You do not have to decide first. Both can run side by side on the same database, and the import only reads Metabase.

1. [Install Plotgres](../installation.md) beside it, and give it [a database user that can only read](../security.md#a-read-only-role-for-your-data).
2. In Metabase, make an API key for the group of administrators.
3. In Plotgres, open **Library**, its menu, and **Import from Metabase or Redash**. Nothing is imported yet. A report says for each question and dashboard whether it stays the same, changes or is skipped.
4. Read the report. If much of what you need is skipped, you know it before you have changed anything.
5. Import, and compare the numbers that matter.

**What does not come along:** passwords, people and their access, alerts, subscriptions, public links and embedded dashboards. You set these up again. Questions that were built without SQL become questions in SQL, so only people who write SQL can change them. [What the import keeps, in detail](../import.md).
