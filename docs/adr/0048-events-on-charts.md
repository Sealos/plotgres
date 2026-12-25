# 48. Events on charts

Status: accepted. It extends [3](0003-charting.md), [17](0017-library.md), [18](0018-public-links.md) and [40](0040-signed-embedding.md).

## Context

People ask of every chart over time what happened on a certain day: a release, a new price, a campaign. The answer is in somebody's head, or in a table that no chart shows.

## What an event is

A name, an optional description, an author, a place, and either a day or a moment.

- **A day is a date without a time zone.** It is the same day on every chart. A moment is a point in time, and each chart shows it as the clocks of its connection do.
- **The place is a folder of the library**, or the personal folder of the author. So the rules for who sees an event are those of [ADR 17](0017-library.md), and there is no new kind of access. Everybody sees what is in a folder of the team, and nobody else but its author and administrators what is personal. Every editor can change events of the team. Only the author and administrators can make one private.
- **The folder also decides on which charts an event is drawn**: those of questions and dashboards in the same folder, or in one inside. What is in the folder at the top is on every chart, and what is personal on every chart that its author looks at. So the campaigns of one team do not fill the charts of another.
- Events have no archive and no versions. If their folder is deleted, they move to the one above, also if its other contents go to the archive.
- The last change wins. Three fields are quickly entered again, so there is no check for a version.

## Events from a question

An event question names a question, its column with the time and its column with the name. Nothing of its rows is stored.

- **It runs with the access of whoever looks**, through `runs.Collect`, the same path as a run from a program. So limits, row-level security, the history and the end of access hold without code of their own. The answer has only the two columns.
- Whoever may not see the question, or has no access to its connection, does not learn that it gives events. If a question that they could see is in the archive, a note says that its events are missing. Viewers do not see the archive, so they do not read its name.
- **It runs once for a page and not for each card**, and only if a chart over time is on the screen. While a dashboard refreshes by itself, the answer stays for five minutes. Several questions run one after the other.
- It gives at most 500 events, the first rows, and one place has at most ten questions. The page says if there are more, and how many rows have no name or no date.
- A column without a time zone, `timestamp`, is what the clock of the chart shows. Nobody can say more about it.
- A stored result is not used. The parameters have their defaults.

## Where a line stands

- **With periods, an event stands at the position of its period**, also if the point is at the first of a month and the event was on the 20th. The point has the sum of the whole month. A line behind it would say that the event came after what it changed, and an event of the last month would be outside of the chart.
- Without periods, it stands at its time.
- Around a change of the clocks, positions are compared as moments where the values have an offset. So an hour that comes twice, a day of 23 hours and a day that begins at one o'clock are right.
- The browser places them, because only it knows the periods of a chart and its width. Events whose marks would touch share a line, whose mark says how many they are.
- The lines are elements over the canvas. They follow the colours of the page, are real buttons, and touch neither the series nor their tooltips. Only the mark takes the pointer. The line often lies on the middle of a bar, which has to stay within reach. The toolbar is one stop of the Tab key, after the parts of the chart ([ADR 46](0046-going-deeper-with-a-click.md)), whose name says so. Each has arrows of its own.
- A line is thin, dotted, upright and grey, with a mark at its top. It has the colour of quiet text, which can be read in every [theme](0047-colour-themes.md), and between its dots that of the ground, so that it is seen on a bar too. A goal is dashed, lies, and has its name beside it. No series has this grey.

## Visitors

**Public links and embeds show no events unless somebody chooses it.** Then they show exactly the events that this person has read in the dialog. They are stored one by one for each link.

- An event that somebody writes later is not there. With "all events of the folder", every note in that folder would be public from then on, and its author would not know it.
- The web app sends the identifiers of what was on the screen, each with the time of its last change. If an event says something else by then, the server refuses it, so nobody publishes a text that they have not read. The server takes only events that everybody sees and that are drawn on the dashboard, and refuses all others alike. So nobody can publish what is personal, not even their own.
- **The choice ends when the event is not drawn there any more**, because the event, the dashboard or a folder moved, or because one of them became private. It does not come back with them: by then the event can say something that nobody read.
- Whoever moves a dashboard or a folder reads before which events visitors stop to see. After a drag, the message says it.
- Whoever changes an embed for another reason changes nothing about its events. New ones are listed apart, and have to be added.
- An event that gets another name after it was chosen has it there too: the form says before that people without an account see it, and the audit log has the change.
- **Events from questions never go to visitors.** Nobody could read them before, because the rows change.
- A visitor gets the name, the description and the time of an event, no identifier, no author and no folder. If there are none, nothing says so. A moment comes as the clock of the connection shows it, because visitors do not learn its time zone.

## Alternatives

- **An event belongs to one dashboard or question**: nothing new to understand, but the same release would have to be entered for each.
- **Events only from a table of the customer**: that is what the event question does. Most teams have no such table, and Plotgres only reads.
- **The server puts the events into the result of each card**: then ten cards ask ten times, and a stored result would have the events of its time.
- **Vertical lines of ECharts**, as for goals: they cannot be reached with the keyboard or named by a screen reader.
- **Names written beside the lines**: two events in a week cover each other, and names would be on every screen that somebody shares.

## Consequences

- Exported files, reports, alerts, maps, pivot tables and the public API have no events. The API has only `hide_events` of a visualization, so that a program which saves a question does not turn them on again.
- Somebody with a time zone that their browser does not know sees days, and no moments.
- An event outside of the times of a chart is not drawn, and no note says so.
