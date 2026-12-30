# Words and writing

<!--
title: Words and writing in Plotgres
description: What to call things in the Plotgres app and docs, with rules for button labels, error messages, numbers, notes about limits, and documentation.
-->

Use this page when you write text for the app, its messages or these docs. For how the things themselves work, see the [domain model](domain-model.md).

## Terms

| Use | Instead of | Meaning |
|---|---|---|
| **Question** | report, chart, saved query | What someone saves, whether built visually or written in SQL |
| **Query** | question, statement | What runs in the database |
| **SQL query** | question in SQL, SQL question | A question written in SQL, where the kind matters |
| **Visual query builder** | visual editor, builder question, question without SQL | The screen for making a question without SQL. "Query builder" is enough in running text |
| **Result** | answer, output | What a query returns. Only a person, a language model or another program gives an "answer" |
| **Row** | record, line | One row of a result or a table. A result may hold only some of the rows: see [limits](#limits-and-missing-data) |
| **Row limit** | rows at most | The number of rows after which a question stops |
| **Sort rule** | order, sort | One column to sort by, and its direction |
| **Dashboard** | board, page | An arrangement of cards |
| **Card** | tile, widget, panel | A question or a piece of text on a dashboard |
| **Tab** | page | A part of a dashboard with its own cards |
| **Filter** | parameter | What narrows a dashboard, or a condition in the query builder |
| **Parameter** | variable, filter | A named value that a question asks for, such as `{{country}}` in SQL. A dashboard filter can supply it |
| **Report** | subscription, export | A dashboard sent to people on a schedule |
| **Alert** | notification, monitor | A condition checked on a schedule, and whom to tell. What people receive is a **message** |
| **Check failed** | no answer | Plotgres could not tell whether an alert's condition is met. This never counts as normal |
| **Schedule** | cron, timer | When a question, an alert or a report runs. A schedule is **paused**; it never "stands still" |
| **Due work** | cron, background tasks | What Plotgres has to do now: schedules, waiting messages and old records. Use it only in texts for people who run the server |
| **Connection** | data source | A PostgreSQL database that Plotgres can query. The **database** is the one behind it |
| **Refresh schema** | read again, sync | Reads the tables and columns of a connection again. Running a query again **refreshes** its result |
| **Library** | collection, home | All questions and dashboards, in folders |
| **Folder** | collection | Holds questions, dashboards and other folders. It gives no access to a connection. Only its owner and administrators can see a **personal folder** |
| **Event marker** | annotation | Something that happened, shown as a line on charts over time. The page and the lines are called "event markers", and a single one is an **event** |
| **Lookup table** | pasted list, uploaded table | Rows that someone pasted, which questions read like a table. In SQL and running text it can be a **list**, as in `{{list:name}}`. A **list of values** is something else: the choices for a parameter |
| **Public link** | share link | A link that shows a dashboard, or one of its cards, to anyone who has it, without signing in |
| **Embed** | public link | A dashboard in another site, which signs a token for each of its visitors. The feature is **signed embedding** |
| **Visitor** | guest, user | Someone who opens a public link or an embed |
| **People** | users | Those who sign in. A **database user** is the one a connection signs in with |
| **Retention** | who comes back | The chart of how many people come back. Each group in it is a **cohort**, so a heading can say "Retention (cohorts)" |
| **Distribution** | boxes, how values spread | How numbers spread within each group. The chart is a **box plot** or a **histogram**, so a heading can say "Distribution (box plot)" |
| **Version history** | revisions, backups | The earlier versions of a question or a dashboard |
| **Two-factor authentication (2FA)** | MFA, second factor as the name of the setting | The setting that asks for a **code** from an app after the password. What a person sets up or resets, the app with its key, is their **second factor** |
| **Drill-down** | go deeper, next steps | What you can do by clicking a part of a chart: see the rows behind it, or take a closer look. The button is **Drill down** |
| **AI SQL assistant** | help with SQL | A language model that proposes, explains and corrects SQL |
| **Git sync** | content in files | Questions, dashboards and connections as files, kept in step with Plotgres by `plotgres apply` and `plotgres export`. Always say that a pipeline or a person starts it |

The access levels of a connection are **None**, **View**, **Explore** and **SQL**. Each includes the one before. The roles are **administrator**, **editor** and **viewer**. An access level applies to one connection and a role to the whole of Plotgres, so don't use one word for the other.

Verbs for what people do:

| Use | For |
|---|---|
| **Create** | Making something new. Use **add** for putting an existing thing, or a part, into something else: add a card, add a filter |
| **Edit** | Changing something that exists |
| **Remove** | Taking something out of a place while it continues to exist: a card, a member of a group |
| **Delete** | Questions and dashboards, which move to the **archive**, and anything that is gone for good. Say which of the two it is |
| **Revoke** | Making a link, a token or a key stop working |
| **Click**, **press**, **select** | Click with a mouse, press a button or a key, select from choices |

## Rules

These apply to the app, its messages and the docs.

- Use sentence case for titles, buttons and labels: "Version history". Names keep their capitals: PostgreSQL, Slack, SQL.
- Use British spelling (colour, licence, cancelled), with -ize, as in summarize and organization.
- Label a button with a verb and its object: "Create token", "Refresh schema". "Save", "Cancel" and "Run" can stand alone where the object is obvious. Never label a button with a question or "OK".
- Give a button that has only an icon a name for screen readers and its tooltip, following the same rule.
- Choose the usual word, and explain it in a hint if necessary. Keep hints to one or two sentences and put the rest in the docs.
- Use "can" for what is possible, and "allowed to" for what someone permits.
- Use short words, and keep each sentence to one thought. Write "someone" instead of "somebody", "even if" instead of "also if", "in" instead of "inside of", and "it is not a number" instead of "it is no number". Don't end a sentence with "meanwhile" (write "in the meantime"), "also not", "of it" or "what … has".
- Say what is wrong with a value, and never blame the person who entered it.
- Call Plotgres "source-available", never "open source".

### Errors

An error says what happened, why, and what to do next, in that order. If you don't know the reason, leave it out. Never guess.

- If only someone else can help, say who: "Ask an administrator for a new one."
- Use "Something went wrong" only for unexpected errors, and point to the server log.
- Don't reveal more than the current text does about a failed sign-in, a hidden item or a broken public link, even if it would help the reader. See [security](security.md).
- Programs read the `code` of an error and people read the `message`. Never change a code.

### Numbers and units

- Write counts, limits and measurements as digits, with a comma for thousands: "1,000 rows". Put a space before the unit: "10 MB", "15 minutes".
- Write out singular and plural: "1 row", "2 rows", never "row(s)".
- When a message refuses something because of a limit, state the limit: "A dashboard can have at most 100 cards."
- In messages, give times with their time zone and dates with the name of the month: "2 January 2026 at 15:04 UTC".

### Limits and missing data

Make sure nobody mistakes part of the data for all of it.

- Put the note about missing data next to the result, even if a setting mentions the limit too.
- Say how many rows are shown and why the rest are not: "The first 1,000 rows. The question has a row limit, so there can be more."
- Don't give a total if only part of the data was read. Write "More than 10,000 rows" instead of "10,000 rows".
- Say what is missing: "2 of 8 cards are missing. Their places below say why."
- Keep these three apart: "No rows" is a result, "No result yet" means that nothing has run, and "The query failed" is an error.
- Describe a day, week or other period that hasn't ended as "not over yet".

## How the docs sound

Write the way an experienced engineer explains something to a colleague. Say what a thing does, how to use it and what can go wrong. If you wouldn't say a sentence aloud, rewrite it.

- Begin a page with what the reader can do, in one or two sentences. Put the common case first and special cases later.
- Address the reader as "you", and use imperatives for steps. Contractions are fine.
- Vary the length of sentences, and join short ones that belong together.
- Use terms that developers know, such as CPU, JWT, endpoint and materialized view, without explaining them.
- Each sentence has to help the reader to do, decide or avoid something. If it doesn't, delete it. Leave out notes about ourselves: why we built something the way we did, and what is tested, planned, missing yet, or was different in an old version.
- Keep warnings about data loss, security holes and surprising behaviour, each in one clear sentence.
- Include a date only if the reader needs it, for example to know how old a comparison is.
- Use lists for steps, options and enumerations, and paragraphs for the rest. Don't use a table where two sentences are enough.
- Use bold for the names of buttons and fields, for terms where you define them, and for the rare warning. Don't start every bullet with a bold sentence.
- Avoid slogans, rhetorical questions, em dashes, emojis, and filler such as "simply", "easily" or "seamless".
- Avoid "not X, but Y" as a habit, and sentences that only announce or repeat other text.

| Before | After |
|---|---|
| What the makers ask for | Official requirements |
| Nobody can look after a server | You can't run a server yourself |
| Say who and when | Pick the columns for the customer and the date |
| Everybody who may open it can also … | Anyone with access can also … |

## Examples

These are from the app and its messages.

| Before | After | Why |
|---|---|---|
| "Something is missing?" beside an icon | **Refresh schema** | A button says what it does |
| Add an order | **Add sort rule** | An order can also be what a customer placed |
| Press Run to see the answer. | Press Run to see the result. | One word for what a query returns |
| Alert without an answer: Stock | Alert could not be checked: Stock | Says what happened |
| A message of yours to Slack was not sent, and there is no other attempt. | Plotgres could not send your message to Slack, and will not try again. | Says who does what |
| The link works once and for 24 hours. | The link works once, within 24 hours. | "Once and for" reads like "once and for all" |
| This Plotgres may not send messages to #sales in Slack. | The settings of Plotgres do not allow messages to #sales in Slack. | Says where the reason is |
| You have no password to sign in with, so you would not get in again. | You have no password to sign in with, so you could not sign in again. | Uses the same word as the button |
| Look at what is there | **Preview import** | A verb with its object |

## Change a term

Change a term everywhere at once, so that people don't see two words for the same thing.

1. Change it here, and in the [domain model](domain-model.md) if it is there.
2. Search for the old word in `web/src`, including `aria-label`, `title` and `label`, the wording of the version history (`web/src/versions`) and the audit log (`web/src/activity/audit.ts`). Read each match, because the same word can mean something else there.
3. Search `internal` and `cmd`: emails, errors, and what imports, exported files and the MCP server say. Some messages exist in both Go and TypeScript, and must stay the same in both.
4. Leave what programs read: error codes, API fields, settings and names in the database.
5. Update the guides in `docs` that quote it in bold, the website in `website/src`, the demo in `web/demo` and any screenshots that show it.
6. Update the tests in `web/src`, `cmd/plotgres` and `e2e` that look for it.
