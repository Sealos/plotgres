# Roadmap

You can connect databases, ask questions with or without SQL, draw charts, make dashboards with filters, keep all of it in folders, run questions on a schedule, send alerts and reports by email or to Slack, show a dashboard to people without an account, let programs and AI applications use [an API](public-api.md), and decide who may use what. [Getting started](getting-started.md) and [Daily use](daily-use.md) show it. People sign in with a password, or with a provider that uses OpenID Connect or SAML, whose groups can decide about roles and access.

## What is missing

These are the limits that you will notice first.

- **Tables** have no formats, colours or links, and there is no export to Excel ([#108](https://github.com/Sealos/plotgres/issues/108)).
- **A click on a chart** does not lead further ([#109](https://github.com/Sealos/plotgres/issues/109)).
- **Charts** have no second axis and no goal line ([#111](https://github.com/Sealos/plotgres/issues/111)), and there are no maps ([#134](https://github.com/Sealos/plotgres/issues/134)).
- **Without SQL**, you can calculate only with numbers, not with dates, and a question can only start from another one that was built too ([#127](https://github.com/Sealos/plotgres/issues/127)).
- **Access** is given to each person, or by the groups of a sign-in provider. There are no groups in Plotgres itself ([#113](https://github.com/Sealos/plotgres/issues/113)).
- **Embedding** shows the same to everybody who has the link. It cannot show each of your customers their own rows ([#39](https://github.com/Sealos/plotgres/issues/39)).
- **Nothing is imported** from Metabase or Redash ([#42](https://github.com/Sealos/plotgres/issues/42)).

## Planned

Everything that is planned is in the [issues](https://github.com/Sealos/plotgres/issues). Your own wishes are welcome there.
