# An alternative to Redash for PostgreSQL

<!--
title: A Redash alternative for PostgreSQL: when it fits
description: When to stay with Redash and when Plotgres fits better: data sources, features, services and memory with sources, how to move, and what you would lose.
-->

Redash wants to [help everyone in an organization to use data](https://github.com/getredash/redash/blob/v26.9.0/README.md): people who know SQL write the queries, and the others work with the results. Plotgres does the same, but only for PostgreSQL, and in one container. It also has a query builder, with which people can ask questions of their own without SQL. This page says what is different, what you would lose, and how to move.

We make Plotgres and have nothing to do with Redash. The facts about it are from its own documentation and code, for version 26.9, read on 29 December 2026.

## Stay with Redash if

- **your data is not only in PostgreSQL.** Redash reads [more than 35 kinds of sources](https://github.com/getredash/redash/blob/v26.9.0/README.md#supported-data-sources), and can also query [the results of other queries](https://github.com/getredash/redash/blob/v26.9.0/redash/query_runner/query_results.py) or, if an administrator [turns it on](https://github.com/getredash/redash/blob/v26.9.0/redash/settings/__init__.py), run [Python](https://github.com/getredash/redash/blob/v26.9.0/redash/query_runner/python.py). Plotgres reads only PostgreSQL, although one question can use [several databases](../combine-databases.md).
- **your alerts go to PagerDuty, Discord, Mattermost** or another of [its destinations](https://github.com/getredash/redash/tree/v26.9.0/redash/destinations). Plotgres has email, Slack, Microsoft Teams and webhooks.
- **your people sign in with LDAP.** Redash [has that](https://github.com/getredash/redash/blob/v26.9.0/redash/authentication/ldap_auth.py), and Plotgres does not.
- **you use its Sankey or sunburst charts, or word clouds.** Plotgres has none of them.
- **you want an open-source licence.** Redash has the [BSD licence](https://github.com/getredash/redash/blob/v26.9.0/LICENSE). Plotgres is source-available: free to use, and not to be sold.
- **you want something that many people have used for years.** Redash exists since 2013, and Plotgres since December 2026. Nobody from outside has audited the security of Plotgres.

**If you stay**, choose the version of the image yourself. The tag `latest` of `redash/redash` [was last changed in 2019](https://hub.docker.com/r/redash/redash/tags).

## Try Plotgres if

- your data is in PostgreSQL 14 or later, in one database or several
- some of your colleagues want to ask without SQL
- you want one container to look after, and not several with a queue

## What is different

| | Plotgres | Redash |
|---|---|---|
| Sources | PostgreSQL 14 and later | [More than 35 kinds](https://github.com/getredash/redash/blob/v26.9.0/README.md#supported-data-sources) |
| Runs as | One container and PostgreSQL | [Server, scheduler, workers, Redis, PostgreSQL and nginx](https://github.com/getredash/setup/blob/master/data/compose.yaml) |
| Memory | 39 MB when idle, [as we measured it](bi-tool-memory.md) | 3,169 MB when idle in the same measurement. The makers ask for [4 GB](https://redash.io/help/open-source/setup) |
| Questions without SQL | Yes | No |
| Sign-in with SAML | Yes | [Yes](https://redash.io/help/user-guide/users/authentication-options) |
| Sign-in with OpenID Connect | Yes | Google. [Others are merged](https://github.com/getredash/redash/pull/6783), but not in a release yet |
| Who may do what | Results only, also the query builder, or also SQL, for each connection | [View existing queries and their results, or also run new ones](https://redash.io/help/user-guide/users/permissions-groups), for each source and group |
| Each person sees only their own rows | Yes, with [policies in PostgreSQL](row-level-security.md) and [their limits](row-level-security.md#with-plotgres) | Not found |
| Share a dashboard without an account | [Public link](../sharing.md), or [signed for each customer](embed-customer-dashboards.md) | [Secret link](https://redash.io/help/user-guide/dashboards/sharing-dashboards) |
| Dashboards by email | [Yes](sql-reports-by-email.md) | [Not yet](https://github.com/getredash/redash/issues/14) |
| Values in a query | Sent apart from the SQL, so nobody can put SQL into them | Checked by their type, and [written into the text of the query](https://github.com/getredash/redash/blob/v26.9.0/redash/models/parameterized_query.py). [Free text needs full access to the source](https://redash.io/help/user-guide/querying/query-parameters) |

*Not found* means that we found nothing about it in the documentation or the code, not that the makers say no. [Is it for you?](../who-it-is-for.md#compared-with-others) compares more products, and has [what Plotgres is missing](../who-it-is-for.md#who-its-not-for).

![A question in Plotgres. The tables of the database are on the left, the SQL with a parameter for the first day is above, and a line chart of orders per month is below.](../images/question-light.webp)

## How your queries change

The import does this for you, and writes the end of a period in a slightly different way. By hand, it looks like this:

| In Redash | In Plotgres |
|---|---|
| `WHERE country = '{{ country }}'` | `WHERE country = {{country}}`, without the quotes |
| `WHERE name LIKE '%{{ name }}%'` | `WHERE name LIKE '%' \|\| {{name}} \|\| '%'` |
| `WHERE country IN ({{ countries }})` | `WHERE country = ANY({{countries}})` |
| `WHERE day >= '{{ range.start }}' AND day <= '{{ range.end }}'` | `WHERE day >= {{range.start}} AND day < {{range.end}}`, because the end is the first day after the period |

A parameter cannot be the name of a table or a column in Plotgres. The import skips such queries, and names them.

## Move step by step

Both can run side by side on the same database, and the import only reads Redash.

1. [Install Plotgres](../installation.md) beside it, and give it [a database user that can only read](../security.md#a-read-only-role-for-your-data).
2. In Redash, copy the API key of an administrator from their profile.
3. In Plotgres, open **Library**, its menu, and **Import from Metabase or Redash**. Nothing is imported yet. A report says for each query and dashboard whether it stays the same, changes or is skipped.
4. Import, enter the passwords of the connections, and compare the numbers that matter.
5. Make the alerts and schedules again, and turn them off in Redash.

People, their access and secret links do not come along either. [What the import keeps, in detail](../import.md).
