# Move from Metabase or Redash

<!--
title: Move from Metabase or Redash to Plotgres
description: Import PostgreSQL connections, questions and dashboards from Metabase or Redash. What is kept, what is different, and what you do by hand.
-->

Plotgres can read an installation of Metabase or Redash, show what would become of its connections, questions and dashboards, and import them. The other product is only read. It goes on as before, so you can use both until you are sure. If you have not decided yet, compare it with [Metabase](guides/metabase-alternative.md) or [Redash](guides/redash-alternative.md) first.

## What the import does not keep

- **Only PostgreSQL is imported.** Questions that ask another kind of database are skipped, and so are the connections to it. The report counts them.
- **What was made without SQL there becomes a question in SQL here.** Plotgres takes the SQL that Metabase makes of it. The numbers are there, and usually the chart too: the report names each one that looks different or becomes a table. But this is different from a question that you build in Plotgres:
  - A click cannot [go deeper](daily-use.md#drill-down): it does not show the rows behind a value, and does not say what changed. It can still filter the dashboard or open a page.
  - Only people with [the level SQL](getting-started.md#roles-and-access-levels) can change it, and not in the query builder.
  - No other question can [start from it](daily-use.md#visual-query-builder).

  Build the few questions again that people really explore or change themselves.

## What you need

You need to be an administrator in both.

| | Tested with | Others |
|---|---|---|
| Metabase, free or paid | 58 and 66 | Versions between them should work. Older ones can fail |
| Redash | 10.1 and 26.9 | The versions between them should work |

## In five steps

1. **Make a key there.**
   - *Metabase*: **Admin**, **Settings**, **Authentication**, **API keys**. Choose the group **Administrators**.
   - *Redash*: your name, **Edit Profile**, **API Key**. It is yours, so you have to be an administrator there.
2. **Look.** In Plotgres, open **Library**, the menu with the three dots, and **Import from Metabase or Redash**. Enter the address, as the server of Plotgres reaches it, and the key. Nothing is imported yet.
3. **Read the report and choose.** For each database, make a new connection or use one that you have. Leave out what nobody needs. Everything is private to you at first.
4. **Import**, and enter the passwords of the new connections. Passwords are never imported, and neither are [SSH tunnels](security.md#ssh-tunnels) and [client certificates](security.md#client-certificates), which you add to the connection yourself. Use a role that [can only read](security.md).
5. **Compare** what is marked *approximated* with the numbers there. Then import again and choose a folder of the team. What is still private moves there, with its folders.

Delete the key there when you are done. Plotgres does not store it.

If Plotgres cannot reach the other product, look at [the allowed hosts](configuration.md#allowed-hosts). From a container, `localhost` is the container itself. Without `https://`, everyone on the way can read the key.

## Who sees what

- **Private at first.** Only you and other administrators see what you import, unless you choose a folder of the team.
- **In a folder of the team**, everyone with an account sees the names, and the texts on dashboards. The results of a question are for those who may use its connection. A new connection is only for administrators until you [give others access](getting-started.md#roles-and-access-levels).
- **What not everybody could see there stays private**: personal collections and collections that are closed to some people in Metabase, and drafts in Redash. You can share each of them later.
- Users, groups and permissions are not imported.

## Import again

You can import as often as you want. Nothing is there twice.

- What changed only there is updated.
- What somebody changed here stays, unless you choose in the report to take it from there again.
- What somebody deleted here stays deleted.
- What others see here, and not everybody may see there any more, is only updated if you choose it.
- A new chart of a query in Redash updates the question of the table or chart that has gone since the last import, if there is only one. Otherwise it is a new question.
- What another administrator imported for themself stays theirs until they share it.
- What was deleted there stays here.

**Before you import again**, the report says for each dashboard and question that is updated what goes or stops here, and who else sees the new version. These are the same sentences as when you [go back to an earlier version](daily-use.md#version-history):

- **A dashboard with a [public link](sharing.md)** or [on another site](embedding.md) shows the new version there at once, also cards that somebody added in the other product.
- **A card that was removed there and added again** is another card here. A public link to only that card ends, and its address never works again.
- **A filter that was removed there** goes here too. A filter that only has another name there stays the same one here. Redash has no identifiers for filters, so there it has to be clear from what the filter acts on.
- **A signed filter of an [embedded dashboard](embedding.md)** keeps the customers of the other site apart. So its signature goes on only if it is certain that the filter acts on the same as before: with the same type, in the same place of each question. If somebody connected it with another column there, changed the SQL of one of these questions, or made all of its cards anew, visitors see nothing until an editor chooses the filters again. Plotgres cannot tell a harmless change of the SQL from another one. Only comments, spaces and the names of parameters do not count. Whether the filter acts on a new card as it should, only you can see: the report names the number of such cards.

To find this out, Plotgres makes the updates and takes them back. Until the report is there, others who save one of these dashboards or questions have to wait. If something of it changes before you press **Import**, such as a new public link, nothing is imported, and you look again.

If the other product got a new address, choose the earlier installation in the form, enter the new address and say that it is the same installation. Otherwise Redash counts as another installation.

## What the report says

| | Meaning |
|---|---|
| Converted | It does the same here |
| Approximated | It is there, and something is different or cannot be known. The report says what, and what you can do |
| Skipped | It is not imported, because it would not run, or would show other numbers without saying so |

Nobody can prove that a query gives the same everywhere. So compare the numbers that matter, also of what is converted.

## From Metabase

| There | Here |
|---|---|
| Questions in SQL | The same SQL, with its parameters |
| `{{name}}` | The same. A text, a number, a date, or true or false |
| `[[ … ]]` | The same |
| Field filters | The condition that they stand for, in the SQL, such as `[[AND country = ANY({{country}})]]`. Dates become a period |
| Snippets, and `{{#12}}` | The SQL itself. A change of the original does not reach it any more |
| Questions made without SQL, models and metrics | The SQL that Metabase makes of them. You change them as SQL, not in the query builder |
| Line, area, bar, pie, scatter, number, pivot table and table | The same kinds. The colours are those of Plotgres |
| Lines and bars in one chart, a second axis, a goal line | The same. In a chart with bars, only lines can have the second axis |
| Maps of points | [Maps](daily-use.md#maps) with the same places. The other columns are what people read when they click on one |
| Columns of a table: order, hidden ones, headings, formats of numbers and dates, links to other sites | [The same settings](daily-use.md#tables). Dates have the nearest of the forms of Plotgres |
| Rules for the colours of cells | The same rules, with the nearest of five colours |
| Shading in a pivot table | **Shade by value** |
| Funnels, gauges and maps of countries | [Funnels](daily-use.md#funnels), [gauges](daily-use.md#gauges) with the same ranges, and [maps of regions](daily-use.md#maps-of-regions) |
| Sankey diagrams | [Sankey diagrams](daily-use.md#sankey-diagrams) with the same columns. Colours and the alignment of the names are left out |
| Progress bars | A gauge from zero to the goal |
| Box plots | [Box plots](daily-use.md#box-plots). The browser works out the quartiles there, and PostgreSQL does here: the import puts the SQL for it around that of the question. The average is left out |
| Dashboards | Tabs, cards at their places, headings and texts, and filters with what they act on, also on questions made without SQL |
| Collections | Folders, up to 4 levels |

**What Plotgres does not have**, and what becomes of it:

- *Waterfall charts*: bars.
- *Groups of numbers, such as a histogram*: a bar chart with the groups that Metabase made. For a [histogram](daily-use.md#histograms), make the question again in the query builder.
- *Maps of states or of regions that somebody added*: a table. Plotgres has only [countries](daily-use.md#maps-of-regions).
- *A map whose export does not say which regions it shows*: a map of countries if its column has countries, by its meaning in Metabase or its name, and a table otherwise. The report says so.
- *The order that somebody gave the steps of a funnel*: the steps are in the order of the rows, so sort them in the SQL.
- *Maps of heat or of squares*: a map with points.
- *Trend lines, stacking to 100 %, sizes of the points of a scatter chart, other forms for some of several groups*: the chart without them.
- *The trend of a number*: a line.
- *What happens after a click*: left out. Choose it again with [**What a click does**](daily-use.md#choose-what-a-click-does) in the menu of the card. The next import keeps that.
- *Frames with other sites, small bars and pictures in cells*: left out.
- *Rules for colours that Plotgres does not know*: those for a whole row, for a range of colours in a table, and for texts that contain, begin or end with something are left out.
- *A second axis that nobody chose*: Metabase gives one to numbers of different sizes when it draws them. Here a series is on the first axis if nobody chose one for it there. The report names these charts.
- *A goal whose number comes from another question*, and *a panel for each series*: the chart without them.
- *A chart that is made of several questions*: the first one. In Metabase, a card of a dashboard can also change how its question looks. Here it looks as the question does.
- *More than 20 tabs*: the cards of the others are on the last one.
- *A filter of a dashboard that compares in another way than the field filter in the SQL*, such as "is not" with one for "is": it is not connected.
- *Ranges of numbers as a filter*: two parameters, which you connect with filters yourself.
- *Explorations by clicking, X-rays, and several databases other than PostgreSQL*: nothing.

## From Redash

| There | Here |
|---|---|
| Queries | The same SQL, with its parameters |
| `'{{ name }}'` | `{{name}}`, without the quotes. Plotgres gives PostgreSQL the value apart from the SQL, so nobody can put SQL into it |
| `'%{{ name }}%'` | `('%' \|\| {{name}} \|\| '%')` |
| `IN ({{ names }})` with several values | `= ANY({{names}})` |
| Date ranges | A period. Its end is the first day after it, so `'{{ r.end }}'` becomes `({{r.end}}::date - 1)` |
| Dropdown lists, also from a query | The same |
| Several charts of one query | A question for each, with the same SQL |
| Line, column, area, pie, scatter, counter, pivot table and table | The same kinds. The colours are those of Plotgres |
| Lines and columns in one chart, and a second axis | The same. In a chart with bars, only lines can have the second axis |
| Funnels and maps of countries | [Funnels](daily-use.md#funnels) and [maps of regions](daily-use.md#maps-of-regions). Redash can sort the steps itself. Here they are in the order of the rows, and the report says so |
| Box plots | [Box plots](daily-use.md#box-plots), with SQL for the quartiles around that of the query. Redash takes 0 for a missing number, and works out quartiles in a slightly different way, so the boxes can differ a little |
| Maps with markers | [Maps](daily-use.md#maps) with the same places and groups. Choose there what people read when they click on one |
| Columns of a table: order, hidden ones, titles, formats of numbers, links | [The same settings](daily-use.md#tables). Dates are written as Plotgres writes them |
| Dashboards | Cards at their places, texts, and parameters as filters. A field or a fixed value of one card becomes a filter that acts only on that card |
| Tags | Tags |

**What Plotgres does not have**, and what becomes of it:

- *A parameter that is a part of the SQL*, such as `ORDER BY {{ column }}` or the name of a table: the query is skipped. Write a question for each case, or `CASE {{column}} WHEN 'total' THEN total END`.
- *Conditions in the SQL*, such as `{{#name}} … {{/name}}`: the query is skipped. `[[ … ]]` does this here.
- *Cohorts, sunburst charts, word clouds, heat maps*: a table.
- *Sankey diagrams*: a table, because Redash reads them from other columns than Plotgres does. The guide has [the SQL that turns one into the other](daily-use.md#sankey-diagrams-from-redash).
- *A box plot whose query also gives the values of a list*: a table, so that the list stays. If the query has another chart, the list comes from that one, and the box plot stays too.
- *Maps of the states of the USA or of Japan*: a table. Plotgres has only [countries](daily-use.md#maps-of-regions).
- *Pictures and HTML in cells, and links that show another text than the value of their column*: the value.
- *Ranges with times, such as the last 24 hours*: a period of whole days.
- *A date that is always today*: no default. Use a period, or `current_date` in the SQL.
- *Filters over a result*, such as `country::filter`: left out.
- *Queries over the results of queries, and sources other than PostgreSQL*: skipped. To ask several PostgreSQL databases at once, [combine them](combine-databases.md).

"Last 7 days" of Redash begins 7 days ago and has today too. That makes 8 days, and so it does here.

## For both

- **Time zone and first day of the week** belong to the connection here. A new connection takes over those of Metabase. Redash has none, so choose them.
- **Alerts, schedules and subscriptions** are counted in the report and not imported, so that nobody gets a message twice. Make them again under [Alerts and Reports](daily-use.md), and turn them off there.
- **Public links and embedded dashboards** are not imported. Their addresses would be others in any case.
- **History** of queries and of changes stays there.
- **Hidden columns** are hidden here too, also in the table beside a chart. Whoever may open the question can still read them, for example in an export. **Look at them before you share them**, above all where the report names one.
- **Texts** on dashboards are formatted: headings, lists, bold, italic, code and links. [What else Markdown has](daily-use.md#texts-on-a-dashboard), such as tables and pictures, is shown as it was written. A link to a page of the other product without its host leads nowhere here.
- **Links in cells** that have no host led to pages of the other product, and are left out.
- One import reads at most 5,000 questions and 1,000 dashboards, and adds databases on at most 15 servers. A dashboard has at most 100 cards and 20 filters.
