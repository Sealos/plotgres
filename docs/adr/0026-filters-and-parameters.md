# 26. Filters and parameters

Status: accepted

## Context

People who come from other tools expect filters that can be left empty, periods such as "last 7 days", several values, and lists to choose from. Parameters were single values, bound by PostgreSQL. That is what makes them safe, and it stays: no value ever becomes a part of the SQL.

## Optional parts of SQL

`[[ AND country = {{country}} ]]` is left out while one of its parameters has no value.

- The person who writes the SQL decides what is left out. Nothing is guessed from the names of columns.
- PostgreSQL itself has `[[` only in arrays of arrays, which means right after `ARRAY` or inside of other brackets. There it keeps that meaning. So every query that worked before works as it did, and no escape is needed.
- A part without a parameter, one inside of another and one that is not closed are refused with their line. They would otherwise be errors of PostgreSQL about something that the person did not write.
- The brackets become spaces, so the positions of errors stay right with little work.
- The server and the web app each have their own small parser, tested with the same table of cases.
- An empty result says so if a parameter outside of such a part was NULL, because that is the usual reason.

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
- `IN ({{countries}})` would compare a column with the whole array as a text, and find nothing without an error. So it is refused when a question is saved or run, with what to write instead. The check reads only what is right before the parameter. A cast after it, such as `{{countries}}::text[]`, says that somebody knows what it is.
- An empty list is no value, as an empty field is, so optional parts work the same.
- At most 1,000 values, each as long as a single one can be, and all within the limits that exist.
- They are stored as typed arrays, or as one row for each value of a report. The address repeats the name.

## The bar of filters

- What is chosen counts at once, and what is typed with Enter or when the field is left. Half a word is no value.
- A button "Apply" is there only if a card took more than 5 seconds. Then several changes should start the queries once. It stays for as long as the page is open. Visitors of a public link always have it, because they use the database of somebody else and their requests are limited.
- A phone shows one line that says what is chosen, and opens the fields when it is pressed, if there are more than two.
