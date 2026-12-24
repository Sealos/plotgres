# 41. Import from Metabase and Redash

Status: accepted

## Context

A team that has a hundred queries somewhere else does not type them again. What they have is SQL with parameters, charts, and dashboards with filters. Both products have ideas that Plotgres does not have, or has in another form. An import that is silent about these does harm: a number that is wrong looks like one that is right.

## How the data gets here

**Plotgres reads the API of the other product, with a key that an administrator enters for one import.**

| | API with a key | A file from their export or a script | Their database |
|---|---|---|---|
| Who can do it | Whoever administers the other product: both make a key in their settings | Metabase exports only in its paid versions, Redash not at all. A script needs a shell, and somebody who trusts it | Whoever has access to that database, and it is often a file inside of a container |
| Passwords of databases | Neither API ever gives them | Neither | Are in it, encrypted or not |
| When the product changes | The API changes seldom | The script has to use the same API | The tables change with most versions |
| SQL of what was made without SQL | Metabase writes it on request | Only if the script asks for it | Not there |
| Needs a way from Plotgres to the other product | Yes | No | Yes |

- **The key is never stored**, not logged, and in no answer. The browser keeps it while the page is open and sends it twice: for the dry run and for the import.
- **No password and no code of a second factor.** The rule of [36](0036-safer-sign-in-and-connections.md) is for what lets somebody in later without a sign-in. An import makes no such thing: it has private questions, and connections without a password that only administrators may use.
- **Only administrators** can import, because the address is one that the server then opens. [The rules for outbound connections](0008-outbound-connections.md) hold: the same dialer, the list of allowed hosts, addresses that are always refused, no redirects and no proxy. A new address counts for the same limit as the test of a connection. No answer of the other side is quoted in an error, so the import is no way to read internal pages.
- **The other product is only read.** All requests are `GET`, with one exception: Metabase compiles a question to SQL at `POST /api/dataset/native`. That runs nothing and stores nothing.
- Without TLS, the key can be read on the way. This is allowed, because many run the other product beside Plotgres in one network, and the page says it.
- **A file** would help where Plotgres cannot reach the other product. What converts does not know where the answers came from, so a file with them can be added.

## A dry run, and then exactly that

- Both read everything and make the same plan. The plan has a fingerprint, over all that is written and all that was decided. The import sends the one that the person saw. If the other product or Plotgres has changed since, the fingerprint is another one, and the import refuses and asks to look again. So nothing about it has to be stored between the two.
- The import is one transaction. It is complete, or nothing happened.
- For each question and dashboard, the report says whether it is converted, approximated or skipped, why, and what to do by hand. *Approximated* also means everything of which the import cannot know whether it still gives the same.
- What would run and give other numbers without an error is skipped, and not approximated.

## Doing it twice

`imported_items` has for each thing the installation, its identifier there, and what it became here. An installation of Metabase has an identifier of its own. One of Redash has none, so its address counts, and the administrator can say that a new address is an earlier installation.

| Since the last import | What happens |
|---|---|
| Nothing changed there | Nothing |
| Changed there, not here | It is updated |
| Changed here | It stays. The person can choose to overwrite it |
| In the archive or deleted here | It stays so. What was deleted can be chosen to come again |

- Whether it changed there is a hash of what the conversion gives. So a version of Plotgres that converts more also updates what was imported before.
- Whether it changed here is its version. Moving it, its tags and its owner do not count.
- What was deleted there stays here. Nothing is ever deleted by an import.
- Cards and filters keep their identifiers in an update, because public links, embeds and reports refer to them. Metabase has an identifier for each filter, so one with a new name stays the same. Redash does not. There the name counts, and for a new name on which parameters of which questions the filter acts, if only one of the same type is left that could be it.
- **A signature is worth more than an identity.** A signed filter of an embed ([ADR 40](0040-signed-embedding.md)) decides whose rows a visitor sees. An editor who connects it anew has that on the screen. An import brings what somebody did elsewhere, who knows nothing of the embed: the same identifier can act on another column now. So after an import, the signature ends unless each card and list on which the filter acted, and that is still there, asks the same as before: the same connection, and the same SQL with the signed parameter in the same places and of the same type. One such card has to be left. Nobody can tell what a change of SQL means, so each one ends it, but for comments, spaces, and the names of parameters, which follow those of the filters. This is also so for a dashboard that only shows an imported question. A new card with the filter is shown as before, and the report asks to look at it.
- **What an update ends is found by doing it.** The dry run makes the updates in its transaction, looks before and after with the code of a [restored version](0039-versions.md), and takes everything back. A list of rules beside it would forget one. New dashboards, and new questions that no update needs, are left out of that. The fingerprint has these sentences too, and the import compares them once it has done its work: somebody can have made a public link meanwhile.

## Who sees what is imported

- **Everything is private to the administrator at first**, unless they choose the folders of the team. Then they can look at it, and run the import again with the folders of the team: what is still private because of the import moves there.
- **A new connection gives nobody access** but administrators. It has no SSH tunnel either, because one is never stored without its key. An address behind an SSH server is another database than the same address without one, so an existing connection is only proposed if both match.
- What not everybody could see there stays private in any case: personal collections and collections that the group of all users of Metabase may not open, and drafts of Redash. A dashboard with a private question is private too.
- Permissions, groups and people are not imported. They mean other things in each product, and to guess would sometimes give too much.

## The conversion

- Metabase and Redash both put values into the text of the SQL, or can. Plotgres binds them. So a parameter inside of quotes becomes a part of an expression, and `IN (…)` with a list becomes `= ANY(…)`. A value that is a piece of SQL, such as the name of a column, has no equal, and the question is skipped.
- A field filter of Metabase becomes the condition that it stands for, in an optional part.
- What was made in Metabase without SQL is imported as the SQL that Metabase makes of it, and marked. Filters of dashboards act on such questions without their SQL knowing it. To find the place, the import asks Metabase for the SQL once more with a condition on the column, and puts the parameter where that condition appeared. If that is not clear, the filter is left out and named.
- Each chart of a query in Redash becomes a question of its own.
- The settings of charts and tables go into those of Plotgres where both mean the same. The rest is named in the report. A setting is about the name of a column, and a hidden column with another name would be shown, so the report says where the names are not sure, for example for columns that share a name. In the SQL that Metabase makes, a column of a joined table is called `Customers__name`, and `name` in the settings. Metabase says both, and the import goes by the name in the SQL.
- Tabs become tabs. In an update, a tab with the same name stays the same one, as filters do, because addresses have it.
- A link from a cell to a dashboard is left out. Questions are written before dashboards, so it would need a second change of each question, and would name filters that may not be imported.
- Questions made without SQL stay SQL. To build them again would need a second converter, for the query language of Metabase, and what it cannot say would still need this one.
- Each reader makes the same neutral description, and everything after it is shared. What Plotgres learns later, such as another kind of chart, changes only the function that converts it.

## Consequences

- Somebody who can enter the key of an administrator elsewhere can bring its SQL here. They could copy it by hand.
- The first question to a new connection fails until somebody enters its password.
- Alerts, schedules, subscriptions, public links and history are counted in the report and not imported. They would begin to send messages, or to publish, without anybody looking.
