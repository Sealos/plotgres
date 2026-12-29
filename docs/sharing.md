# Share a dashboard

<!--
title: Share a PostgreSQL dashboard with a link
description: Share a dashboard with colleagues, with anyone through a public link, or inside another site, and see which tables a link makes public.
-->

There are three ways to share a dashboard. Open it and press **Share**.

| With | How | They see |
|---|---|---|
| People who have an account | Copy the address there, and send it to them | The cards whose data they have access to |
| Everybody else | Make a public link | What the maker of the link has access to. Nobody has to sign in |
| People who sign in at another site, such as your customers | [Let that site sign what each of them sees](embedding.md) | Only their own rows |

**Share** says how many people with an account will not see some of the cards, because they have no access to a connection. It also names the filters whose [list of values](daily-use.md#lists-to-choose-from) these people do not get. Only administrators read who they are, and can give them access there. If the dashboard is in a personal folder, only its owner and administrators can open the address. **Share** says so, and offers to move it.

Public links are off until an administrator allows them.

## Allow public links

An administrator opens **Settings**, then **Public links**, and turns on **Allow public links**. To decide it outside of Plotgres, set [`PLOTGRES_PUBLIC_LINKS`](configuration.md#all-settings) to `true` or `false`. Then it cannot be changed in the app.

**Turning it off stops every link at once.** They work again when you turn it on again. To end a link permanently, revoke it.

Read [what a public link means for your data](security.md#public-links) first.

## Make a public link

Editors and administrators can make one, if they have access to every card that it would show. Under **Share**, choose the whole dashboard or one card, and when the link ends. Then copy the link. **It is shown only once**, because Plotgres keeps only a hash of it. If you lose it, make a new one.

- Everybody who has the link sees the texts, the charts and the tables, and can change the filters. They see later changes of the dashboard too, so it is marked as **Public** for everyone who can edit it.
- **Of a table they can read all columns that are not [hidden](daily-use.md#tables).** Of a chart, a map, a key figure and a pivot table they get only the columns that it draws, but all rows of them, except that a key figure has only its first row. If it is the oldest of several, or only the first, the page says so. They do not learn how many rows there are, nor the date of this one. To show the latest month, sort the question with the newest first, and to show every month, draw a line. If a link in the table has the value of a hidden column in its address, they get that column too. A column that gets another name in the query is not hidden any more, so leave out of the question what must never be public. A chart that names a column which its result does not have shows nothing.
- **Links in tables** to other sites work. Those to pages of Plotgres are left out, and nothing says that they exist.
- **A click on a card** can filter the page, if you [chose that](daily-use.md#choose-what-a-click-does) and visitors can change each of these filters. Every other click does nothing for them: they see no rows behind a value, not what changed, no drill-down and no other dashboard, and nothing says that there is one.
- They do not see the SQL, the names of your databases or who made what, and cannot export. Descriptions of questions are left out too.
- **The link runs with your access**, as it is at that time. Cards that you lose access to disappear. The link stops if nothing is left, if you are deactivated, or if you are not an editor any more. If that is given back to you, it works again, unless someone revoked it.
- **A private dashboard has no public link.** If the dashboard is moved to a personal folder or to the archive, its links stop at once, and work again when it is shared or restored. A question in the archive disappears from it without a word.
- **Lists of filters** are not shown unless you turn on **Visitors may see the lists of the filters**. A list shows all of its values, also those that no card shows. Without it, visitors type a value. **A filter that takes only the values of its list then keeps its default**, and visitors cannot change it: otherwise the answer would tell whether a value is in the list. If it has no default and a card needs a value, visitors never see the data of that card. The dialog names both before you make the link. The same holds if the parameter of a question has such a list and the filter does not show the same one.
- **[Events](daily-use.md#event-markers)** are not shown unless you turn on **Visitors may see events**. The dialog then lists every event that they will see, with its description. Read it first. Events that someone writes later are not added: make a new link to show them. If someone changes one of these events, visitors see the change. If [a program](daily-use.md#event-markers) changes one that it sent, they do not see it any more, because nobody has read what it says now. If an event is deleted, becomes private, or the event or the dashboard moves so that the event does not belong to it any more, it disappears and does not come back. Private events and those from questions are never shown.
- Cards of some connections are always left out: those that [tell the database who runs a query](security.md#tell-the-database-who-runs-a-query), and those that an administrator set to **Never show it in public links and other sites**.
- To revoke a link, press **Revoke** beside it. It stops within a second, and what runs for a visitor ends. What is on a screen already stays there until the page loads something again. You see the links that you made and, if you own the dashboard, also those of others. Administrators see all of them in the settings.
- You can preset filters. Add them after the link, as in `https://plotgres.example.com/shared#<link>?country=Italy`. This is not a protection: everybody can remove them.
- **Tabs** that show nothing to visitors are left out. To begin with another tab than the first, open the link, choose the tab, and copy the address. A link to one card has no tabs, and goes on working when the card moves to another one.

Many people can look at the same time, so their queries have [small limits](#limits). If a card is slow, give its question a [schedule](daily-use.md#schedules). Then visitors see the stored result at once, and your database does nothing.

### What visitors can print

Visitors can print the page or save it as a PDF, and save a chart as a picture. They get what they see on the page and nothing more: no hidden columns, no names of questions or connections, and only the events that you chose. Inside of another site, the paper has no name and no description of the dashboard, as the frame shows none.

The browser can write the address of the page at the edge of the paper, and the address of a public link opens the dashboard. So the link is not in the address while **Print or save as PDF** or Ctrl+P prints. If a visitor uses the menu of the browser, this can come too late. Then turn off **Headers and footers** in the dialog.

## See which tables are public

**Before you make a link**, the dialog lists the tables that it uses, for each connection: also those that a question only joins, those in a subquery or in an optional part of the SQL, and those behind a view. If visitors may see the lists of the filters, it has the tables of these lists too. It also names the [lookup tables](daily-use.md#lookup-tables-csv) that the questions use, because their values reach visitors, unless your access does not let you see them. A private list is never on a link. If Plotgres cannot find the tables within a few seconds, it asks whether you want to make the link without knowing them.

**Later**, everybody who may [explore](daily-use.md) a connection sees a globe beside these tables, wherever Plotgres lists them: beside the SQL editor, in the query builder and on the page of the connection. A schema that is closed has it too. Choose the table to see which questions on which dashboards use it. The line above the tables counts them, and shows only these when you press it. Administrators can also open **Tables** beside each link in the settings.

- **"Used by a public link" does not mean that all of a table is public.** People see what the cards show. Plotgres does not name the columns, because it could not do so for every question, and a list that is not complete would make the others look safe.
- **A question mark means that Plotgres cannot tell.** A question that calls a function of your database can read any table through it, and nobody sees that from outside. The same holds for a question that does not work at the moment. The line above the tables says which question it is. If you repaired something in the database, press **Refresh schema**: otherwise a question that failed is looked at again only after half an hour. PostgreSQL writes each attempt into its log.
- **A table can also be used in a dashboard of another site**, where [a signed token](embedding.md) says whose rows each visitor sees. It has a mark of its own, two arrows in place of the globe. If a public link uses the table too, it has the globe. If Plotgres cannot tell whether one does, there is a question mark beside the arrows.
- The globe disappears when the last link ends or is revoked, or when the question changes. If a link only stands still, for example because an administrator turned public links off, there is no globe, but the details of the table name it.
- If somebody changes a view in the database, Plotgres notices it after 5 to 10 minutes, or when you press **Refresh schema**.
- **A stored result counts with the tables that it was made of.** If a view changes, a question with a [schedule](daily-use.md#schedules) still shows what it read before, so these tables keep the globe until the next run.
- Plotgres does not know where the rows of a table came from. If a job copies `customers` into `report`, a link to `report` marks only `report`. Two connections to the same database share their marks, but only if both have the same host, port and name of the database. If one of them goes through an [SSH tunnel](security.md#ssh-tunnels) and only the host differs, Plotgres cannot tell whether it is the same database, and says so at its tables. If a [foreign table](combine-databases.md) shows a table of another database, the foreign table has the mark, and not the table there.

<a id="show-it-inside-of-another-site"></a>

## Embed it in another site

This is about a dashboard that everybody may see. If each visitor should see only their own rows, read [Show each customer their own data in your site](embedding.md).

1. An administrator adds the address of the site to **Sites that may show dashboards in a frame**, for example `https://intranet.example.com`. It has no path, and a `*` is not possible. Each host counts by itself, also a subdomain. `PLOTGRES_EMBED_ORIGINS` does the same outside of the app.
2. Make a public link. Below it is the **Code for another site**. Put it into the page.

The host can have no underscore and be no IPv6 address, because browsers do not accept these in such a list.

The code shows `/embed` in place of `/shared`. That page has no title and no navigation. Choose its colours in the dialog, or in the address:

| Address | Colours |
|---|---|
| `/embed#<link>` | As the device of the reader |
| `/embed?theme=light#<link>` | Light |
| `/embed?theme=dark#<link>` | Dark |

If the frame stays empty, look at the console of the browser. A message about `frame-ancestors` means that the site is not in the list, or that a page around it is not: with several frames inside each other, all of them count. A frame with the attribute `sandbox` does not work without `allow-scripts` and `allow-same-origin`. To print, it also needs `allow-modals`, and to save a chart as a picture `allow-downloads`.

Everybody can read the list of sites in the headers of `/embed`. If the name of a customer is a secret, do not use a host that contains it.

### Its height

The page tells the one around it how high it is, each time that this changes. The code from the dialog already uses this. To write your own, listen for this message:

```json
{ "type": "plotgres:height", "height": 812 }
```

`height` is in pixels. Check that `event.origin` is the address of your Plotgres, without a path and without a slash at the end, and find the frame whose `contentWindow` is `event.source`. Only the sites in the list get the message. The page listens to no messages itself.

If the site has a content security policy, it needs `frame-src` with the address of your Plotgres, without a path, and has to allow the script.

## Limits

These protect your database, and people who work with Plotgres, from many visitors. Each instance counts by itself.

- All visitors together get at most a quarter of the places of a connection, at least one, and wait behind everybody who is signed in. One link gets at most half of that, and at least one. If a connection has only one place, a visitor can still keep others waiting for up to 30 seconds, so give it at least two.
- A query for a visitor ends after 30 seconds, 10,000 rows or 5 MB, or earlier if the connection says so.
- An answer that was just given is given again for one minute. It is kept in memory only. With a schedule, visitors get the stored result.
- An answer is complete before it is sent, so a slow visitor does not keep the database busy. Then they have 30 seconds to receive it. All answers together can take 32 MB of memory, and those of one link half of it. If there is no room, visitors are asked to wait, and the page tries again by itself. A table with very many columns can end before 10,000 rows, at about 10 MB of memory.
- Visitors use at most half of the connections to the database of Plotgres, or the only one.
- The history keeps the queries of visitors without their SQL, and at most a fifth of it is theirs.
- One address can send 300 requests at once and then 5 each second, with 30 at the same time. Opening a dashboard needs one request, and one for each card. People behind one router share this. One link gets 3,000 requests at once and then 50 each second, with 60 at the same time. The page waits by itself when there are too many.
- Visitors never get a [lookup table](daily-use.md#lookup-tables-csv) itself, only what the questions make of it.
- Set [`PLOTGRES_TRUSTED_PROXIES`](reverse-proxy.md) behind a proxy. Otherwise all visitors seem to have its address and share one limit.
- A dashboard that refreshes by itself does so at most once a minute for visitors.
- A dashboard can have 50 links. Those that ended do not count. They are deleted a week later.
