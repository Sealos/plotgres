# Plotgres

Simply PostgreSQL analytics.

Dashboards, questions and alerts for your PostgreSQL, on your own server. Click a question together or write SQL, draw the answer as a chart, and share it with your team. It runs as one container and one PostgreSQL database.

![A dashboard in Plotgres with invented data of a shop.](https://sealos.github.io/plotgres/images/dashboard-light.webp)

With a question that you clicked together, press the chart to see the rows behind a value, or [what changed](docs/daily-use.md#what-changed) since last month. Questions can run on a schedule, alerts tell people by email, in Slack or Microsoft Teams, or other programs with a webhook, when a result needs attention, and reports send them a whole dashboard, by email with pictures of its charts. A dashboard can also be [printed or saved as a PDF](docs/daily-use.md#print-or-save-as-pdf). If you allow it, a public link shows a dashboard to people without an account, and programs fetch results with an [API](docs/public-api.md). You decide for each person what they may do with each database, and an administrator can [look at Plotgres as somebody else](docs/security.md#see-plotgres-as-somebody-else).

If you set up a language model, it [helps to write SQL](docs/daily-use.md#help-with-sql). Your programs can [send events](docs/daily-use.md#events), such as releases, which stand as lines on the charts.

**Everything is in one edition:** sign-in with OpenID Connect and SAML, row-level security, dashboards in your own site, an audit log and earlier versions. Row-level security [has a limit](docs/security.md#tell-the-database-who-runs-a-query) for people who write SQL. It is much harder to get around once your database [checks who asks](docs/security.md#let-the-database-check-it).

**Is it for you?** Plotgres reads only PostgreSQL, you run it yourself, and it is young: nobody from outside has audited it. [For whom it is, for whom not, and how it compares](docs/who-it-is-for.md). [Make backups](docs/installation.md#back-up).

- [Try it in your browser](https://sealos.github.io/plotgres/demo/), with the data of an invented shop and nothing to install
- [Installation](docs/installation.md), with Docker, as [one program](docs/installation.md#without-docker), or on [Kubernetes](docs/kubernetes.md), also with [Terraform](docs/terraform.md)
- [Getting started](docs/getting-started.md), from a new installation to a dashboard
- [Daily use](docs/daily-use.md): questions without SQL, charts, maps, funnels and cohorts, filters, folders, schedules, alerts and reports
- [Move from Metabase or Redash](docs/import.md): import connections, questions and dashboards
- [Keep content in files](docs/files.md): dashboards and connections in a git repository, applied by a pipeline
- [Combine databases](docs/combine-databases.md): tables of several databases in one question
- [Share a dashboard](docs/sharing.md), also with people who have no account, or inside of another site
- [Show each customer their own data](docs/embedding.md) in your site, with signed tokens
- [Configuration](docs/configuration.md), with email, Slack, Microsoft Teams and [webhooks](docs/webhooks.md), and [sign-in with Google, Microsoft, OpenID Connect or SAML](docs/sign-in.md)
- [Security](docs/security.md), before you connect a database that matters
- [Development](docs/development.md), to work on it, and [how to contribute](CONTRIBUTING.md)

The same documentation is on the website: <https://sealos.github.io/plotgres/>.

## Licence

Plotgres is source-available under the [Apache License 2.0 with the Commons Clause](LICENSE). You can use, copy, modify and share it, including inside a company. You cannot sell it, or sell a product or service whose value comes substantially from it. This summary is not a substitute for the licence text. [Some questions, answered plainly](docs/who-it-is-for.md#the-licence-in-plain-words).
