# Plotgres

Simply PostgreSQL analytics.

Dashboards, questions and alerts for your PostgreSQL, on your own server. Use the visual query builder or write SQL, draw the answer as a chart, and share it with your team.

- **Small.** One container, a download of 14 MB, and one PostgreSQL database. When idle it needs about 40 MB of memory, where Metabase needed 1.6 GB [in the same benchmark](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-26T0040-50c48ea), mostly [because we gave it a heap of 2 GB](docs/benchmarks.md), as it advises.
- **Everything is included, for free.** Sign-in with OpenID Connect and SAML, two-factor authentication, signed embedding without our branding, row-level security of PostgreSQL, an audit log, version history and Git sync. There is no paid edition.

![A dashboard in Plotgres with sample data of a shop.](https://sealos.github.io/plotgres/images/dashboard-light.webp)

With a question from the visual query builder, [drill down](docs/daily-use.md#drill-down): press the chart to see the rows behind a value, or [what changed](docs/daily-use.md#what-changed) since last month. Questions can run on a schedule, alerts tell people by email, in Slack or Microsoft Teams, or other programs with a webhook, when a result needs attention, and reports send them a whole dashboard, by email with embedded chart images. A dashboard can also be [printed or saved as a PDF](docs/daily-use.md#print-or-save-as-pdf). If you allow it, a public link shows a dashboard to people without an account, and programs fetch results with an [API](docs/public-api.md). You decide for each person what they may do with each database, and an administrator can [look at Plotgres as someone else](docs/security.md#see-plotgres-as-somebody-else).

If you set up a language model, the [AI SQL assistant](docs/daily-use.md#ai-sql-assistant) helps to write SQL. Your programs can [send events](docs/daily-use.md#event-markers), such as releases, which appear as vertical markers on your charts.

Row-level security [has a limit](docs/security.md#tell-the-database-who-runs-a-query) for people who write SQL. It is much harder to get around once your database [checks who asks](docs/security.md#let-the-database-check-it).

**Is it for you?** Plotgres reads only PostgreSQL, you run it yourself, and it is new: nobody from outside has audited it. [Who it's for, who it's not for, and how it compares](docs/who-it-is-for.md).

- [Try it in your browser](https://sealos.github.io/plotgres/demo/), with the data of a sample shop and nothing to install
- [Installation](docs/installation.md), with Docker, as [one program](docs/installation.md#without-docker), on [Kubernetes](docs/kubernetes.md), also with [Terraform](docs/terraform.md), or [inside a Node.js application](docs/node.md)
- [Getting started](docs/getting-started.md), from a new installation to a dashboard
- [Daily use](docs/daily-use.md): the visual query builder, charts, maps, funnels and retention, filters, folders, schedules, alerts and reports
- [Move from Metabase or Redash](docs/import.md): import connections, questions and dashboards
- [Git sync](docs/files.md): dashboards as code, in a git repository and applied by a pipeline
- [Combine databases](docs/combine-databases.md): tables of several databases in one question
- [Share a dashboard](docs/sharing.md), also with people who have no account, or embedded in another site
- [Signed embedding](docs/embedding.md): show each customer their own data in your site
- [Configuration](docs/configuration.md), with email, Slack, Microsoft Teams and [webhooks](docs/webhooks.md), and [sign-in with Google, Microsoft, OpenID Connect or SAML](docs/sign-in.md)
- [Security](docs/security.md), before you connect a database that matters
- [Guides](docs/guides) for questions about PostgreSQL that you may have anyway: retention, row-level security, alerts, reports by email, dashboards for customers and an MCP server
- [Development](docs/development.md), to work on it, and [how to contribute](CONTRIBUTING.md)

The same documentation is on the website: <https://sealos.github.io/plotgres/>.

## Licence

Plotgres is source-available under the [Apache License 2.0 with the Commons Clause](LICENSE). You can use, copy, modify and share it, including inside a company. You cannot sell it, or sell a product or service whose value comes substantially from it. This summary is not a substitute for the licence text. [Some questions, answered plainly](docs/who-it-is-for.md#the-licence-in-plain-words).
