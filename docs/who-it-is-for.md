# Is it for you?

Plotgres is for people who have their data in PostgreSQL and want to look at it together: a developer whose colleagues ask for numbers, a small company with an application of its own, or a team that shows its customers their figures.

## It fits if

- your data is in PostgreSQL 14 or later, in one database or in several
- you want to run it yourself, on a small server or on Kubernetes
- some of you write SQL, and others want to click a question together or only look at dashboards
- each person should see only what they may, down to single rows

## It does not fit if

- your data is in MySQL, a warehouse such as BigQuery or Snowflake, or files. Plotgres reads only PostgreSQL.
- nobody can look after a server. There is no hosted Plotgres.
- you need a data model in code, with metrics that are defined once for all questions
- you need something that many others have used for years, or that somebody from outside has audited. Plotgres is young, and has neither.
- you want to sell it, or a service that is mostly Plotgres. See [the licence](#the-licence-in-plain-words).

These things are missing too, and you may expect them:

- Without SQL, you can calculate only with numbers, not with dates. A question can only start from another one that was built without SQL too.
- There are no funnels, gauges, box plots or maps of regions.
- Reports by email have tables and small charts made of characters, and no pictures.

## Everything is in one edition

There is no paid edition, no key to enter, and no limit on people. These are included, which you may know as paid features of other products:

- sign-in with Google, Microsoft, any [OpenID Connect](sign-in.md) provider or [SAML](sign-in.md#saml), with roles and groups from there
- [row-level security](security.md#tell-the-database-who-runs-a-query): Plotgres tells your database who is asking, and your own policies decide which rows come back. **It has a limit:** whoever writes SQL can pretend to be somebody else, until the owner of the database runs the SQL with which [the database checks it](security.md#let-the-database-check-it).
- [dashboards in your own site](embedding.md), where each customer sees only their own rows
- [earlier versions](daily-use.md#earlier-versions), an [audit log](security.md#what-is-recorded) and the history of all queries
- an [API and an MCP server](public-api.md) for other programs and AI applications

<!-- comparison -->

## Coming from Metabase or Redash

Plotgres [imports](import.md) connections, questions, charts, dashboards and filters, and first shows a report of what will be different. You have to do these by hand:

- enter the passwords of the connections again, and their SSH tunnels and certificates
- invite the people, and give them access
- make alerts, reports, schedules and public links again
- write the queries again that the report names as skipped, for example those with a condition in the SQL
- compare the numbers that matter

Both can run side by side until you are sure, because the other product is only read. What you built there without SQL becomes a question in SQL here.

## The licence in plain words

Plotgres is source-available: you can read, use and change all of its code, but not sell it. The licence is the [Apache License 2.0 with the Commons Clause](https://github.com/Sealos/plotgres/blob/master/LICENSE). These answers are how the maker understands it. They are no legal advice, and the text of the licence decides.

| May I… | |
|---|---|
| use it in my company, for free? | Yes, also to make money with what you learn from it. The number of people does not matter |
| change it, and keep the changes to myself? | Yes |
| pass on a copy, changed or not? | Yes, free of charge and with the licence |
| show dashboards to my customers, inside of my own product? | Yes, if your product is something else and the dashboards are a part of it. No, if what they pay for is mainly Plotgres |
| run it for others and charge for that? | No |
| charge for installing or supporting it? | No, not without permission. That is stricter than for many other programs |
| run it on a server that I rent? | Yes. You pay for the server, not for Plotgres |

If you are not sure, or need a permission, [ask](https://github.com/Sealos/plotgres/issues) before you build on it.

## Who makes it

Plotgres is made by [Sealos](https://github.com/Sealos), who also holds the rights. There is no paid support. Its code, [tests](development.md), [decisions](https://github.com/Sealos/plotgres/tree/master/docs/adr) and [measurements](benchmarks.md) are public, so you can judge it for yourself.

A mistake or a wish goes to the [issues](https://github.com/Sealos/plotgres/issues), and a security hole to the [private form](security.md#report-a-vulnerability).
