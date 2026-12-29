# Is it for you?

<!--
title: Plotgres compared with Metabase, Redash and Superset
description: Who Plotgres is for and who should use something else, with a comparison to Metabase, Redash, Superset, Grafana and Lightdash, and its licence.
-->

Plotgres is for people who have their data in PostgreSQL and want to look at it together: a developer whose colleagues ask for numbers, a small company with an application of its own, or a team that shows its customers their figures.

<a id="it-fits-if"></a>

## Who it's for

It fits if

- your data is in PostgreSQL 14 or later, in one database or in several
- you want to run it yourself, on a small server or on Kubernetes
- some of you write SQL, and others want a visual query builder, or only look at dashboards
- each person should see only what they may, down to single rows

<a id="it-does-not-fit-if"></a>

## Who it's not for

It does not fit if

- your data is in MySQL, a warehouse such as BigQuery or Snowflake, or files. Plotgres reads only PostgreSQL.
- nobody can look after a server. There is no hosted Plotgres.
- you need a modelling language of its own for metrics. Plotgres has none, and uses [views in PostgreSQL](daily-use.md#views-as-a-semantic-layer) for what should be defined once.
- you need something that many others have used for years, or that an external security audit has covered. See [how mature it is](#how-mature-it-is).
- you want to sell it, or a service that is mostly Plotgres. See [the licence](#the-licence-in-plain-words).

This is missing too, and you may expect it:

- **English only.** The app has no translations. Numbers and dates in charts follow the language of your browser.
- **Connections with [row-level security](security.md#tell-the-database-who-runs-a-query)** have no schedules, alerts or reports, and are not in public links or in dashboards in your own site.
- **Access is for a whole connection**, not for single tables. To hide a table from some people, make another connection with a role that cannot read it.
- Without SQL, you can calculate only with numbers, not with dates. A question can only start from another one that was built without SQL too.
- [Maps of regions](daily-use.md#maps-of-regions) have countries, but no states, provinces or cities. Those need a [map](daily-use.md#maps) with places from your database.
- There is no sign-in with LDAP, and there are no treemaps, histograms, or Sankey, waterfall and sunburst charts.

## How mature it is

Plotgres had its first release in December 2026, and there has been no external security audit yet. You can judge it by its [tests](development.md), its [decisions](https://github.com/Sealos/plotgres/tree/master/docs/adr) and [what it protects, and what not](security.md#what-plotgres-protects-and-what-it-does-not), which are all public. This is how to start with little risk:

1. Connect it with [a role that can only read](security.md#a-read-only-role-for-your-data). Then a mistake in Plotgres cannot change your data.
2. [Make backups](installation.md#back-up) of its own database and keep its key, before you build a lot in it.
3. [Update](installation.md#update) when there is a new release, and read its notes first.
4. If only your team needs it, let nobody else reach it, for example with your VPN or a firewall. A [reverse proxy](reverse-proxy.md) alone does not do that: it encrypts, and lets everybody through.

## Everything is in one edition

There is no paid edition, no key to enter, and no limit on people. These are included, which you may know as paid features of other products:

- sign-in with Google, Microsoft, any other [OpenID Connect](sign-in.md) provider or [SAML](sign-in.md#saml), with roles and groups from there if the provider sends them, which Google does not
- [row-level security](security.md#tell-the-database-who-runs-a-query): Plotgres tells your database who is asking, and your own policies decide which rows come back. **It has a limit:** whoever writes SQL can pretend to be someone else, until the owner of the database runs the SQL with which [the database checks it](security.md#let-the-database-check-it). Also then, a question can pass on the rows of whoever opens it to the person who wrote it, so give the level SQL only to people you trust with that. Checked or not, such a connection [has no schedules, alerts or reports, and is not in public links or in dashboards in your own site](#who-its-not-for). A [second connection](security.md#two-connections-for-row-level-security-and-automation) is for those.
- [signed embedding](embedding.md) without our name or logo, where each customer sees only their own rows: your server signs who the customer is, and the questions filter by it
- [two-factor authentication (2FA)](security.md#two-factor-authentication-2fa) for everybody who signs in with a password
- [version history](daily-use.md#version-history) and [Git sync](files.md)
- an [audit log](security.md#what-is-recorded) and the history of all queries
- an [API and an MCP server](public-api.md) for other programs and AI applications

## Compared with others

Compared on 26 December 2026: the versions that you run yourself, by the documentation, prices and code of their makers. These products change, so look at their pages before you decide. The links lead to what we read. [Metabase](guides/metabase-alternative.md) and [Redash](guides/redash-alternative.md) have a page each, with when to stay there and how to move. If something is wrong here, please [tell us](https://github.com/Sealos/plotgres/issues).

| | Plotgres | [Metabase](https://www.metabase.com/pricing/) 0.66 | [Redash](https://github.com/getredash/redash) 26.9 | [Superset](https://superset.apache.org) 6.1 |
|---|---|---|---|---|
| Databases | Only PostgreSQL | Many | Many | Many |
| In use since | 2026 | 2015 | 2013 | 2015 |
| Licence | Source-available, not to be sold | AGPL, or commercial for the paid plans | BSD | Apache 2.0 |
| Visual query builder | Yes | Yes, with more | No | Yes |
| Sign-in with OpenID Connect | Yes | [Google](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/google-sign-in.md) is free, others are paid [¹](#notes) | Only Google. [Others are merged](https://github.com/getredash/redash/pull/6783), but not in a release yet | [Yes](https://github.com/apache/superset/blob/6.1.0/docs/admin_docs/configuration/configuring-superset.mdx) |
| Sign-in with SAML | Yes | [Paid](https://www.metabase.com/pricing/) | [Yes](https://redash.io/help/user-guide/users/authentication-options) | [Coming in version 7](https://github.com/apache/superset/blob/7.0.0rc3/UPDATING.md) |
| Two-factor authentication (2FA) | Yes | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/people-and-groups/two-factor-authentication.md) | Not found | Not found |
| Each person sees only their own rows | Yes, with policies in PostgreSQL | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/permissions/row-and-column-security.md) | Not found | [Yes, with rules in the app](https://github.com/apache/superset/blob/6.1.0/docs/admin_docs/security/security.mdx) |
| Signed embedding, for each customer | Yes | [Yes, with a banner of Metabase](https://github.com/metabase/metabase/blob/v0.66.3/docs/embedding/guest-embedding.md). Paid without it | Not found | [Yes](https://github.com/apache/superset/blob/6.1.0/docs/docs/using-superset/embedding.mdx) |
| Audit log or activity page | Yes | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/usage-and-performance-tools/usage-analytics.md) | [Only through the API](https://github.com/getredash/redash/blob/v26.9.0/redash/handlers/events.py) | [Yes](https://github.com/apache/superset/blob/6.1.0/superset/initialization/__init__.py) |
| Reports by email, each with its own filters | Yes | [Paid](https://github.com/metabase/metabase/blob/v0.66.3/docs/dashboards/subscriptions.md). Without own filters it is free | [No](https://github.com/getredash/redash/issues/14) | [Yes, marked as a test](https://github.com/apache/superset/blob/6.1.0/superset/config.py) |
| Version history, with restore | Yes | [Yes](https://github.com/metabase/metabase/blob/v0.66.3/docs/exploration-and-organization/history.md) | No | [Coming in version 7](https://github.com/apache/superset/blob/7.0.0rc3/UPDATING.md) |
| MCP server for AI applications | Yes | [Yes](https://github.com/metabase/metabase/blob/v0.66.3/docs/ai/mcp.md) | Not found | [Yes, as an extra package](https://github.com/apache/superset/blob/6.1.0/docs/admin_docs/configuration/mcp-server.mdx) |

### Notes

¹ *Paid* is the plan Pro of Metabase, for 575 dollars a month with 10 people when you run it yourself. Everything else in the table is free.

*Not found* means that we found nothing about it in the documentation or the code, not that the makers say no.

**What others do better:** Metabase has more kinds of charts, such as [treemaps, Sankey, waterfall and sunburst charts and histograms](https://github.com/metabase/metabase/blob/v0.66.3/docs/questions/visualizations/visualizing-results.md), a much more capable way to ask without SQL, translations, sign-in with LDAP, and years of use by many people. Superset has rules for rows inside the app, so you need no policies in your database, and access for each table. Redash can read almost anything that has data, and has sign-in with LDAP too.

### Grafana and Lightdash

These two are made for something else, so they have a table of their own. We read the documentation of [Grafana](https://grafana.com/docs/grafana/latest/) 13.4 and [Lightdash](https://docs.lightdash.com) 3.556 on the same day.

**Stay with Grafana** if you already run it and mostly look at metrics, logs and other values over time, or need alerts for people on call. It reads PostgreSQL beside many other sources, and a few charts from your database do not need another tool. Plotgres fits better if colleagues without SQL ask their own questions about customers and orders, or if not everyone may read everything: in Grafana without a paid plan, [every signed-in person can send any query](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/administration/data-source-management/_index.md#data-source-permissions) to the databases of their organization.

**Choose Lightdash** if you use dbt, or want to define each metric once in code, for all charts. Plotgres has nothing like that. Lightdash asks you to describe your tables [in dbt or in YAML](https://docs.lightdash.com/get-started/quickstart) first, and [runs with more parts](https://docs.lightdash.com/self-host/production-deployment-checklist): PostgreSQL, storage for files, and a browser for pictures. Plotgres fits better if you want to begin with the tables as they are.

| | Grafana, on your own server | Lightdash, on your own server |
|---|---|---|
| Licence | AGPL, or commercial for the paid plan | [MIT, with a commercial part](https://github.com/lightdash/lightdash/blob/3.556.0/LICENSE) |
| Visual query builder | [Yes, from one table](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/datasources/postgres/query-editor/_index.md#postgresql-builder-mode) | Yes, from tables that are described in code |
| Sign-in with OpenID Connect | [Yes](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/setup-grafana/configure-access/configure-authentication/_index.md) | [Google is free, others are paid](https://docs.lightdash.com/workspace-admin/sso) |
| Sign-in with SAML | [Paid](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/introduction/grafana-enterprise.md) | [Paid](https://www.lightdash.com/pricing) |
| Each person sees only their own rows | Not found for PostgreSQL | [Yes, with rules in code](https://docs.lightdash.com/workspace-admin/user-attributes), but [not for people who write SQL](https://docs.lightdash.com/explore/sql-runner) |
| Signed embedding, for each customer | [In a frame, with a sign-in for each visitor](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/setup-grafana/configure-access/configure-authentication/jwt/index.md). Rows for each customer: not found | [Paid](https://docs.lightdash.com/self-host/enterprise-features#embedding) |
| Audit log | [Paid](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/setup-grafana/configure-security/audit-grafana.md) | [In the log of the server](https://docs.lightdash.com/self-host/customize-deployment/environment-variables) |
| Reports by email | [Paid](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/introduction/grafana-enterprise.md). Alerts are free | [Yes](https://docs.lightdash.com/explore/create-scheduled-deliveries) |
| Version history, with restore | [Yes, for dashboards](https://github.com/grafana/grafana/blob/v13.4.1/docs/sources/visualizations/dashboards/build-dashboards/manage-version-history/index.md) | [Yes, for 3 days](https://www.lightdash.com/pricing) |
| MCP server for AI applications | [Yes, as another program](https://github.com/grafana/mcp-grafana) | [Paid](https://docs.lightdash.com/agents/lightdash-mcp) |

## Coming from Metabase or Redash

Plotgres [imports](import.md) connections to PostgreSQL, with their questions, charts, dashboards and filters. It first shows a report of what will be different. You have to do these by hand:

- enter the passwords of the connections again, and their SSH tunnels and certificates
- invite the people, and give them access
- make alerts, reports, schedules, public links and dashboards in your own site again
- write the queries again that the report names as skipped, for example those with a condition in the SQL
- compare the numbers that matter

Both can run side by side until you are sure, because the other product is only read. What you built there without SQL becomes [a question in SQL](import.md#what-the-import-does-not-keep) here.

## The licence in plain words

Plotgres is source-available: you can read, use and change all of its code, but not sell it. The licence is the [Apache License 2.0 with the Commons Clause](https://github.com/Sealos/plotgres/blob/master/LICENSE). These answers are how the maker understands it. They are no legal advice, and the text of the licence decides.

| May I… | |
|---|---|
| use it in my company, for free? | Yes, also to make money with what you learn from it. The number of people does not matter |
| change it, and keep the changes to myself? | Yes |
| pass on a copy, changed or not? | Yes, free of charge and with the licence |
| show dashboards to my customers, inside my own product? | Yes, if your product is something else and the dashboards are a part of it. No, if what they pay for is mainly Plotgres |
| run it for others and charge for that? | No |
| charge for installing or supporting it? | No, not without permission. That is stricter than for many other programs |
| run it on a server that I rent? | Yes. You pay for the server, not for Plotgres |

If you are not sure, or need a permission, [ask](https://github.com/Sealos/plotgres/issues) before you build on it.

## Who makes it

Plotgres is made by [Sealos](https://github.com/Sealos), who also holds the rights. There is no paid support. Its code, [tests](development.md), [decisions](https://github.com/Sealos/plotgres/tree/master/docs/adr) and [measurements](benchmarks.md) are public, so you can judge it for yourself.

A mistake or a wish goes to the [issues](https://github.com/Sealos/plotgres/issues), and a security hole to the [private form](security.md#report-a-vulnerability).
