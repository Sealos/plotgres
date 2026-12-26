# 26. Filters and parameters

Status: accepted

## Context

People who come from other tools expect filters that can be left empty, periods such as "last 7 days", several values, and lists to choose from. Parameters were single values, bound by PostgreSQL. That is what makes them safe, and it stays: no value ever becomes a part of the SQL.

## Optional parts of SQL

`[[ AND country = {{country}} ]]` is left out while one of its parameters has no value.

- The person who writes the SQL decides what is left out. Nothing is guessed from the names of columns.
- PostgreSQL itself has `[[` only in arrays of arrays, which means right after `ARRAY`, or inside of other brackets after `[` or a comma. There it keeps that meaning. So every query that worked before works as it did, and no escape is needed. Anywhere else inside of brackets it is no valid SQL, so it is refused with an explanation.
- A part without a parameter, one inside of another and one that is not closed are refused with their line. They would otherwise be errors of PostgreSQL about something that the person did not write.
- The brackets become spaces, so the positions of errors stay right with little work.
- The server and the web app each have their own small parser, tested with the same table of cases.
- An empty result says so if a parameter outside of such a part was NULL, because that is the usual reason. The note shows the condition as an optional part, for people who can change the SQL.

## Periods

A parameter of the type period is one word, such as `last-7-days`, and gives SQL two values: `{{period.start}}` and `{{period.end}}`.

**Two days without a time, half open.** SQL gets the first day and the one after the last. PostgreSQL reads a day as midnight in the time zone of the session if the column has one, as midnight on the clock if it is a time without one, and as the day itself for a date. So the same condition, `>=` and `<`, is right for all three types, and also on days when the clocks change or that have no midnight. With an inclusive end, `<= '2026-01-31'` would miss that day for every column with a time.

**The word is stored and is in the address**, never the date. The server decides what it means when the request arrives, with the time of the metadata database and the rules of PostgreSQL for the time zone of the connection. All instances therefore agree, and a clock of a browser that is wrong does not matter. The answer says which days it used, and the page shows them.

**With or without the present one.** `last-7-days` ends yesterday, so that two weeks can be compared. `last-7-days-including-current` ends today. Both have 7 days: the number stays true.

**The first day of the week belongs to the connection**, beside its time zone. Both say how the people whose data it is count days. A setting of the instance would be wrong for companies with data from several countries.

**Stored results.** A result for "last 7 days" is right until the day changes.

- The day for which a result was asked is stored with it. It is shown only while each period means the same days as then. "This year" stays right for longer than "last 7 days".
- After midnight, the first person who opens the question runs it. As for every scheduled question, the answer then is the stored one for all others. Nobody sees yesterday's numbers under today's name.
- Showing the old result with a note was the alternative. A person who looks at "yesterday" would then see the day before yesterday, and few read notes.
- A change of the time zone or of the first day of the week deletes stored results, as other changes of the source do.
- What visitors of a public link share in memory is found by the bound values, so it ends with the day too. A visitor whose query takes longer than visitors may wait gets no answer until the schedule or a person has run it.

**Alerts, reports and schedules** run with the days of that moment. A report also names the days in its text, because it is read later. It leaves them out if its connections are in time zones where they differ.

## Considered for periods

- **A range type**, `ordered_at <@ {{period}}`: shorter, but indexes do not help before version 17, and it needs another type for each type of column.
- **Two parameters that a filter fills**: people would have to declare and map both, and get the end right each time.
- **`current_date` in the SQL**: a stored result would not know its days.
- **Hours**, such as "last 24 hours": then the bounds have a time, and are wrong for dates. `now() - interval '24 hours'` is easy to write.

## Several values

A parameter with several values is one array: `country = ANY({{countries}})`.

- PostgreSQL gets one bound value, however many there are. The SQL is the same for one country and for ten, and no value is ever put into it. Each is quoted inside the array, so a text such as `NULL` or `{a,b}` stays that text.
- `IN ({{countries}})` would compare a column with the whole array as a text, and find nothing without an error. So it is refused when a question is saved or run, with what to write instead. The check knows the other comparisons, parentheses around the parameter, and lists such as `IN ('FR', {{countries}})`. A cast after it, such as `{{countries}}::text[]`, says that somebody knows what it is.
- An empty list is no value, as an empty field is, so optional parts work the same.
- At most 1,000 values, each as long as a single one can be, and all within the limits that exist.
- They are stored as typed arrays, or as one row for each value of a report. The address repeats the name.

## Lists to choose from

A list is written by hand, or comes from a column or from a saved question. It belongs to a parameter or to a filter. A filter that is made for a parameter starts with a copy of its list, if the editor may know where that comes from, and has its own from then on.

**Who sees the values**

- Each time that somebody opens a list or types in its search, their access is checked as for a run: to the question or the dashboard, and to what gives the list. A list from a question needs access to that question too, and one from a column access to its connection.
- **Somebody without that access** does not get the values. They can still type one, unless only values of the list are accepted. Then they have only the default, and every other value is refused with the reason. To accept it unchecked would break what the author wanted, and to say whether it is in the list would tell them what they may not see. The page where the list is made says this. The combination is not refused there, because who can see a question changes later.
- A list from a column shows what no question may show. So only someone who may explore the connection can offer one, as they could offer a question with the same values. The builder makes the SQL, so the system catalogs and everything that the builder does not offer are out of reach.
- People who may not explore the connection learn that there is a list, and not from which table. An editor among them can change the rest of the dashboard, and the list stays.
- A public link shows no list unless its maker allows it. The audit log has that.

**The cache.** What was read is kept for two minutes, at most 16 MB in each instance, for the same person or link, the same SQL with the same values and the same settings of the connection. It is never shared between people, because row-level security can give each of them other rows. The check of the access comes before the cache.

**The same list is read once at a time.** The cards of a dashboard ask for it together, and wait for one query. One that took longer than its connection allows is not tried again for that person for 30 seconds. Otherwise each card and each letter in a search would start it again.

**Long lists.** At most 5,000 values are read. If a column has more, the database searches it. A list says that it is complete only if it is: rows are counted, because a value with several labels has several. The answer of a question is not searched by the database, because its SQL would have to be put into another query, which breaks with some of the SQL that people write. A search ends there, and the page says that there are more.

**A single value is looked up in all of the source**, and not only among those that were read. For a column, the database compares the text that it would show, so that this works for every type, and uses an index where the type allows it. For a question, its whole answer is read once more, up to the limits of the connection. That happens for chosen values and for lists that accept no others, and not while somebody searches in a list that does: each pause would run the question again. If even that is not all, or if it takes longer than the connection allows, nobody knows whether the value is there. Then it is neither refused nor taken away, and the page says so. A search in a column also looks for what is exactly the typed text, to put it first. No index helps with that in many tables, so it has two seconds, and does not happen if the text does not fit the type of the column. A list helps to write a value. To refuse one that is right would be worse than to accept one that finds nothing.

**The history** has the queries behind lists apart from the others. People do not look for them, and they fill at most a fifth of it.

**Other values are accepted**, unless the author says otherwise. A list helps to write a value, and is no protection by itself: what somebody may see depends on their access. With "only values of this list", each run looks the value up, for people and jobs alike. Visitors of a public link that does not show the list keep the default, see [ADR 43](0043-lists-that-a-link-does-not-show.md). The default, also that of a filter, is what the author wrote, so it is not looked up. That holds in the question too, to which the title of a card leads with the values of its filters. Then dashboards and schedules need no other query.

**Depending lists.** The author says which column, or which parameter of the question, has the value of another field. Nothing is taken from foreign keys, which many databases do not have. Once a value counts, the lists that depend on it are asked, and what they do not offer any more is taken away, with a note. Otherwise a dashboard would show nothing for a city in the wrong country. Only then all of it is applied, as one step in the history of the browser, so that nobody sees or goes back to a combination that nobody chose. Values that come from the address, also with Back, stay exactly as they are. If a list does not answer within 10 seconds, or cannot, its values stay and a note says that they were not checked. A dashboard then goes on with them.

**On the pages of questions**, something runs only when somebody asks for it. So Run, its key, the export and saving go through one way, `web/src/editor/settling.ts`. It takes over what is typed, waits for a check that is under way, and uses what is left. If the check failed, it says so and does nothing. Asked again, it runs with these values, because then somebody chose them. A change in the builder that would run by itself waits in the same way.

**Limits of this.** A default cannot be taken away, so a note says that the list does not have it. A strict list on a card is narrowed only by filters that also act on that card, because a card hears of no others.

## The builder

- "Is within" takes a period, and "is any of" and "is none of" take a parameter with several values. The SQL that people see has `current_date` in it, so that it means the same when it is continued as a SQL question. What runs has the days themselves, so that a stored result knows which days it is about.
- A filter without a value is left out, as before.
- Groups by week still begin on Monday, whatever the connection says. To change that would change the answers of saved questions, and needs its own decision.

## The bar of filters

- What is chosen counts at once, and what is typed with Enter or when the field is left. Half a word is no value.
- A button "Apply" is there only if a card took more than 5 seconds. Then several changes should start the queries once. It stays for as long as the page is open. Visitors of a public link always have it, because they use the database of somebody else and their requests are limited.
- A phone shows one line that says what is chosen, and opens the fields when it is pressed. They are open at first if the cards wait for a value.
- An empty filter without a default says "No filter". "No value" reads as "rows without a value", and "All" could be wrong: the question then uses its own default, and in SQL its author decides what `NULL` means. The field of a parameter still says "No value", because there it is exactly that.
- What matters is which cards do **not** follow a filter. So the field names them or counts, and these cards say it themselves while the filter has a value.

## Programs

[The public API and the MCP server](0023-public-api.md) take several values and periods as the app does, and say which days a period meant. A value that is not in a list with nothing else is refused for them too, and the list is read with the access of the token. The API says of a parameter only whether it takes other values than those of its list. It has no address to read or change lists, because what it has can never be taken back. So a change of the parameters keeps the lists of those that keep their names, and one that a list does not fit is refused.

## During an update

An instance of the version before this one does not know these parts. While both run, it takes only the last value of a filter that has several in a report, and a question or a dashboard that is saved there loses its lists and "several values". Stop the old instances first, as [Kubernetes](../kubernetes.md) describes, if people or schedules are at work during the update.
