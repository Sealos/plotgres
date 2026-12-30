# An alternative to Redash for PostgreSQL

<!--
title: A Redash alternative for PostgreSQL: when it fits
description: Compare Redash and Plotgres on data sources, features, sign-in and memory. See how SQL parameters change, and how to import your queries and dashboards.
-->

If all your data is in PostgreSQL, you can probably replace Redash with Plotgres. You still write SQL and share the results on dashboards, and colleagues who don't know SQL get a visual query builder. You can import your queries and dashboards from Redash.

We make Plotgres and are not affiliated with Redash. This comparison covers Redash 26.9.

## Stay with Redash if

- you also have data outside PostgreSQL. Redash supports [more than 35 data sources](https://github.com/getredash/redash/blob/v26.9.0/README.md#supported-data-sources). It can also query [the results of other queries](https://github.com/getredash/redash/blob/v26.9.0/redash/query_runner/query_results.py), and run [Python](https://github.com/getredash/redash/blob/v26.9.0/redash/query_runner/python.py) if an administrator [turns it on](https://github.com/getredash/redash/blob/v26.9.0/redash/settings/__init__.py). Plotgres works only with PostgreSQL, although one query can use [several databases](../combine-databases.md).
- you send alerts to PagerDuty, Discord, Mattermost or another [Redash destination](https://github.com/getredash/redash/tree/v26.9.0/redash/destinations) that Plotgres doesn't have. Plotgres supports email, Slack, Microsoft Teams and webhooks.
- you need [sign-in with LDAP](https://github.com/getredash/redash/blob/v26.9.0/redash/authentication/ldap_auth.py), which Plotgres doesn't have.
- you rely on Sankey charts, sunburst charts or word clouds. Plotgres has none of them.
- you want an open-source licence. Redash uses the [BSD licence](https://github.com/getredash/redash/blob/v26.9.0/LICENSE). Plotgres is source-available: you can use it for free, but not sell it.

If you stay, pin a version of the Docker image. The `latest` tag of `redash/redash` [was last updated in 2019](https://hub.docker.com/r/redash/redash/tags).

## Try Plotgres if

- your data is in PostgreSQL 14 or later, in one database or several
- some of your colleagues don't write SQL
- you'd rather run one container than a server, workers and Redis

## What is different

| | Plotgres | Redash |
|---|---|---|
| Data sources | PostgreSQL 14 and later | [More than 35](https://github.com/getredash/redash/blob/v26.9.0/README.md#supported-data-sources) |
| Runs as | One container and PostgreSQL | [Server, scheduler, workers, Redis, PostgreSQL and nginx](https://github.com/getredash/setup/blob/master/data/compose.yaml) |
| [Memory when idle](bi-tool-memory.md) | 39 MB | 3,169 MB. Redash recommends a server with [4 GB](https://redash.io/help/open-source/setup) |
| Visual query builder | Yes | No |
| Sign-in with SAML | Yes | [Yes](https://redash.io/help/user-guide/users/authentication-options) |
| Sign-in with OpenID Connect | Yes | Google only. [Support for other providers](https://github.com/getredash/redash/pull/6783) is merged but not released yet |
| Access levels | Per connection: view results, use the query builder too, or write SQL as well | Per data source and group: [view existing queries and their results, or run new ones too](https://redash.io/help/user-guide/users/permissions-groups) |
| Each person sees only their own rows | Yes, with [policies in PostgreSQL](row-level-security.md). These connections [can't have schedules, alerts, reports, public links or signed embedding](row-level-security.md#with-plotgres) | Not documented |
| Share a dashboard without an account | [Public link](../sharing.md), or [signed embedding](embed-customer-dashboards.md) with a filter for each customer | [Secret link](https://redash.io/help/user-guide/dashboards/sharing-dashboards) |
| Dashboards by email | [Yes](sql-reports-by-email.md) | [No](https://github.com/getredash/redash/issues/14) |
| Query parameters | Sent to PostgreSQL separately from the SQL, which prevents SQL injection | Checked by type, then [inserted into the text of the query](https://github.com/getredash/redash/blob/v26.9.0/redash/models/parameterized_query.py). [Text parameters need full access to the data source](https://redash.io/help/user-guide/querying/query-parameters) |

*Not documented* means that we found no mention of it in Redash's documentation or code. [Is it for you?](../who-it-is-for.md#compared-with-others) compares more products and lists [what Plotgres is missing](../who-it-is-for.md#who-its-not-for).

![A question in Plotgres. The tables of the database are on the left, the SQL with a parameter for the first day is above, and a line chart of orders per month is below.](../images/question-light.webp)

## How your queries change

When you import queries from Redash, Plotgres converts their parameters. If you copy a query by hand, change them yourself:

| In Redash | In Plotgres |
|---|---|
| `WHERE country = '{{ country }}'` | `WHERE country = {{country}}`, without the quotes |
| `WHERE name LIKE '%{{ name }}%'` | `WHERE name LIKE '%' \|\| {{name}} \|\| '%'` |
| `WHERE country IN ({{ countries }})` | `WHERE country = ANY({{countries}})` |
| `WHERE day >= '{{ range.start }}' AND day <= '{{ range.end }}'` | `WHERE day >= {{range.start}} AND day < {{range.end}}`. In Plotgres, `range.end` is the day after the last day of the range |

For date ranges, the import keeps the `<=` and replaces the end with `({{range.end}}::date - 1)`, which covers the same days.

You can't use a parameter as a table or column name in Plotgres. The import skips queries that do, and lists them in its report.

## Move step by step

You can run both side by side on the same database, because the import only reads from Redash and changes nothing there. You need to be an administrator in Redash and in Plotgres.

1. [Install Plotgres](../installation.md) and create [a read-only database role](../security.md#a-read-only-role-for-your-data) for it.
2. In Redash, open the menu with your name, then **Edit Profile**, and copy the **API Key**.
3. In Plotgres, open **Library**, then the menu with the three dots, and choose **Import from Metabase or Redash**. Choose Redash, enter its address and the key, then press **Preview import**. The Plotgres server must be able to reach that address. Use HTTPS if you can, because plain HTTP exposes the key on the network.
4. Read the report. Nothing is imported yet, and you can see which queries and dashboards stay the same, change or are skipped.
5. Press **Import**, then enter the database passwords in the new connections. Everything goes into your personal folder unless you choose a team folder.
6. Compare the results with Redash, starting with the numbers you rely on.
7. Set up your alerts and schedules again in Plotgres, and turn them off in Redash.

Users, their permissions and secret links are not imported either, so set them up again. The [import guide](../import.md) covers everything that is converted, changed or left out, and how to import again.
