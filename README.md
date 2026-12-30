# Plotgres

Simply PostgreSQL analytics.

Plotgres is a self-hosted analytics tool for PostgreSQL. Build a query visually or write SQL, turn the result into a chart, put it on a dashboard and share it with your team.

It runs as one container with a 15 MB image and needs one PostgreSQL database for its own data. When idle, it uses about 40 MB of memory. Metabase used 1.6 GB [in the same benchmark](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/2026-12-26T0040-50c48ea), [with a 2 GB heap](docs/benchmarks.md).

There is no paid edition. Sign-in with OpenID Connect and SAML, two-factor authentication, row-level security, signed embedding without our branding, an audit log, version history and Git sync are all included.

[Try the demo](https://plotgres.com/demo/) in your browser, or [install it](docs/installation.md) with Docker.

![A dashboard in Plotgres with sample data of a shop.](https://plotgres.com/images/dashboard-light.webp)

## What you can do

- Click a chart to [drill down](docs/daily-use.md#drill-down) to the rows behind it, or to see [what changed](docs/daily-use.md#what-changed) since last month.
- Run questions on a schedule, and get an [alert](docs/daily-use.md#alerts) by email, in Slack or Microsoft Teams, or through a [webhook](docs/webhooks.md) when a result needs attention.
- Send whole dashboards as [reports](docs/daily-use.md#reports), or [save them as a PDF](docs/daily-use.md#print-or-save-as-pdf).
- [Share a dashboard](docs/sharing.md) with a public link, or [embed it in your product](docs/embedding.md) so that each customer sees their own data.
- Set what each person can do with each database, and use [row-level security](docs/security.md#tell-the-database-who-runs-a-query) to decide which rows they see.
- Mark releases and other [events](docs/daily-use.md#event-markers) on your charts.
- Connect your own scripts and AI applications through the [API and the MCP server](docs/public-api.md).
- Write SQL with the help of a language model, if you [set one up](docs/daily-use.md#ai-sql-assistant).

Plotgres only works with PostgreSQL, and you run it yourself. [Is it for you?](docs/who-it-is-for.md) lists what is missing and compares it with Metabase, Redash, Superset, Grafana and Lightdash.

## Documentation

You can read it here or at [plotgres.com](https://plotgres.com/).

- **Install:** [Docker](docs/installation.md), [a single binary](docs/installation.md#without-docker), [Kubernetes](docs/kubernetes.md), [Terraform](docs/terraform.md), or inside an application in [Node.js](docs/node.md) or [Go](docs/go.md)
- **Use:** [Getting started](docs/getting-started.md), [daily use](docs/daily-use.md), [an example of every chart](docs/chart-examples.md), [combining databases](docs/combine-databases.md), [dashboards as code](docs/files.md), and [importing from Metabase or Redash](docs/import.md)
- **Run:** [Configuration](docs/configuration.md), [sign-in](docs/sign-in.md), and [security](docs/security.md), which you should read before you connect a production database
- **Guides:** [retention in SQL, row-level security, alerts, email reports and more](docs/guides)
- **Contribute:** [Development](docs/development.md) and [how to contribute](CONTRIBUTING.md)

## Licence

Plotgres is source-available under the [Apache License 2.0 with the Commons Clause](LICENSE). You can use, copy, modify and share it, including inside a company. You can't sell it, or sell a product or service whose value comes substantially from it. The licence text is what counts, and [this page](docs/who-it-is-for.md#the-licence-in-plain-words) answers common questions about it.
