# Roadmap

The first release of Plotgres is version 0.1. You can connect databases, ask questions in SQL, draw charts, make dashboards, and decide who may use what. [Getting started](getting-started.md) shows it.

## What is missing

These are the limits that you will notice first.

- **You need SQL to ask a question.** The visual query builder has no screens yet ([#12](https://github.com/Sealos/plotgres/issues/12)).
- **Charts have few settings.** You cannot group by a column, or change the legend and the labels ([#13](https://github.com/Sealos/plotgres/issues/13)).
- **Dashboards have no filters** ([#14](https://github.com/Sealos/plotgres/issues/14)), and cannot be shared with someone who has no account ([#15](https://github.com/Sealos/plotgres/issues/15)).
- **There is no email** ([#31](https://github.com/Sealos/plotgres/issues/31)). You hand over the links for new users and forgotten passwords yourself.
- **There are no schedules** ([#30](https://github.com/Sealos/plotgres/issues/30)) **and no alerts** ([#33](https://github.com/Sealos/plotgres/issues/33)).
- **The security review has not happened yet** ([#22](https://github.com/Sealos/plotgres/issues/22)).

## Planned

- Email and Slack messages when a number changes, and reports on a schedule
- Sign-in with Google, Microsoft, OpenID Connect and SAML
- Folders and tags for questions and dashboards
- Dashboards inside other websites
- Another name for the schema where Plotgres keeps its data

Everything that is planned is in the [issues](https://github.com/Sealos/plotgres/issues). Your own wishes are welcome there.
