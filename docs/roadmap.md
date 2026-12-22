# Roadmap

Plotgres is an early version without a release. You can connect databases, ask questions in SQL, draw charts, make dashboards, and decide who may use what. [Getting started](getting-started.md) shows it.

## What is missing

These are the limits that you will notice first. There are no dates.

- **You need SQL to ask a question.** The visual query builder has no screens yet ([#12](https://github.com/Sealos/plotgres/issues/12)).
- **Charts have few settings.** You cannot group by a column, or change the legend and the labels ([#13](https://github.com/Sealos/plotgres/issues/13)).
- **Dashboards have no filters** ([#14](https://github.com/Sealos/plotgres/issues/14)), and cannot be shared with someone who has no account ([#15](https://github.com/Sealos/plotgres/issues/15)).
- **The history of queries is never cleaned up**, and administrators have no page for the queries of others ([#17](https://github.com/Sealos/plotgres/issues/17)).
- **There is no email** ([#31](https://github.com/Sealos/plotgres/issues/31)). You hand over the links for new users and forgotten passwords yourself.
- **There are no schedules** ([#30](https://github.com/Sealos/plotgres/issues/30)) **and no alerts** ([#33](https://github.com/Sealos/plotgres/issues/33)).
- **The security review has not happened yet** ([#22](https://github.com/Sealos/plotgres/issues/22)).

## Milestones

Each milestone ends with something that can be demonstrated and tested on its own. Work is tracked in [#1](https://github.com/Sealos/plotgres/issues/1).

| Milestone | State | Issues | Done when |
|---|---|---|---|
| **M0 Foundations** | done | [#2](https://github.com/Sealos/plotgres/issues/2), [#3](https://github.com/Sealos/plotgres/issues/3), [#4](https://github.com/Sealos/plotgres/issues/4), [#5](https://github.com/Sealos/plotgres/issues/5) | The stack is chosen from measurements. The container starts, migrates its database and serves the web app. CI is green. |
| **M1 Vertical slice** | done | [#6](https://github.com/Sealos/plotgres/issues/6), [#7](https://github.com/Sealos/plotgres/issues/7), [#8](https://github.com/Sealos/plotgres/issues/8), [#9](https://github.com/Sealos/plotgres/issues/9) | A browser test signs in, connects a database, runs and cancels SQL, charts the result and sees it on a dashboard. |
| **M2 Explore** | SQL is done, the visual builder is not | [#10](https://github.com/Sealos/plotgres/issues/10), [#11](https://github.com/Sealos/plotgres/issues/11), [#12](https://github.com/Sealos/plotgres/issues/12) | A person who does not know SQL answers a grouped, joined question. A person who does has autocomplete, parameters, export and plans. |
| **M3 Visualize** | started | [#13](https://github.com/Sealos/plotgres/issues/13), [#14](https://github.com/Sealos/plotgres/issues/14), [#15](https://github.com/Sealos/plotgres/issues/15) | A filtered, auto-refreshing dashboard with every chart type works on a phone and through a revocable public link. |
| **M4 Administer** | started: users and access | [#16](https://github.com/Sealos/plotgres/issues/16), [#17](https://github.com/Sealos/plotgres/issues/17), [#18](https://github.com/Sealos/plotgres/issues/18) | Every route is tested against every role and access level. Administrators can see what happened and what is running. |
| **M5 Ship** | started: images, Helm chart, documentation | [#19](https://github.com/Sealos/plotgres/issues/19), [#20](https://github.com/Sealos/plotgres/issues/20), [#21](https://github.com/Sealos/plotgres/issues/21), [#22](https://github.com/Sealos/plotgres/issues/22) | Benchmarks are published, the security review is closed and a stranger can install Plotgres from the documentation. |

## Order of work

The permission rules in the [domain model](domain-model.md) are enforced from the first endpoint in M1. Issue #16 completes them with grants, screens and the exhaustive route test; it does not add security afterwards.

M1 is built in order: authentication, connections, query execution, then the interface. From M2, the issues of a milestone can be built in parallel, because each owns its own backend module and screens.

Memory is measured from M1, so a regression is found when it appears and not in M5.
