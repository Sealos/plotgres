# Words and writing

<!--
title: Words and writing in Plotgres
description: Which words the app and the documents of Plotgres use for each thing, and the rules for buttons, errors, numbers and limits.
-->

This guide is for the texts of the app, its messages and these documents. One word for each thing makes Plotgres easier to learn and to search. The [domain model](domain-model.md) defines what each thing is; this page says what to call it.

## Terms

| Use | Instead of | Meaning |
|---|---|---|
| **Question** | report, chart, saved query | What is saved, whether it was built or written in SQL |
| **Query** | question, statement | What runs in the database |
| **SQL query** | question in SQL, SQL question | A question that is written in SQL, where the kind matters |
| **Visual query builder** | visual editor, builder question, question without SQL | The screen that makes a question without SQL. "Query builder" is enough inside a text |
| **Result** | answer, output | What a query returns. An "answer" is only what a person, a language model or another program says |
| **Row** | record, line | One row of a result or a table. A result can have fewer rows than the database: see [limits](#limits-and-missing-data) |
| **Row limit** | rows at most | The number of rows after which a question stops |
| **Sort rule** | order, sort | One column to sort by, and its direction |
| **Dashboard** | board, page | An arrangement of cards |
| **Card** | tile, widget, panel | A question or a text on a dashboard |
| **Tab** | page | A part of a dashboard with cards of its own |
| **Filter** | parameter | What narrows a dashboard, or a condition in the query builder |
| **Parameter** | variable, filter | A named value that a question asks for, such as `{{country}}` in SQL. A filter of a dashboard gives it its value |
| **Report** | subscription, export | A dashboard that is sent to people on a schedule |
| **Alert** | notification, monitor | A condition that is checked on a schedule, and whom to tell. What people receive is a **message** |
| **Check failed** | no answer | Plotgres could not tell whether the condition of an alert is met. It is never counted as normal |
| **Schedule** | cron, timer | When a question, an alert or a report runs. It can be **paused**, and never "stands still" |
| **Due work** | cron, background tasks | What Plotgres has to do now: schedules, messages that wait, and old records. The words are only for whoever runs the server |
| **Connection** | data source | A PostgreSQL database that Plotgres can query. The **database** is the one behind it |
| **Refresh schema** | read again, sync | Reads the tables and columns of a connection again. To run a query again is to **refresh** a result |
| **Library** | collection, home | All questions and dashboards, in folders |
| **Folder** | collection | Holds questions, dashboards and folders. It gives no access to a connection. A **personal folder** is only for its owner and administrators |
| **Event marker** | annotation | Something that happened, shown as a line on charts over time. It is the name of the page and of the lines. One of them is an **event** |
| **Lookup table** | pasted list, uploaded table | Rows that someone pasted, which questions read like a table. In SQL and inside a text it can be a **list**, as in `{{list:name}}`. A **list of values** is what people choose a parameter from |
| **Public link** | share link | A link that shows a dashboard, or one card of it, to anyone who has it, without signing in |
| **Embed** | public link | A dashboard in another site, which signs a token for each of its visitors. The feature is **signed embedding** |
| **Visitor** | guest, user | Someone who sees a public link or an embed |
| **People** | users | Those who sign in. A **database user** is the one with which a connection signs in |
| **Retention** | who comes back | The chart of how many people come back. A **cohort** is one of its groups, so a heading can say "Retention (cohorts)" |
| **Distribution** | boxes, how values spread | How numbers spread in each group. The chart is a **box plot** or a **histogram**, so a heading can say "Distribution (box plot)" |
| **Version history** | revisions, backups | The earlier versions of a question or a dashboard |
| **Two-factor authentication (2FA)** | MFA, second factor as the name of the setting | The setting that asks for a **code** from an app after the password. What somebody sets up or resets, the app with its key, is their **second factor** |
| **Drill-down** | go deeper, next steps | What a click on a part of a chart offers: the rows behind it, or a closer look. The button is **Drill down** |
| **AI SQL assistant** | help with SQL | A language model that proposes, explains and corrects SQL |
| **Git sync** | content in files | Questions, dashboards and connections as files, which `plotgres apply` and `plotgres export` bring together with Plotgres. Always say that a pipeline or a person starts it |

Access levels of a connection have the names **None**, **View**, **Explore** and **SQL**, and each includes the one before. Roles are **administrator**, **editor** and **viewer**. An access level is about one connection, and a role about Plotgres: do not use one word for the other.

For what people do:

| Use | For |
|---|---|
| **Create** | Something new. **Add** puts something that exists, or a part, into something else: add a card, add a filter |
| **Edit** | Changing what is there |
| **Remove** | Taking it out of a place where it was, while it goes on to exist: a card, a member of a group |
| **Delete** | Questions and dashboards, which move to the **archive**, and what is gone for good. Say which it is |
| **Revoke** | A link, a token or a key that must not work any more |
| **Click**, **press**, **select** | Click with a mouse, press a button or a key, select from choices |

## Rules

- **Sentence case** for titles, buttons and labels: "Version history". Names keep their capitals: PostgreSQL, Slack, SQL.
- **British spelling:** colour, licence, cancelled. With -ize, as in summarize and organization.
- **A button is a verb with its object:** "Create link", "Refresh schema". "Save", "Cancel" and "Run" can stand alone where the object is plain. A question or "OK" is no name for a button.
- **An icon alone has a name** for screen readers and in its tooltip, by the same rule.
- **The usual word first.** Explain it in the hint if it needs that. A hint is one sentence, or two. The rest belongs in the documents.
- **"Can"** is what is possible, and **"allowed to"** what someone permits.
- **Short words, one thought in a sentence.** Write "someone" and not "somebody", "even if" and not "also if", "in" and not "inside of", "in the meantime" and not "meanwhile" at the end, "it is not a number" and not "it is no number". Avoid "also not", "of it" and "what … has" at the end of a sentence.
- **Never blame.** Say what is wrong with the value, and not that the person was wrong.
- **Plotgres is "source-available"**, and never "open source".

### Errors

An error says what happened, why, and what to do next, in that order. Leave out what you do not know, and never guess a reason.

- If only someone else can help, say who: "Ask an administrator for a new one."
- "Something went wrong" is only for what nobody expected. It names the server log.
- **Security comes first.** A failed sign-in, a hidden item or a broken public link does not say more than it does now, even if that would help. See [security](security.md).
- Programs read the `code` of an error, and people the `message`. A code never changes.

### Numbers and units

- Digits for all numbers, with a comma for thousands: "1,000 rows". A unit follows after a space: "10 MB", "15 minutes".
- Singular and plural are written out: "1 row", "2 rows", never "row(s)".
- Say the limit in the message that refuses something: "A dashboard can have at most 100 cards."
- A time in a message has its time zone, and a date the name of its month: "2 January 2026 at 15:04 UTC".

### Limits and missing data

Nobody should take a part for all of it.

- Say it where the result is, and not only in a setting.
- Say how many rows there are and why it stops: "The first 1,000 rows. The question has a row limit, so there can be more."
- Do not give a total if only a part was read. "More than 10,000 rows" is honest, and "10,000 rows" is not.
- Name what is missing: "2 of 8 cards are missing. Their places below say why."
- "No rows" is a result. "No result yet" means that nothing ran. "The query failed" is neither.
- A period that is still running is "not over yet".

## Examples

| Before | After | Why |
|---|---|---|
| "Something is missing?" beside an icon | **Refresh schema** | A button says what it does |
| Add an order | **Add sort rule** | An order can also be what a customer placed |
| Press Run to see the answer. | Press Run to see the result. | One word for what comes back |
| Alert without an answer: Stock | Alert could not be checked: Stock | Says what happened |
| A message of yours to Slack was not sent, and there is no other attempt. | Plotgres could not send your message to Slack, and will not try again. | Says who does what |
| The link works once and for 24 hours. | The link works once, within 24 hours. | "Once and for" reads like "once and for all" |
| This Plotgres may not send messages to #sales in Slack. | The settings of Plotgres do not allow messages to #sales in Slack. | Says where the reason is |
| You have no password to sign in with, so you would not get in again. | You have no password to sign in with, so you could not sign in again. | The same word as on the button |
| Look at what is there | **Preview import** | A verb with its object |

## Change a term

A term is changed everywhere at once, or people learn two words for one thing.

1. Change it here, and in the [domain model](domain-model.md) if it is there.
2. Search the old word in `web/src`, also in `aria-label`, `title`, `label` and in the words of the version history (`web/src/versions`) and the audit log (`web/src/activity/audit.ts`). Read each place: the same word can mean something else there.
3. Search it in `internal` and `cmd`: emails, errors, and what an import, files and the MCP server say. Some messages are in Go and in TypeScript, and stay the same in both.
4. Leave what programs read: codes of errors, fields of the API, settings and names in the database.
5. Change the guides in `docs` that quote it in bold, the website in `website/src`, the demo in `web/demo` and the pictures that show it.
6. Change the tests in `web/src`, `cmd/plotgres` and `e2e` that look for it.
