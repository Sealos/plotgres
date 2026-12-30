# Move from Metabase or Redash

<!--
title: Move from Metabase or Redash to Plotgres
description: Import PostgreSQL connections, questions and dashboards from Metabase or Redash. See what is converted, what changes and what you set up again.
-->

Plotgres can import connections, questions and dashboards from Metabase or Redash. It shows you a report before it imports anything, and it only reads from the other product, so you can run both until you are ready to switch.

If you have not decided yet, compare Plotgres with [Metabase](guides/metabase-alternative.md) or [Redash](guides/redash-alternative.md) first.

## What you need

You need to be an administrator in Plotgres and in the other product.

| | Tested with | Other versions |
|---|---|---|
| Metabase, free or paid | 58 and 66 | Versions in between should work. Older ones can fail |
| Redash | 10.1 and 26.9 | Versions in between should work |

<a id="in-five-steps"></a>

## Run the import

1. Create an API key in the other product.
   - *Metabase*: go to **Admin**, **Settings**, **Authentication**, **API keys**, and choose the group **Administrators** for the key.
   - *Redash*: open the menu with your name, then **Edit Profile**, and copy the **API Key**. It has your own permissions, so your account must be an administrator.
2. In Plotgres, open **Library**, then the menu with the three dots, and choose **Import from Metabase or Redash**. Choose the product, enter its address and the key, and press **Preview import**. The Plotgres server must be able to reach that address.
3. Read the report. For each database, create a new connection, use an existing one, or leave the database out together with its questions. Leave out the questions and dashboards you no longer need, and keep the personal folder as the destination for now. If you change anything, press **Look again** to update the report.
4. Press **Import**, then enter the passwords of the new connections. Use a database role that [can only read](security.md). Passwords, [SSH tunnels](security.md#ssh-tunnels) and [client certificates](security.md#client-certificates) are never imported, so add them to the connection yourself.
5. Compare the results with the other product, starting with everything marked *Approximated*. When you are happy with them, import again and choose a team folder. This moves your private imports there with their folders, except for [items that stay private](#who-sees-what).

Plotgres does not store the key. When you are done, delete it in Metabase or regenerate it in Redash, so that the old one stops working.

If Plotgres cannot reach the other product, check the [allowed hosts](configuration.md#allowed-hosts). Inside a container, `localhost` is the container itself. Use `https://` if you can: over plain HTTP, anyone on the network path can read the key.

## What the report says

| | Meaning |
|---|---|
| Converted | It should work the same in Plotgres |
| Approximated | It is imported with differences, or with something that Plotgres could not verify. The report explains each one and often suggests a fix |
| Skipped | It is not imported, because it would not run or would silently show different numbers |

Check the numbers you rely on, even in questions marked *Converted*. The import cannot guarantee that a query returns the same result everywhere.

## What the import does not keep

Only PostgreSQL is supported. Connections to other databases are skipped, together with their questions, and the report counts them.

Questions built without SQL in Metabase become SQL questions, using the SQL that Metabase generates for them. Most keep their chart, and the report lists each one that looks different or becomes a table. Compared with a question built in the Plotgres query builder, an imported one has some limits:

- [Drill-down](daily-use.md#drill-down) is not available, so a click cannot show the rows behind a value or what changed. It can still filter the dashboard or open another page.
- It cannot be edited in the query builder, only as SQL, which requires the [access level SQL](getting-started.md#roles-and-access-levels).
- Other questions cannot [start from it](daily-use.md#start-from-another-question).

Rebuild the questions that people explore or edit themselves in the [visual query builder](daily-use.md#visual-query-builder).

## Who sees what

Everything you import goes into your personal folder unless you choose a team folder. Only you and other administrators can see it there.

In a team folder, everyone with an account sees the names of questions and dashboards, and the texts on dashboards. Only people with access to a connection see the results of its questions. A new connection is limited to administrators until you [give others access](getting-started.md#roles-and-access-levels).

Some things stay private even if you choose a team folder: Metabase questions and dashboards in personal or restricted collections, and Redash drafts. You can share them one by one later.

Users, groups and permissions are not imported.

## Import again

You can repeat the import as often as you like without creating duplicates.

- Changes made only in the other product are imported.
- Questions and dashboards that someone changed in Plotgres stay as they are, unless you choose in the report to replace them with the version from the other product.
- Anything in the Plotgres archive stays there. If something was deleted for good, the report offers to import it again.
- Deleting something in the other product does not delete it in Plotgres.
- If a question or dashboard is shared in Plotgres but has since become private or restricted in the other product, it is only updated if you choose that in the report. Everyone who can see it in Plotgres would see the new version.
- Private imports of another administrator stay private until that person shares them.
- If you replace a chart of a Redash query with a new one, the new chart updates the existing question. If more than one of the query's charts or tables has gone since the last import, Plotgres cannot match them and creates a new question.

If the other product has moved to a new address, choose the earlier installation in the form, enter the new address and tick **It is the same installation at a new address**. Otherwise Plotgres treats a moved Redash as a new installation and updates nothing.

### What an update can break

For each update, the report says what would be removed or stop working, and who else would see the new version. These are the same warnings as when you [restore an earlier version](daily-use.md#version-history).

- Visitors of a [public link](sharing.md) or an [embedded dashboard](embedding.md) see the new version at once, including new cards. On an embedded dashboard, cards that a signed filter does not act on stay hidden.
- A card that was removed and added again in the other product counts as a new card. A public link to the old card stops working for good.
- A filter that was removed in the other product is removed in Plotgres too. Renaming a filter does not affect it, but Redash filters have no IDs, so Plotgres can only recognize a renamed one by what it acts on.
- A signed filter of an [embedded dashboard](embedding.md) can stop working, and visitors then see nothing until an editor chooses the signed filters again.

Signed filters prevent customers from seeing each other's data. An update therefore keeps a signed filter only if it has the same type as before and is used in the same place in the SQL of each question. The filter stops working if someone connected it to a different column, changed the SQL of one of these questions, or recreated all of its cards. Any change to the SQL counts, except to comments, whitespace and parameter names. If the filter also acts on new cards, the report says how many. **Check that it filters those cards correctly**, because Plotgres cannot tell.

To prepare the report, Plotgres makes the updates in a transaction and rolls it back. Anyone who saves one of the affected questions or dashboards in the meantime has to wait. If something relevant changes before you press **Import**, such as a new public link, nothing is imported and you have to look at the report again.

## From Metabase

| In Metabase | In Plotgres |
|---|---|
| SQL questions | The same SQL, with its parameters |
| `{{name}}` | The same, with the type text, number, date or boolean |
| `[[ … ]]` | The same |
| Field filters | The condition they stand for, written into the SQL, such as `[[AND country = ANY({{country}})]]`. Date filters become a period |
| Snippets, and `{{#12}}` | Their SQL is copied into the question. Later changes to the original have no effect on it |
| Questions built without SQL, models and metrics | The SQL that Metabase generates. You edit it as SQL, not in the query builder |
| Line, area, bar, pie, scatter, number, pivot table and table | The same types, in the colours of Plotgres. A pivot table with more than one field for rows, columns or values becomes a table, and totals are left out |
| Lines and bars in one chart, a second axis, a goal line | The same. In a chart with bars, only lines can use the second axis |
| Pin maps | [Maps](daily-use.md#maps) with the same places. Clicking a place shows the other columns |
| Table columns: order, hidden columns, headings, number and date formats, links to other sites | [The same settings](daily-use.md#tables). Dates get the closest format that Plotgres has |
| Rules for cell colours | The same rules, with the closest of five colours |
| Shading in a pivot table | **Shade by value** |
| Funnels, gauges and maps of countries | [Funnels](daily-use.md#funnels), [gauges](daily-use.md#gauges) with the same ranges, and [maps of regions](daily-use.md#maps-of-regions) |
| Treemaps | [Treemaps](daily-use.md#treemaps) with the same columns. Areas that were renamed or hidden in Metabase appear again under their original names |
| Pies with several rings | [Sunbursts](daily-use.md#sunbursts) with the same rings |
| Progress bars | A gauge from zero to the goal |
| Sankey diagrams | [Sankey diagrams](daily-use.md#sankey-diagrams) with the same columns. Colours and the alignment of the names are left out |
| Waterfall charts | [Waterfall charts](daily-use.md#waterfall-charts), with or without the total as in Metabase. Colours are left out. Metabase sorts steps that are dates or numbers, while Plotgres keeps the order of the rows |
| Box plots | [Box plots](daily-use.md#box-plots). PostgreSQL calculates the quartiles, in SQL that the import wraps around the question. The mean is left out |
| Dashboards | Tabs, cards in the same positions, headings, texts, and filters with their connections to cards, including questions built without SQL |
| Collections | Folders, up to 4 levels |

These are converted differently or left out:

| In Metabase | What the import does |
|---|---|
| Charts that group numbers, such as a histogram | A bar chart with the groups that Metabase made. For a [histogram](daily-use.md#histograms), build the question again in the query builder |
| Maps of states or custom regions | A table. Plotgres only has [maps of countries](daily-use.md#maps-of-regions) |
| Region maps whose export does not name the regions | A map of countries if the column's semantic type in Metabase or its name shows that it holds countries, otherwise a table. The report tells you which |
| Heat maps and grid maps | A map with points |
| A custom order of funnel steps | The steps follow the order of the rows, so sort them in the SQL |
| Trend lines, stacking to 100%, point sizes in scatter charts, and a different chart type for some of the groups | The chart without them |
| A number with its trend | A line chart |
| Click behaviour | Left out. Set it again with [**What a click does**](daily-use.md#choose-what-a-click-does) in the menu of the card. The next import keeps your choice |
| Embedded web pages on dashboards, and mini bars and images in cells | Left out |
| Colour rules for a whole row, colour ranges in a table, and rules for texts that contain, begin or end with something | Left out |
| A second axis that Metabase added automatically | All series use the first axis, unless someone chose the second one in Metabase. The report lists these charts |
| A goal line whose value comes from another question, and a separate panel for each series | The chart without them |
| A chart that combines several questions | Only the first question |
| Display settings that a dashboard card changes | The card looks like its question. **A column hidden only on the card is visible in Plotgres**, and the report names it |
| More than 20 tabs | The cards of the extra tabs go on the last one |
| A dashboard filter with a different operator from the field filter in the SQL, such as "is not" instead of "is" | The filter is not connected to that card |
| Number ranges as a filter | Two parameters, which you connect to filters yourself |
| X-rays | Not available |

## From Redash

| In Redash | In Plotgres |
|---|---|
| Queries | The same SQL, with its parameters |
| `'{{ name }}'` | `{{name}}`, without the quotes. Plotgres sends the value to PostgreSQL separately from the SQL, which prevents SQL injection |
| `'%{{ name }}%'` | `('%' \|\| {{name}} \|\| '%')` |
| `IN ({{ names }})` with several values | `= ANY({{names}})` |
| Date ranges | A period. In Plotgres, its end is the first day after the period, so `'{{ r.end }}'` becomes `({{r.end}}::date - 1)` |
| Dropdown lists, including those from a query | The same |
| Several charts of one query | One question for each chart, all with the same SQL |
| Line, column, area, pie, scatter, counter, pivot table and table | The same types, in the colours of Plotgres. A pivot table that counts, or has more than one field for rows or columns, becomes a table |
| Lines and columns in one chart, and a second axis | The same. In a chart with bars, only lines can use the second axis |
| Funnels and maps of countries | [Funnels](daily-use.md#funnels) and [maps of regions](daily-use.md#maps-of-regions). Redash can sort the funnel steps itself. In Plotgres they follow the order of the rows, and the report says so |
| Box plots | [Box plots](daily-use.md#box-plots), with SQL for the quartiles wrapped around the query. Redash counts missing numbers as 0 and calculates quartiles slightly differently, so the boxes can differ a little |
| Maps with markers | [Maps](daily-use.md#maps) with the same places and groups. Choose again which columns to show when someone clicks on a place |
| Table columns: order, hidden columns, titles, number formats, links | [The same settings](daily-use.md#tables). Dates use the format of Plotgres |
| Dashboards | Cards in the same positions, texts, and parameters as filters. A parameter or a fixed value that belongs to one card becomes a filter that acts only on that card. Anyone who opens the dashboard can change a value that was fixed before |
| Tags | Tags |

These are converted differently or left out:

| In Redash | What the import does |
|---|---|
| A parameter that is part of the SQL itself, such as `ORDER BY {{ column }}` or a table name | The query is skipped. Write a question for each case, or use `CASE {{column}} WHEN 'total' THEN total END` |
| Conditions in the SQL, such as `{{#name}} … {{/name}}` | The query is skipped. Use `[[ … ]]` in Plotgres |
| Cohorts, word clouds, heat maps | A table |
| Sunbursts | A [sunburst](daily-use.md#sunbursts) if the SQL names its columns `stage1`, `stage2` and so on, and `value`. Rows with `sequence`, `stage` and `node` become a table. Where a path ends early, Redash leaves a gap and Plotgres shows `NULL` |
| Sankey diagrams | A table, because Redash reads the steps from other columns. The guide has [SQL to convert the query](daily-use.md#sankey-diagrams-from-redash) |
| A box plot whose query also provides the values of a list | A table, so that the list keeps working. If the query has another chart, the list uses the question made from that chart, and the box plot is kept |
| Maps of US states or of Japan | A table. Plotgres only has [maps of countries](daily-use.md#maps-of-regions) |
| Images and HTML in cells, and links whose text differs from the value of the column | The value |
| Ranges with times, such as the last 24 hours | A period of whole days |
| A date parameter that defaults to today | No default. Use a period, or `current_date` in the SQL |
| Filters on a result, such as `country::filter` | Left out |
| Queries on the results of other queries, and sources other than PostgreSQL | Skipped. To query several PostgreSQL databases at once, [combine them](combine-databases.md) |

"Last 7 days" in Redash starts 7 days ago and includes today, which makes 8 days. The import keeps those 8 days.

<a id="for-both"></a>

## Both products

The time zone and the first day of the week are settings of the connection in Plotgres. A new connection takes them from Metabase. Redash has neither, so set them yourself.

Alerts, schedules and subscriptions are counted in the report but not imported, so that nobody gets a message twice. Create the [alerts](daily-use.md#alerts), [reports](daily-use.md#reports) and [schedules](daily-use.md#schedules) you still need in Plotgres, and turn off the old ones.

Public links, embedded dashboards, query history and earlier versions are not imported. If you create new links or embeds in Plotgres, replace the old addresses.

Hidden columns stay hidden, including in the table beside a chart. **Hiding a column does not protect its data**: anyone who can open the question can still read it, for example in an export. Check these questions before you share them, especially where the report names a column.

Texts on dashboards keep their headings, lists, bold, italic, code and links. [Other Markdown](daily-use.md#texts-on-a-dashboard), such as tables and images, appears as plain characters. Links without a host, such as `/dashboard/12`, point to pages of the other product. In dashboard texts they no longer work, so replace them with full addresses. In table cells they are left out.

These limits apply:

- An installation with more than 5,000 questions (or queries, in Redash) or 1,000 dashboards cannot be imported.
- One import can create connections to at most 15 database servers. If you have more, leave some out and add them with another import.
- A dashboard can have at most 100 cards and 20 filters. Any beyond that are left out.
