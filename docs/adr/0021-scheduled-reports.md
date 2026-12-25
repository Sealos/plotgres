# 21. Scheduled reports of dashboards

Status: accepted. [58](0058-pictures-in-emails.md) added pictures of charts to emails.

## Context

People want the numbers of a dashboard in their inbox or in a channel, without opening anything. Many recipients have no account. So a report carries much more out of Plotgres than an alert: whole tables. It must have exactly what its owner may see at that time, must say what is missing, and must arrive in mail programs that know little of HTML. Until it is sent, somebody has to keep it.

## Decision

**What a report is**

- A report belongs to a dashboard and to an owner. It is a kind of job of [ADR 11](0011-scheduled-jobs.md), as an [alert](0016-alerts.md) is, with the same times, recipients, pauses, history and change of the owner. It has no mute, because a report that runs and is not sent has no use.
- Whoever may open a dashboard may make one, also a viewer. Only the owner changes it, not even an administrator, who can pause it, delete it or give it to someone.
- The values of filters are chosen when it is made. The others have their defaults of that day. A value belongs to a filter by its identifier, so a new name changes nothing.
- **If the filter of a value is gone, nothing is sent** until the owner saves the report again. Without the filter, it would have rows that the owner wanted to leave out.

**What a run does**

- It opens the dashboard as its owner, at that time, and runs the question of each card with the same code as a person who looks at it. The queries wait behind people and count within the limits of each connection. They are in the history, marked as scheduled. It does not read a [stored result](0014-stored-results.md), which can be old.
- The cards run one after the other, and an instance runs one report at a time. So reports hold up neither people nor other jobs. All cards together have 5 minutes, as in the preview: a report that can be previewed can be sent, and the others do not wait long for it.
- **The owners take turns.** The next report is that of whoever had one least recently, and among those of one person the one that has been due longest. Another attempt is a turn too. So 20 slow reports of one person delay someone else by one of them.
- **No time vanishes from the history.** If the next time comes before a report was done, or before it could begin, the history has it as missed, with the reason. Several times in a row that nobody began are one entry with their number, of which a calendar counts at most two months. If its owner changes the schedule of a report that is overdue, that is an entry too. An entry has the time when the report should have run, and is deleted when that is older than the history is kept.
- A card that could not be included has its place, with a reason for people who do not know Plotgres. The history has the reason for the owner. The code of an error is only in the history of queries, for administrators. A card that the owner may not see has no name, not even for the owner, because its title can reveal something.
- If a database was away or busy, the whole report is tried again, as every job. Only the last attempt goes out with cards that are missing for that reason.
- **If no card with a question may be included, nothing is sent**, also not the texts. So a report ends when its owner loses the access.
- **A dashboard in the archive keeps its reports**, which are suspended and go on when it is restored, as the schedules of [ADR 17](0017-library.md). A private dashboard is sent only for its owner. Administrators may open it, but a report would carry it to people who may not.
- If queries fail for another reason, the report is sent and says so. Silence would look like a problem of the mail server.
- Connections that tell the database who runs a query cannot be in a report, for the reason in [ADR 16](0016-alerts.md). Those where an administrator forbids stored results cannot either, because what a run finds is stored until it is sent.

**Between the run and the sending**

- Messages are otherwise written when they are sent, and their text is not stored ([ADR 12](0012-messages.md)). For a report, that would run every query again for each recipient and each attempt, and recipients would get different numbers.
- So what a run finds is in `report_contents`, compressed and then encrypted with AES-256-GCM and the key of the passwords. There is one row for each card. Each is bound to the run, to its place and to how many there are.
- **It is deleted in the transaction that records the end of the last message**, whether that was sent, failed or was cancelled. Messages are tried for 24 hours, so this is the longest time while an instance runs. What was left behind is deleted after 2 days.
- **All of it is deleted at once**, in the same transaction, when its owner pauses the report or changes the values of its filters, when the report or its dashboard is deleted, also if the dashboard only goes to the archive, and when a connection with data in it must not be in reports any more. When a connection is deleted, only its parts are deleted at once.
- **Everything else is found before each sending**, and cancels the message. Until then nobody gets it, but what the run found stays, until the next attempt of the last message. That is the case if
  - the owner lost the access to a connection in it, also to one of which it has only the name of a card that is missing, or was deactivated,
  - the dashboard is private to someone else now, or a question in it is private to someone else or in the archive,
  - an administrator paused the report or gave it to someone else,
  - the recipient was removed, or there is a newer run for the same one,
  - it is an email, and the report now has files and had none, or the other way round,
  - a part is gone, because its connection was deleted.
- A change that does not concern a message leaves it alone. A message to Slack still arrives after an email address was added, or files were chosen.
- The text of the message, with the name of the owner and the link, is still written when it is sent.

**What a message has**

- An email has the name of the dashboard, the values of the filters, the time, and the cards in reading order. A key figure, and a single row of up to 6 numbers, are figures. Everything else is a table with some rows and up to 8 columns, and says how many more there are. A text card is text.
- A table has 20 rows if there are up to 6 cards, and fewer with more, at least 5. Gmail cuts a message after about 100 KB of HTML.
- These are the first rows. Of a time series with the oldest first they are the last ones, because questions usually begin with the oldest month and people want to know the latest. A list of things with a date is no time series: of invoices by their due date, the first ones matter. Rows after now are not the latest, by the rule of [alerts](0016-alerts.md). A result that was cut, or that reached the limit of the question, does not end with the latest row, so it is shown from its beginning. A key figure stays the first row, as in the app.
- CSV files are optional, one for each result. They are written by the code of the [export](../api.md#export), so they have the same rules, also against formulas in spreadsheets. A file has at most 2 MB, and all of a message 4 MB. With at most 300 KB of text, a message stays below the 10 MB that many mail servers accept, also after the encoding.
- A file that does not fit ends with a line that says so, as an export does. The email says how many rows are in it.
- Slack gets the figures, tables with 10 rows and 5 columns as text, and the link. It does not get files, which would need another permission of the app. What does not fit into one message is counted.
- Everything is plain text until the channel writes it. Email escapes it for HTML. In Slack, only tables are in the markup, inside of a code block, without the characters that could end it.

**How an email looks**

- Styles are beside each element, tables have attributes for Outlook, and there are no scripts and nothing from the web. Pictures are in the message. The ground has a colour too, so the light version is complete by itself.
- A short style sheet has the dark colours, for programs that know `prefers-color-scheme`. Others show the light version or invert it.
- The plain text has the same content, with aligned tables.

**Charts can be read without pictures**

- **There is no headless browser**, which would add several hundred megabytes to an image of about 20, and a large target. Plotgres [draws line, area, bar and pie charts itself](0058-pictures-in-emails.md) for emails. The following is for the other channels and the plain text, and for charts without a picture.
- Bars and slices with one series have a bar beside each row, made of table cells. A line with one series is drawn with up to 30 columns, also of table cells, and as block characters such as ▁▃▂█ in plain text and in Slack. Beside it are its first, last, lowest and highest value. Both need no picture, work with blocked images, and say most of what such a chart says at a glance.
- Charts with several series, scatter plots and pivot tables are tables of the rows of the result. The link shows the chart.
- **A report never shows another number than the app.** The points of a line are in the order of its axis and not in that of the result, the slices of a pie begin with the largest, and values have the format of the chart. The server does this again in Go, so `web/src/charts/reportCases.json` has cases that the tests of both sides check. Two things differ, and neither is another number: the language is always English, and dates are written as 2026-01-31, or as “Jan 2026” where the builder cut them to a period.

**Before it is saved**

- The dialog says that recipients may have no access. The owner sees the email as recipients would get it, with the reasons for missing cards that only they get, and can send it to their own address, and to no other. Both run the queries as the person, not in the background. A test is an audit event.
- The email is shown in a frame without any permission, so nothing in it could run even if it were not escaped.
- One person can wait for one preview at a time, and an instance makes at most four.

**Limits**

- One person can have 20 reports (`PLOTGRES_REPORTS_PER_USER`), each with 10 recipients, at least an hour apart. All reports of a person make at most 200 messages a day, counted apart from those of alerts.
- A report runs at most 30 cards with questions.

## Alternatives

- **Only pictures drawn by the server.** Many programs block pictures at first, and people who cannot see need the numbers anyway. So they came [later](0058-pictures-in-emails.md), beside the numbers.
- **Pictures drawn in the browser of the owner** when the report is saved are old when it is sent.
- **A PDF file** has the same cost, and nobody can calculate with it.
- **Only a link** needs no storage. But most recipients cannot open it, and then the feature is a reminder.
- **Sending within the run**, without storing anything. If the mail server is away for a minute, all queries would run again, and those who already got the message would get it twice.
- **Leaving out cards without a word** is what other programs do. A missing number looks like no problem.
- **One message to all recipients** would show the addresses to everyone.

## Consequences

- A report on heavy questions works the database at its time, once for each report. Two people with the same report run it twice.
- For up to 24 hours, the metadata database and its backups can have data of a connection, encrypted. To leave it out of a backup, add `--exclude-table-data='plotgres.report_contents'`.
- An editor who changes a dashboard or its questions changes what its reports send, as far as the owner may see it.
- A report that fails is on the list of its owner, in red, and under **Activity**. Nobody is told by email.
- An email that was sent cannot be taken back.
- Mail programs that cut long messages show the beginning. The files and the link are complete.
- In plain text and in Slack, the line of block characters looks uneven in a font that lacks some of them. The numbers beside it are right.
- Deleting a dashboard for good deletes its reports. The audit log has only the dashboard, as for a question and its alerts.
