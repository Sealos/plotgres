# 16. Alerts on question results

Status: accepted

## Context

People want to be told when a number is too high, when a list of problems is not empty any more, or when a question stops working. The recipients are often not users of Plotgres. So an alert carries data out of the reach of its access levels. It must not say "all is well" when nobody knows, and must not bother people so often that they stop reading.

## Decision

**What an alert is**

- An alert belongs to a question and to an owner. It is a kind of job of [ADR 11](0011-scheduled-jobs.md), and its identifier is that of its schedule. So it has the same choices of time, runs once with any number of instances, and administrators see, pause and reassign it with everything else.
- Whoever may see a question may make an alert on it, also a viewer: they could look at it every hour and write the email themselves.
- Each check runs the question with its default values and with the access that the owner has at that time. It does not read a [stored result](0014-stored-results.md), which can be old, and does not store one.
- Only the owner changes an alert, because it sends what the owner may see. Not even an administrator does it for them. They can pause it, delete it, or give it to someone, also to themselves.
- Others who may see the question do not see its alerts, because an alert has addresses.

**Conditions**

- A number in a chosen column is above, below or outside of what was entered. The question returns rows, returns none, or fails.
- The number is that of one row. If a column of dates is chosen, it is the row with the latest one, by the moment and not by the text. That is the default for a time series, because questions usually have the oldest first, and an alert on the oldest month would never fire. For anything else the default is the first row: in a list of servers by their errors, the one that was seen last is not the worst. The package `timeline` decides what a time series is, for reports too. Alerts from before this choice are not changed: the app only says so if the first row was the oldest, until the owner says that this is meant. It says so for any result with a date, also for a new alert, because a text beside the date can belong to a series as well as to a list, and nobody can tell them apart.
- **The latest date is the latest up to now**, in the time zone of the connection. Calendars that are filled to the end of a month and forecasts have later rows, which say nothing about today. A period that has begun counts, because an alert on errors of today must not wait for tomorrow. Then it is named as not over yet. Alerts, charts and reports have this one rule.
- Now is read from the data server, in the transaction of the query and right before it. The metadata server can have another clock, and the query can wait for its place, so rows would pass for later ones. It is not read afterwards, because a long query still shows the rows of its beginning. The clocks of those who write rows differ too, so a time that is less than a minute ahead counts. A whole minute does not: periods and plans begin with one, and the empty day of tomorrow must not be the latest one shortly before midnight.
- Where the latest row is not certain, the check has no answer: several rows with the latest date and different numbers, no date up to now, `infinity`, which often marks what is still valid, or a limit that was reached. A limit is no problem if the question sorts by the date before anything else, with the newest first. That the rows look so is not enough: sorted by region and then by day, they do as long as they are of the first region. For SQL, only a plain `ORDER BY` with the name or the number of the column at the end counts, because Plotgres does not understand SQL. A limit whose number it cannot read counts as reached. It does not see one inside of the query, in parentheses.
- A single row without a date is read all the same. So a count of no errors, whose last date is `NULL`, is normal. No row at all is a failed check, because nobody said that it means zero.
- Numbers are compared as exact decimals, as PostgreSQL wrote them. So `9007199254740993` is more than `9007199254740992`, and a `double precision` that shows 0.1 is not more than 0.1. A value that equals the limit is normal. Infinity is above and below everything else.
- **Whatever cannot be compared is a failed check, never a normal one:** `NULL`, `NaN`, no row, no such column, two columns with the name, and every type that is not a number, also a text such as `12`. The check says which of these it was.

- **A question fails only if the database says so:** PostgreSQL returned an error for the query, the query reached its time limit there, or the data server cannot be reached. Everything else that keeps a question from running is a failed check: limits of Plotgres, a connection that it refuses, an access that ended, a missing default value, a built question whose columns are gone, and internal errors. Nobody knows then what the question would do.

**States and messages**

- An alert is normal, triggered or failed, or was not checked yet. Its row keeps the state, and that of each recipient what they were told last. Both are written in one transaction with the messages, through `Run.Save`. So a restart or another instance changes nothing.
- A check has the identifier of its scheduled run. If a run is repeated because its outcome was lost, it finds its check and does nothing.
- If a message was cancelled before it was sent, for example because the alert was muted meanwhile, or failed for good, its recipient was not told. The next check says it again if it is still so. While messages to a recipient fail, an alert makes one a day for them, not more. A webhook with the name of one that was deleted is another recipient: it was told nothing, and the failed messages of the other one do not count for it.
- Somebody who becomes a recipient during an alarm knows nothing yet, so the next check tells them.
- A check whose query was cancelled by a person is recorded as cancelled, and says nothing: the state stays, and nobody is told. It does not matter whether they did it in Plotgres or in PostgreSQL. PostgreSQL has one code for that and for a time limit of its own, so Plotgres looks at the English message. In another language such a check is tried again, and counts as failed if that does not help.
- A message is sent when the state is another one than what the recipient knows: once, at every check, or again after a pause while it stays so. When it is normal again, they are told once. If there were only failures and no alarm, that message says that the checks have answers again, because no condition was met. What happens while an alert is muted is compared in the same way when that ends.
- A pause is measured between the regular times of the checks and not between the moments when they ran. Otherwise an hourly check with a pause of one hour would skip every second message. Where checks are at a time of the day, a day may have 23 hours. Everywhere else a pause is a full one.
- A failed check is told like a triggered one, in other words. If nobody were told, silence would look like "normal".
- Errors that can pass, such as a lost connection, are tried again as for every job. Only the last attempt counts, so a restart of the database wakes nobody up.
- If the owner lost the access, the check fails, and nobody is told: Plotgres must not send anything for them any more, not even this. The alert says so in the list.
- Another condition begins anew, without a state.

**What a message says**

- The name of the alert, whether its condition is met, the time, whose alert it is, and a link to the question. The name of the question, the condition and the value are there only if the owner chose them. The dialog says that recipients may have no access to Plotgres.
- As every message, it is written when it is sent ([ADR 12](0012-messages.md)). It is dropped if by then the owner lost the access, the alert was changed, paused or muted, the recipient was removed, or a later message to the same recipient exists. So a mail server that was away does not deliver a day of old alarms.
- Writing it first locks the schedule, the alert and the owner, and reads everything else in a new statement. So it sees what those changed for whom it waited.
- Messages of alerts wait behind those that somebody asked for, such as a link to choose a password.
- Recipients are a `delivery.Destination`, and the channel decides what it accepts. Alerts do not know about SMTP or Slack.

**What is stored**

- The history has each check with its state, its value, why it failed, and what became of its messages. It is kept as long as the history of queries, with the same limits, counted separately.
- The value is data of the connection, so it is encrypted like a stored result. If an administrator forbids stored results for a connection, values are neither stored nor sent, and those that are there are deleted.
- A check names the connection that it read. Its value is shown, sent and deleted by the rules of that connection and of the one where the question is now, because a question can move. If the connection is deleted, its checks are too.
- The numbers of a condition are not encrypted, just as the SQL of a question is not.

**Limits**

- One person can have 20 alerts, each with 10 recipients, and checks are at least 5 minutes apart. Email goes only to the domains in `PLOTGRES_SMTP_ALLOWED_DOMAINS`, if it is set, and Slack only to the channels that an administrator chose.
- All alerts of a person together make at most 200 messages in 24 hours. Those that were cancelled do not count, because they reached nobody. What is above that is dropped: the check says how many, the owner sees it at the alert, and the recipients count as not told. It is not a setting, because nobody reads more.
- Checks of alerts take at most half of the workers of an instance, so that they do not hold up stored results.
- Connections that tell the database who runs a query cannot have alerts. Unlike a stored result, an alert is only about what its owner sees. But it tells others, and row-level security is there to keep exactly that apart. If somebody turns the setting on later, also while a check runs, the checks fail and say why.

## Alternatives

- **An alert that watches the stored result of a schedule** would save a query. But it would bind the times of an alert to those of an editor, and viewers could have none.
- **Conditions in SQL** need nothing but "returns rows", and that remains possible. But most people have a question with a number, and no right to change it.
- **Compare in the database of the connection**: exact too, but it would wrap the SQL of people in other SQL, which changes what it means.
- **Several conditions in one alert, or one for each row**: useful, but much harder to explain. A question can return only the rows that matter.
- **Tell the owner by email when an alert fails**: they are told if they are a recipient. When a message to Slack cannot be sent, the owner gets an email about that, see [ADR 12](0012-messages.md).

## Consequences

- An alert on a heavy question runs it again and again. It waits behind people, but the database does the work.
- An editor who changes a question changes what its alerts send, within the same connection or another one that the owner may see. The value that is sent is only that of the chosen column.
- When an administrator gives an alert to someone else, its recipients stay. The new owner sees them.
- A recipient whose address was wrong and is right now can wait up to a day for the next message.
- A short alarm during a time when no message can be sent is told only as "back to normal".
- A message can arrive twice in the rare case that [ADR 12](0012-messages.md) describes.
- If the owner is deactivated, the alert stands still, and nobody is told. Administrators see it in the list.
