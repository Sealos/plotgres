# Is it for you?

<!--
title: Plotgres compared with Metabase, Redash and Superset
description: Who Plotgres is for, what it's missing, what its licence allows, and how it compares with Metabase, Redash, Superset, Grafana and Lightdash.
-->

Plotgres is a self-hosted analytics tool for teams whose data is in PostgreSQL. You can use it for dashboards inside your company, or to show customers their own data in your product.

<a id="it-fits-if"></a>

## Who it's for

Plotgres is a good fit if

- your data is in PostgreSQL 14 or later, in one database or several
- you want to run it yourself, on a small server or on Kubernetes
- some of you write SQL, while others prefer a visual query builder or only look at dashboards
- you need to control who sees what, down to single rows

<a id="it-does-not-fit-if"></a>

## Who it's not for

Use something else if

- your data is in MySQL, in files, or in a warehouse such as BigQuery or Snowflake. Plotgres reads only PostgreSQL.
- you can't run a server yourself. There is no hosted version.
- you need a dedicated modelling language for metrics. In Plotgres, you define shared metrics as [views in PostgreSQL](daily-use.md#views-as-a-semantic-layer).
- you need software with years of use behind it. Plotgres is [still new](#how-mature-it-is).
- you want to sell it, or sell a service that is mostly Plotgres. [The licence](#the-licence-in-plain-words) doesn't allow that.

Some limitations to know about before you install it:

- The app is in English only. Numbers and dates in charts follow the language of your browser.
- Access is set per connection, not per table. To hide a table from some people, create another connection with a PostgreSQL role that can't read it.
- If a connection uses row-level security by [telling the database who runs a query](security.md#tell-the-database-who-runs-a-query), it can't be used for schedules, stored results, alerts, reports, public links or signed embedding.
- Formulas in the visual query builder work with numbers, not dates.
- A question can use the result of another one as its table only if both were built in the visual query builder.
- [Maps of regions](daily-use.md#maps-of-regions) only cover countries. For states, provinces or cities, use a [map](daily-use.md#maps) with points or areas from your database.
- There are no treemaps, histograms, or Sankey, waterfall and sunburst charts.
- You can't sign in with LDAP.

## How mature it is

The first release of Plotgres was in December 2026. To judge it for yourself, look at its [tests](development.md), [design decisions](https://github.com/Sealos/plotgres/tree/master/docs/adr) and [benchmarks](benchmarks.md), and read [what it protects and what it doesn't](security.md#what-plotgres-protects-and-what-it-does-not). To keep the risk low when you try it:

1. Connect it with [a read-only role](security.md#a-read-only-role-for-your-data), so that a bug in Plotgres can't change your data.
2. [Back up](installation.md#back-up) the database of Plotgres and the encryption key before you start to rely on it.
3. When there is a new release, read the release notes, then [update](installation.md#update).
4. If only your team needs it, restrict access with a VPN or a firewall. A [reverse proxy](reverse-proxy.md) encrypts the traffic, but doesn't keep anyone out by itself.

## Everything is in one edition

There is no paid edition, no licence key and no limit on the number of people. Plotgres includes several features that other products charge for:

- Sign-in with Google, Microsoft, any other [OpenID Connect](sign-in.md) provider or [SAML](sign-in.md#saml). The [groups at your provider](sign-in.md#groups) can decide about roles and access, except with Google, which doesn't send groups.
- [Row-level security](security.md#tell-the-database-who-runs-a-query). Plotgres tells your database who runs a query, and your own policies decide which rows come back. Read the warning below the list before you rely on it.
- [Signed embedding](embedding.md) without our name or logo. Your server signs a token that says who the customer is, and Plotgres filters the questions on the dashboard for that customer.
- [Two-factor authentication (2FA)](security.md#two-factor-authentication-2fa) for everyone who signs in with a password.
- [Version history](daily-use.md#version-history) and [Git sync](files.md).
- An [audit log](security.md#what-is-recorded) and a history of all queries.
- An [API and an MCP server](public-api.md) for other programs and AI applications.

With row-level security, **anyone who can write SQL on the connection can pretend to be someone else**, unless you [let the database check it](security.md#let-the-database-check-it). To set that up, the owner of the database runs SQL that Plotgres writes for you. Even with the check, a question runs as the person who opens it, so its author can write it to leak that person's rows to themselves. Give the **SQL** access level only to people you trust with everyone's rows.

With or without the check, you need a [second connection](security.md#two-connections-for-row-level-security-and-automation) for schedules, alerts, reports, public links and signed embedding.

## Compared with others

The tables compare the self-hosted versions, and link to each product's documentation and pricing. Check there before you decide, because features and prices change often. The pages about [Metabase](guides/metabase-alternative.md) and [Redash](guides/redash-alternative.md) go into more detail and show how to move. If you find a mistake, please [open an issue](https://github.com/Sealos/plotgres/issues).

| | Plotgres | [Metabase](https://www.metabase.com/pricing/) 0.66 | [Redash](https://github.com/getredash/redash) 26.9 | [Superset](https://superset.apache.org) 6.1 |
|---|---|---|---|---|
| Databases | PostgreSQL only | Many | Many | Many |
| In use since | 2026 | 2015 | 2013 | 2015 |
| Licence | Source-available, cannot be sold | AGPL, or commercial for the paid plans | BSD | Apache 2.0 |
| Visual query builder | Yes | Yes, with more features | No | Yes |
| Sign-in with OpenID Connect | Yes | [Google](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/google-sign-in.md) is free, other providers are [paid ¹](#notes) | Google only. [Other providers](https://github.com/getredash/redash/pull/6783) are merged but not released yet | [Yes](https://github.com/apache/superset/blob/6.1.0/docs/admin_docs/configuration/configuring-superset.mdx) |
| Sign-in with SAML | Yes | [Paid](https://www.metabase.com/pricing/) | [Yes](https://redash.io/help/user-guide/users/authentication-options) | [Coming in version 7](https://github.com/apache/superset/blob/7.0.0rc3/UPDATING.md) |
| Two-factor authentication (2FA) | Yes | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/two-factor-authentication.md) | Not documented | Not documented |
| Each person sees only their own rows | Yes, with policies in PostgreSQL | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/permissions/row-and-column-security.md) | Not documented | [Yes, with rules in the app](https://github.com/apache/superset/blob/6.1.0/docs/admin_docs/security/security.mdx) |
| Signed embedding, filtered for each customer | Yes | [Free with a Metabase banner](https://github.com/metabase/metabase/blob/v0.66.3/docs/embedding/guest-embedding.md), paid without | Not documented | [Yes](https://github.com/apache/superset/blob/6.1.0/docs/docs/using-superset/embedding.mdx) |
| Audit log or activity page | Yes | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/usage-and-performance-tools/usage-analytics.md) | [API only](https://github.com/getredash/redash/blob/v26.9.0/redash/handlers/events.py) | [Yes](https://github.com/apache/superset/blob/6.1.0/superset/initialization/__init__.py) |
| Email reports, each with its own filters | Yes | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/dashboards/subscriptions.md). Free without separate filters | [No](https://github.com/getredash/redash/issues/14) | [Yes, still marked as in testing](https://github.com/apache/superset/blob/6.1.0/superset/config.py) |
| Version history with restore | Yes | [Yes](https://github.com/metabase/metabase/blob/v0.66.3/docs/exploration-and-organization/history.md) | No | [Coming in version 7](https://github.com/apache/superset/blob/7.0.0rc3/UPDATING.md) |
| MCP server for AI applications | Yes | [Yes](https://github.com/metabase/metabase/blob/v0.66.3/docs/ai/mcp.md) | Not documented | [Yes, as an optional package](https://github.com/apache/superset/blob/6.1.0/docs/admin_docs/configuration/mcp-server.mdx) |

### Notes

¹ For Metabase, *paid* means the Pro plan, which costs 575 dollars a month for 10 people if you host it yourself. Everything in the table that isn't marked as paid is free.

*Not documented* means that we found nothing about it in the documentation or the code.

The others do some things better. Metabase is well proven after years of use by many people. It has translations, sign-in with LDAP, a much more capable query builder and more chart types, such as [treemaps, histograms, and Sankey, waterfall and sunburst charts](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/visualizations/visualizing-results.md). In Superset, you can set access per table, and define rules for rows in the app instead of writing policies in your database. Redash reads many more data sources, and also has sign-in with LDAP.

### Grafana and Lightdash

Grafana is built for monitoring, and Lightdash for teams that define their metrics in code. This comparison covers [Grafana](https://grafana.com/docs/grafana/latest/) 13.4 and [Lightdash](https://docs.lightdash.com) 3.556.

Stay with Grafana if you already run it and mostly look at metrics, logs and other time series, or need on-call alerts. It reads PostgreSQL alongside many other sources, so you don't need another tool for a few charts from your database. Plotgres is a better fit if colleagues who don't write SQL want to answer their own questions about customers and orders, or if not everyone may see all the data. Without a paid plan, [anyone signed in to Grafana can run any query](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/administration/data-source-management/_index.md#data-source-permissions) on the databases of their organization.

Choose Lightdash if you use dbt, or want to define each metric once in code and use it in every chart. Plotgres has no equivalent. With Lightdash, you first describe your tables [in dbt or YAML](https://docs.lightdash.com/get-started/quickstart), and you [run more components](https://docs.lightdash.com/self-host/production-deployment-checklist): PostgreSQL, file storage and a headless browser for images. Plotgres is a better fit if you want to start with your tables as they are.

| | Grafana, self-hosted | Lightdash, self-hosted |
|---|---|---|
| Licence | AGPL, or commercial for the paid plan | [MIT, with a commercial part](https://github.com/lightdash/lightdash/blob/3.556.0/LICENSE) |
| Visual query builder | [Yes, from one table](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/datasources/postgres/query-editor/_index.md#postgresql-builder-mode) | Yes, for tables described in code |
| Sign-in with OpenID Connect | [Yes](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/setup-grafana/configure-access/configure-authentication/_index.md) | [Google is free, other providers are paid](https://docs.lightdash.com/workspace-admin/sso) |
| Sign-in with SAML | [Paid](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/introduction/grafana-enterprise.md) | [Paid](https://www.lightdash.com/pricing) |
| Each person sees only their own rows | Not documented for PostgreSQL | [Yes, with rules in code](https://docs.lightdash.com/workspace-admin/user-attributes), but [not for people who write SQL](https://docs.lightdash.com/explore/sql-runner) |
| Signed embedding, filtered for each customer | [In an iframe, with a JWT sign-in for each visitor](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/setup-grafana/configure-access/configure-authentication/jwt/index.md). Filtering rows for each customer is not documented | [Paid](https://docs.lightdash.com/self-host/enterprise-features#embedding) |
| Audit log | [Paid](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/setup-grafana/configure-security/audit-grafana.md) | [In the server log](https://docs.lightdash.com/self-host/customize-deployment/environment-variables) |
| Email reports | [Paid](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/introduction/grafana-enterprise.md). Alerts are free | [Yes](https://docs.lightdash.com/explore/create-scheduled-deliveries) |
| Version history with restore | [Yes, for dashboards](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/visualizations/dashboards/build-dashboards/manage-version-history/index.md) | [Yes, for 3 days](https://www.lightdash.com/pricing) |
| MCP server for AI applications | [Yes, as a separate program](https://github.com/grafana/mcp-grafana) | [Paid](https://docs.lightdash.com/agents/lightdash-mcp) |

## Coming from Metabase or Redash

Plotgres can [import](import.md) your PostgreSQL connections with their questions, charts, dashboards and filters. Before it imports anything, a report shows what will be different. Some things you have to do yourself:

- enter the connection passwords again, and set up SSH tunnels and client certificates
- invite people and give them access
- set up alerts, reports, schedules, public links and embedded dashboards again
- rewrite the queries that the report lists as skipped, such as Redash queries with conditions like `{{#name}}` in the SQL
- compare your most important numbers in both products

The import only reads from Metabase or Redash, so you can run both side by side until you're sure. Questions built without SQL in Metabase [become SQL queries](import.md#what-the-import-does-not-keep) in Plotgres, and can't be edited in the visual query builder.

## The licence in plain words

Plotgres is source-available: you can read, use and change all of its code, but not sell it. The licence is the [Apache License 2.0 with the Commons Clause](https://github.com/Sealos/plotgres/blob/master/LICENSE). The answers below are how we understand it. They are not legal advice, and the text of the licence is what counts.

| Can I… | |
|---|---|
| use it in my company for free? | Yes, for any number of people, and you can make money with what you learn from your data |
| change it and keep the changes to myself? | Yes |
| pass on a copy, changed or not? | Yes, free of charge and with the licence included |
| show dashboards to my customers inside my own product? | Yes, if the dashboards are one part of a product that does something else. No, if customers are mainly paying for Plotgres |
| host it for others and charge for that? | No |
| charge for installing or supporting it? | Not without permission. Many other licences allow this |
| run it on a rented server? | Yes. You pay for the server, not for Plotgres |

If you're not sure, or need permission for something, [ask us](https://github.com/Sealos/plotgres/issues) before you build on it.

## Who makes it

Plotgres is made by [Sealos](https://github.com/Sealos), who also holds the copyright. There is no paid support.

Report bugs and request features in the [GitHub issues](https://github.com/Sealos/plotgres/issues). To report a vulnerability, use the [private form](security.md#report-a-vulnerability).
