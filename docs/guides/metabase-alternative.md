# An alternative to Metabase for PostgreSQL

<!--
title: A Metabase alternative for PostgreSQL: when it fits
description: Compare Metabase and Plotgres for PostgreSQL: features, prices, memory and licences. See when to stay with Metabase, and how to move your dashboards.
-->

Plotgres is a small, self-hosted analytics tool for PostgreSQL. Like Metabase, it lets you build queries visually or write SQL, put the results on dashboards, and set up alerts and reports. It's newer, has fewer features and works only with PostgreSQL. You can import your questions and dashboards from Metabase.

We make Plotgres and are not affiliated with Metabase. This comparison covers Metabase 0.66.

## Stay with Metabase if

- you also have data outside PostgreSQL. Metabase [connects to about 20 kinds of databases](https://github.com/metabase/metabase/blob/v0.66.3/docs/databases/connecting.md), such as MySQL, BigQuery and Snowflake.
- most of your team doesn't write SQL. Plotgres has a visual query builder too, but [Metabase's](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/query-builder/editor.md) has more features, and questions you import from it can only be edited as SQL.
- you don't want to run a server yourself. Metabase offers [a hosted version and support](https://www.metabase.com/pricing/), and Plotgres has neither.
- you need sign-in with LDAP, or the app in a language other than English. Plotgres supports neither.
- you need [Sankey, waterfall or sunburst charts, treemaps or histograms](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/visualizations/visualizing-results.md), which Plotgres doesn't have.
- you need an open-source licence. The free edition of Metabase is [under the AGPL](https://github.com/metabase/metabase/blob/v0.66.3/LICENSE.txt). Plotgres is source-available: you can use it for free, but not sell it.

If you only want to use less memory, try a smaller Java heap in Metabase first. Set `-Xmx` [in the `JAVA_OPTS` env variable](https://github.com/metabase/metabase/blob/v0.66.3/docs/troubleshooting-guide/running.md). If you don't set it, Java chooses a maximum based on the available RAM.

## Try Plotgres if

- your data is in PostgreSQL 14 or later, in one database or several
- you can run a server yourself and want features that Metabase charges for, such as SAML, 2FA or an audit log
- you want something that fits on a small server, next to your other applications

## What is different

| | Plotgres | Metabase, self-hosted |
|---|---|---|
| Databases | PostgreSQL 14 and later | [About 20 kinds](https://github.com/metabase/metabase/blob/v0.66.3/docs/databases/connecting.md) |
| Price | Free, everything included | Free, or [Pro](https://www.metabase.com/pricing/) at $575 a month for 10 people, plus $12 for each additional person |
| Sign-in with OpenID Connect or SAML | Included | [Pro](https://www.metabase.com/pricing.md). Google and basic LDAP sign-in are free |
| Two-factor authentication | Included | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/two-factor-authentication.md) |
| Each person sees only their own rows | Included, with [row-level security in PostgreSQL](row-level-security.md). Connections that tell the database who runs a query [can't have schedules, stored results, alerts, reports, public links or signed embedding](row-level-security.md#with-plotgres) | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/permissions/row-and-column-security.md), with rules in Metabase |
| Signed embedding for your customers | [Included, without Plotgres branding](embed-customer-dashboards.md) | [Free with a Metabase banner](https://github.com/metabase/metabase/blob/v0.66.3/docs/embedding/guest-embedding.md), Pro without |
| Dashboards by email | Included, each report with its own filters | [Free. Different filters for each subscription need Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/dashboards/subscriptions.md) |
| Alerts | Email, Slack, Microsoft Teams, webhooks | [Email, Slack, webhooks](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/alerts.md) |
| Audit log | Included | [Pro](https://github.com/metabase/metabase/blob/v0.66.3/docs/usage-and-performance-tools/usage-analytics.md) |
| MCP server for AI applications | [Included](postgresql-mcp-server.md) | [Included](https://github.com/metabase/metabase/blob/v0.66.3/docs/ai/mcp.md) |
| [Memory when idle](bi-tool-memory.md) | 39 MB | 1,627 MB, with a heap of 2 GB |

See also how Plotgres [compares with Redash, Superset, Grafana and Lightdash](../who-it-is-for.md#compared-with-others), and [what it's missing](../who-it-is-for.md#who-its-not-for).

![A dashboard in Plotgres with four cards: orders per month as a line, revenue by category as stacked bars, revenue by country on a map, and the latest orders as a table.](../images/dashboard-light.webp)

## Move step by step

You can run both side by side on the same database. The import only reads from Metabase and changes nothing there.

1. [Install Plotgres](../installation.md), and create [a database user that can only read](../security.md#a-read-only-role-for-your-data) for it.
2. In Metabase, create an API key for the group **Administrators**.
3. In Plotgres, open **Library**, then the menu with the three dots, and choose **Import from Metabase or Redash**. Enter the address of Metabase and the key, then press **Preview import**. The Plotgres server must be able to reach that address. Use HTTPS if you can, because plain HTTP exposes the key on the network.
4. Read the report. It marks each question and dashboard as *Converted*, *Approximated* or *Skipped*, and explains the differences. Nothing has been imported yet.
5. Press **Import**, then enter the passwords of the new connections.
6. Compare the results with those in Metabase, starting with everything marked *Approximated*. When you no longer need the API key, delete it in Metabase.

The import leaves out users, groups and permissions, alerts, subscriptions, public links and embedded dashboards, so you need to set these up again. The same goes for connection passwords, SSH tunnels and client certificates. Questions built without SQL in Metabase become SQL queries and can't be opened in the visual query builder. To edit them, you need to know SQL and have the access level **SQL** on the connection.

[Move from Metabase or Redash](../import.md) describes in detail what is converted, what changes and how to import again.
