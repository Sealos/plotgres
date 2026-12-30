# Share a dashboard

<!--
title: Share a PostgreSQL dashboard with a link
description: Share a dashboard with colleagues, with anyone through a public link, or embedded in another site, and check which tables a link makes public.
-->

Open a dashboard and press **Share**. There are three ways to share it:

| With | How | They see |
|---|---|---|
| People with an account | Copy the address and send it to them | The cards whose data they have access to |
| Anyone else | Make a public link | What the person who made the link has access to, without signing in |
| People who sign in to another site, such as your customers | [Let that site sign a token for each visitor](embedding.md) | Only their own rows |

If you're an editor or administrator, **Share** also tells you how many people with an account can't see some of the cards because they have no access to a connection. It also names the filters whose [list of values](daily-use.md#lists-to-choose-from) these people don't get. Administrators see who these people are and can give them access there.

Only the owner and administrators can open a dashboard in a personal folder. To share it, move it to a team folder first. **Share** has a button for that.

## Allow public links

Public links are off until an administrator turns on **Allow public links** under **Settings**, in the section **Public links**, and saves. You can also set [`PLOTGRES_PUBLIC_LINKS`](configuration.md#all-settings) to `true` or `false`, and then it can't be changed in the app.

Read [what a public link means for your data](security.md#public-links) first.

Turning public links off stops all of them at once. They work again when you turn the setting back on. To end a link permanently, revoke it.

## Make a public link

You need to be an editor or administrator, with access to every card that the link would show.

1. Under **Share**, choose the whole dashboard or a single card.
2. Choose when the link ends. The default is 30 days.
3. Check the [list of tables](#see-which-tables-are-public) that the link uses, and press **Create public link**.
4. Copy the link. It is shown only once, because Plotgres stores only a hash of it. If you lose it, make a new one.

A public link always shows the current dashboard, including changes made later. Everyone who can edit the dashboard sees it marked as **Public**.

If a card is slow, give its question a [schedule](daily-use.md#schedules). Visitors then get the stored result, without a query to your database.

### What visitors see

Visitors see the text, charts and tables on the dashboard, and can change most [filters](#filters). They don't see the SQL, the descriptions of questions, the names of your databases or who made what, and they can't export data.

**In a table, visitors can read every column that isn't [hidden](daily-use.md#tables).** They also get the values of a hidden column if a link in the table uses them in its address. Renaming a column in the query makes it visible again, so leave anything that must never be public out of the question.

In charts, maps and pivot tables, visitors get only the columns that are drawn, but all of their rows. A chart that uses a column missing from its result shows nothing.

A KPI card or gauge sends only the first row. If the query returned more rows and the first isn't the latest, the page says that the value is the first or the oldest of several. It doesn't reveal the date or the number of rows. To show the latest month, sort the question with the newest first. To show every month, use a line chart.

Links in tables work if they lead to other sites. Links to pages in Plotgres are left out. A click on a card can filter the page if you [set that up](daily-use.md#choose-what-a-click-does) and visitors can change each of those filters. All other clicks do nothing: visitors can't drill down to the rows behind a value, see what changed, or open another dashboard.

Tabs with nothing to show are left out. To start on a different tab, open the link, choose the tab and copy the address. A link to a single card has no tabs, and keeps working if you move the card to another one.

Some connections never appear in public links: those that [tell the database who runs a query](security.md#tell-the-database-who-runs-a-query), and those for which an administrator turned on **Never show it in public links and other sites**. Their cards are left out.

### Filters

You can preset filters by adding them after the link, as in `https://plotgres.example.com/shared#<link>?country=Italy`. This doesn't restrict access: anyone can remove them.

Visitors don't get the lists of values unless you turn on **Visitors may see the lists of the filters**. A list shows all of its values, including those that no card shows, such as the names of all your customers.

Without the lists, visitors type a value. A filter that accepts only values from its list then stays at its default and can't be changed, because the response would reveal whether a value is in the list. If it has no default and a card needs a value, visitors never see that card's data. The same applies if the list belongs to the parameter of a question, and the filter doesn't use that same list. The dialog names these filters and cards before you make the link.

### Events

Visitors don't see [events](daily-use.md#event-markers) unless you turn on **Visitors may see events**. The dialog then lists every event they will see, with its description, so read the list first. A link can show at most 200 events. Private events and events from questions are never shown.

Events added later don't appear. To show them, make a new link. If a person edits one of the events you chose, visitors see the change. If [a program](daily-use.md#event-markers) changes one that it sent, visitors no longer see it, because nobody has checked the new text. An event also disappears for good if it is deleted or made private, or if a move to another folder means that it no longer applies to the dashboard.

### When a link stops

A link always uses the current access of the person who made it. If you made the link and lose access to a connection, its cards disappear. The link stops if no cards with data are left, if your account is deactivated, or if you're no longer an editor or administrator. It works again when your access or role is restored, unless somebody has revoked it.

Moving a dashboard to a personal folder or to the archive also stops its links at once. They work again when you move it back to a team folder or restore it. If a single question is archived, its card disappears without a message.

To end a link for good, press **Revoke** beside it. It stops within a second, and queries running for its visitors are cancelled. Anything already on a visitor's screen stays there until the page loads something again.

You can see and revoke the links that you made and, if you own the dashboard, those that others made to it. Administrators see all links in the settings.

### What visitors can print

Visitors can print the page, save it as a PDF, and save a chart as a picture. The output has only what they can see on the page: no hidden columns, no names of questions or connections, and only the events that you chose. From a dashboard embedded in another site, it also leaves out the dashboard's name and description.

Browsers can print the address of the page in the margin, and the address of a public link opens the dashboard. Plotgres hides the link from the address when visitors print with **Print or save as PDF** or Ctrl+P. If they print from the browser's menu, that can happen too late, so they should turn off **Headers and footers** in the print dialog.

## See which tables are public

Before you make a link, the dialog lists the tables that it uses, for each connection. This includes tables that are only joined, and those in subqueries, in optional parts of the SQL and behind views. If visitors may see the lists of the filters, the tables behind those lists are included too. It also names the [lookup tables](daily-use.md#lookup-tables-csv) that the questions use, because their values can reach visitors. For tables and lookup tables that you have no access to, you see only how many there are. Private lookup tables are never on a link. If Plotgres can't find the tables within a few seconds, it asks whether you want to make the link anyway.

Later, editors and administrators who can [explore](daily-use.md) the connection see a globe beside each of these tables: in the SQL editor, in the query builder and on the page of the connection. A collapsed schema has the globe too. Select a table to see which questions on which dashboards use it. A line above the tables says how many are used by public links. Press it to show only those. Administrators can also open **Tables** beside each link in the settings.

**Used by a public link** doesn't mean that the whole table is public. Visitors get only what the cards show, the values in the links of tables, and the lists of the filters if you allowed them. Plotgres doesn't list the columns, because it can't work them out for every question.

### When Plotgres can't tell

A question mark means that a table may be public, but Plotgres can't be sure. This happens when a question calls a database function, which can read any table, or when a question currently fails. The line above the tables says which question it is.

If you fixed something in the database, press **Refresh schema**. Otherwise Plotgres checks a failed question again only after half an hour, because PostgreSQL logs every attempt.

### When the globe changes

The globe disappears when the last link ends or is revoked, or when the question no longer uses the table. If a link is only stopped for now, for example because public links are turned off, there is no globe, but the details of the table still show which questions and dashboards would use it again.

When a view changes in the database, the globes are updated after 5 to 10 minutes, or as soon as you press **Refresh schema**. A question with a [schedule](daily-use.md#schedules) shows its stored result until the next run, so the tables behind that result keep their globe until then.

Tables used by [signed embedding](embedding.md) have two arrows instead of a globe. If a public link uses the table too, it has the globe. If Plotgres can't tell whether one does, there is a question mark beside the arrows.

### What the globe doesn't cover

Plotgres doesn't know where the rows of a table came from. If a job copies `customers` into `report`, a link to `report` marks only `report`. In the same way, a [foreign table](combine-databases.md) is marked, but the table it reads in the other database isn't.

Two connections to the same database share their marks only if they have the same host, port and database name. If one of them uses an [SSH tunnel](security.md#ssh-tunnels) and only the host differs, Plotgres can't tell whether it is the same database, and says so beside its tables.

<a id="show-it-inside-of-another-site"></a>

## Embed it in another site

This shows the same public dashboard to everyone. If each visitor should see only their own rows, read [Show each customer their own data in your site](embedding.md).

1. As an administrator, open **Settings**, add the address of the site to **Sites that may show dashboards in a frame** under **Public links**, for example `https://intranet.example.com`, and press **Save**. You can also set `PLOTGRES_EMBED_ORIGINS`.
2. Make a public link, and copy the **Code for another site** below it into your page.

List each host separately, including subdomains, up to 50 sites. An address can't have a path or a `*`. Hosts with an underscore and IPv6 addresses don't work either, because browsers don't accept them in such a list.

The code uses `/embed` instead of `/shared`. This version of the page has no title and no navigation. Choose its colours in the dialog or in the address:

| Address | Colours |
|---|---|
| `/embed#<link>` | Follow the visitor's device |
| `/embed?theme=light#<link>` | Light |
| `/embed?theme=dark#<link>` | Dark |

If the frame stays empty, look at the browser console. A message about `frame-ancestors` means that a site is missing from the list. With nested frames, every site around the dashboard has to be in it.

A frame with the `sandbox` attribute needs `allow-scripts` and `allow-same-origin`. Add `allow-modals` for printing, and `allow-downloads` for saving charts as pictures.

Anyone can read the list of sites in the headers of `/embed`. If a customer's name is confidential, don't use a host that contains it.

### Its height

The embedded page sends its height to the page around it whenever the height changes. The code from the dialog already handles this. To write your own, listen for this message:

```json
{ "type": "plotgres:height", "height": 812 }
```

`height` is in pixels. Check that `event.origin` is the address of your Plotgres, without a path or a trailing slash, and find the frame whose `contentWindow` is `event.source`. Only sites in the list get the message. The embedded page itself doesn't listen to any messages.

If your site has a content security policy, add the address of your Plotgres to `frame-src`, without a path, and allow the script.

## Limits

These limits keep visitors from slowing down your database and Plotgres for the people who are signed in. Each instance of Plotgres counts separately.

### Queries

- All visitors together can use a quarter of the **Open connections** set for a connection, and the visitors of one link about half of that, but always at least one. Visitors wait behind everyone who is signed in.
- If **Open connections** is 1, a visitor can keep others waiting for up to 30 seconds, so allow at least two.
- A visitor's query stops after 30 seconds, 10,000 rows or 5 MB, or earlier if the connection has lower limits. A table with very many columns can stop before 10,000 rows, at about 10 MB of memory.
- A result is kept in memory and reused for one minute. With a schedule, visitors get the stored result.
- A dashboard that refreshes by itself does so at most once a minute for visitors.

### Requests and memory

- One IP address can send a burst of 300 requests and then 5 per second, with at most 30 running at the same time. People behind the same router share this limit. Opening a dashboard takes one request, plus one for each card.
- One link can get a burst of 3,000 requests and then 50 per second, with at most 60 running at the same time. When there are too many, the page waits and tries again by itself.
- Behind a proxy, set [`PLOTGRES_TRUSTED_PROXIES`](reverse-proxy.md). Otherwise all visitors seem to have the proxy's address and share one limit.
- Results for visitors can take up 32 MB of memory in total, and 16 MB for one link. When there's no room, the page waits and tries again.
- A result is complete before it is sent, so a slow visitor doesn't keep the database busy. They have 30 seconds to receive it.
- Visitors use at most half of the connections to Plotgres's own database, or the only one if there is just one.

### Links and history

- A dashboard can have 50 links. Links that have ended don't count, and are deleted a week later.
- Visitors' queries are in the history without their SQL, and take up at most a fifth of it.
- Visitors never get a [lookup table](daily-use.md#lookup-tables-csv) itself, only the values that the questions return from it.
