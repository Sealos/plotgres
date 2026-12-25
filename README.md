# Plotgres

Simply PostgreSQL analytics.

Plotgres is a lightweight, self-hosted business intelligence platform for teams that use PostgreSQL. It runs as one application container and one PostgreSQL database.

![A dashboard in Plotgres with invented data of a shop.](docs/images/dashboard-light.webp)

You build a question from a table, or write it in SQL, draw the answer as a chart, and put it on a dashboard. Questions can run on a schedule, alerts tell people by email, in Slack or Microsoft Teams, or other programs with a webhook, when a result needs attention, and reports send them a whole dashboard. If you allow it, a public link shows a dashboard to people without an account, and programs fetch results with an [API](docs/public-api.md). You decide for each person what they may do with each database.

**Status:** young, with [releases](https://github.com/Sealos/plotgres/releases). [Make backups](docs/installation.md#back-up). The [roadmap](docs/roadmap.md#what-is-missing) says what is missing.

- [Try it in your browser](https://sealos.github.io/plotgres/demo/), with the data of an invented shop and nothing to install
- [Installation](docs/installation.md), with Docker, as [one program](docs/installation.md#without-docker), or on [Kubernetes](docs/kubernetes.md), also with [Terraform](docs/terraform.md)
- [Getting started](docs/getting-started.md), from a new installation to a dashboard
- [Daily use](docs/daily-use.md): questions without SQL, charts, filters, folders, schedules, alerts and reports
- [Move from Metabase or Redash](docs/import.md): import connections, questions and dashboards
- [Keep content in files](docs/files.md): dashboards and settings in a git repository, applied by a pipeline
- [Combine databases](docs/combine-databases.md): tables of several databases in one question
- [Share a dashboard](docs/sharing.md), also with people who have no account, or inside of another site
- [Show each customer their own data](docs/embedding.md) in your site, with signed tokens
- [Configuration](docs/configuration.md), with email, Slack, Microsoft Teams and [webhooks](docs/webhooks.md), and [sign-in with Google, Microsoft, OpenID Connect or SAML](docs/sign-in.md)
- [Security](docs/security.md), before you connect a database that matters
- [Development](docs/development.md), to work on it

The same documentation is on the website: <https://sealos.github.io/plotgres/>.

## Licence

Plotgres is source-available under the [Apache License 2.0 with the Commons Clause](LICENSE). You can use, copy, modify and share it, including inside a company. You cannot sell it, or sell a product or service whose value comes substantially from it. This summary is not a substitute for the licence text.
