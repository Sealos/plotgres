# 18. Public links and frames in other sites

Status: accepted

## Context

People want to show a dashboard to others who have no account, and inside of other websites. It is the first part of Plotgres that strangers can reach, and it shows data. It must not become a way to anything else, and must not slow down the people who work.

## Decision

**Who allows it**

- Public links are off. An administrator turns them on for the instance, and lists the sites that may show them in a frame. Environment variables can decide both, and win over the app. The setting is read with every request, so turning it off stops every link at once, on every instance.
- An administrator can also close one connection to all links. A connection that tells the database who runs a query is always closed: a visitor is nobody, so there are no rows for them.

**The link**

- A link is for a dashboard or for one card of it, and belongs to the person who made it. It has a token of 256 random bits. The database has only its SHA-256, which needs no salt, because nobody can guess such a token.
- The token is in the fragment of the address: `/shared#<token>`. Browsers send a fragment to no server and put it into no `Referer`. The page sends it in a header, `Plotgres-Link`. So it is in no log, neither of Plotgres nor of a proxy. The values of the filters are there too.
- Withdrawing a link deletes it. The history and the audit log keep its identifier, which opens nothing.
- Whatever is wrong with a link, the answer is the same: it never existed, was withdrawn, is too old, its maker may not share any more, or there are no public links.

**With whose access**

- A link runs with the access that its maker has at that moment, as [a schedule does](0011-scheduled-jobs.md). The maker has to be active, and an editor or administrator. `server.WithVisitor` makes them the current user, with the link in the place of a session.
- `internal/access` is the only place that knows what a visitor may do. Everywhere it would check a session, it checks the link. Every level above `view` counts as `view`, and a closed connection as `none`. So everything that already asks it, such as the check of a card, the reading of a stored result and the watcher that ends queries each second, holds for visitors without code of its own.
- The role of a visitor is viewer, whoever made the link, and the checks for administrators refuse them. Only `internal/access` looks up the role of the maker, because the levels depend on it.
- Whoever makes a link needs `view` on every connection of the cards. Later, cards that the maker may not see are left out, without a word. If no question is left, the link does not work.
- While the dashboard is in a personal folder or in the archive ([ADR 17](0017-library.md)), `access.ValidLink` is false, also if the maker can open it. The link is not deleted, because restoring the dashboard should bring back what belongs to it. `library.MaySee` shows a visitor nothing that is private, so a question that is private or in the archive is left out like one without access.
- Every editor sees that a dashboard is public, and each change to it, or to a question on it, is in the audit log.

**What a visitor gets**

- `dashboards.VisitorView` and the lines of `runs/visitor.go` have only what the page draws. They are types of their own, so a new field of a question does not get there by itself. A test lists every field.
- Of a chart, a key figure or a pivot table, a visitor gets only the columns that it draws. The server decides that by the visualization, for each delivery, and names no other column. Of a key figure it sends only the first row, which also has the number that it is compared with. It says only whether that is the oldest or just the first of several, because the number of the oldest month would pass for the latest one otherwise. How many rows there are and the date of this one stay back. Of the latest and of a single one it says nothing. A table has all of its columns, and the dialog says so. If the settings do not fit the result, nothing of it is sent.
- The cards move up where one is left out, so that no gap tells of it. Types that the database defines are called `text`, because their names can have that of a schema.
- There are no identifiers of dashboards, cards, questions or connections. A card has a key, which is a hash of the link and the card.
- Errors are a short list. Everything that is not on it is "This card cannot be shown now". The server log has the reason. What is wrong with the value of a filter is said, because the visitor entered it.
- Only the filters of the dashboard set parameters, as for everybody.

**Limits**

- Visitors have a limit of their own in `internal/query`: together a quarter of the places of a connection and of the server, and each link half of that. They count as background work, so people always go first and at least half of the places stay theirs.
- Visitors get stored results if there are some. They never store one, because they get fewer rows than others. Otherwise an answer is kept in memory for a minute, by link, version of the question, values and settings of the connection. The access is checked before it is given.
- The result of a visitor is collected in memory before it is sent, also a stored one. So a client that is slow, or does not read, does not hold a place of the database. All results for visitors together can take 32 MB, with the recent ones, and one link half of it. Above that they are asked to come again. The delivery has 30 seconds in total.
- Nothing of a request is read before the limits let it in and the link was found. What follows has to arrive within 10 seconds. The same holds for the other routes without a session.
- They use at most half of the connections of the pool for the metadata database, so people who are signed in do not wait behind them there, unless the pool has only one.
- Requests are limited by address and by link, in memory.
- Queries of visitors are in the history, marked, and can fill at most a fifth of it. They have the version of the question in place of the SQL. After every 1,000 of them, or earlier if few are kept, the instance deletes the oldest ones, without waiting for the hourly clean-up.
- A dashboard has at most 50 links that did not end. Others are deleted a week after their end.

**The page**

- `shared.html` is a second, small app in the same build. It uses the charts, the table and the filters of the web app, but not the router, the session or the editor. The build fails if one of them gets in.
- `/embed` is the only address with `frame-ancestors` other than `'none'`, and only with the listed sites. A host that the grammar of such a policy does not have, an IPv6 address or one with an underscore, is refused with the reason. `/shared` is the same page for a window of its own. Everything else keeps its headers. Browsers never keep them, because the list can change. The server remembers the list for one second, so that strangers who ask for the page do not reach the database each time.
- Routes with the policy `server.PublicLink` never look at the session, and the page sends no cookies. So it makes no difference who is signed in at the browser, and there is nothing that a page around it could make them do.
- The API has no CORS headers. Other sites show the page, and cannot ask for the data with a script.
- Search engines are told with a header and in the page not to list it.
- The page tells its height to the listed sites with `postMessage`, and listens to none.

## Alternatives

- **The token in the path**, as most products do: it works without JavaScript, but ends up in the logs of every proxy, in analytics, and in the `Referer` of older browsers.
- **A signed token without a row in the database**: cannot be withdrawn, and needs a key.
- **An identity of its own for links, with grants**: more to understand, and a link would survive the person who decided that the data may be public.
- **`frame-ancestors *`, with the site in the link**: the browser would let any site show it, and only our script would refuse.
- **Wildcards in the list of sites**: `https://*.example.com` often includes hosts where others can put pages.
- **Showing "no access" for hidden cards**: says that there is something else.
- **A cookie for visitors**, to give the token only once: browsers block cookies in frames of other sites, and it would be one more thing to protect.
- **A login or a password for a link**: useful, but whoever can be told a password can be given an account.

## Consequences

- Whoever has a link can pass it on. The end and the withdrawal are what helps.
- The page needs JavaScript.
- A visitor can see for up to a minute what was true before, but nothing that the link may not show now.
- A visitor can copy what is on the screen. Nothing that was seen can be taken back.
- An editor who can change a question or a dashboard that is public changes what everybody sees.
- On connections with two or three places, visitors and schedules share the one that background work has. A schedule there can fail while many people look, and is tried again.
- The links of someone who was deactivated work again after they are activated. After an account was taken over, withdraw them.
- Whoever changes what a chart draws has to change `questions.Visualization.Drawn` and `DrawnRows` too, or visitors get too little. `web/src/charts/drawnCases.json` has cases that the tests of both sides check.
- All rows of a chart are sent, also those that it adds up or leaves out.
- When a dashboard gets another rule for who may see it, `access.ValidLink` or `dashboards.OpenForVisitor` has to know it, as they know personal folders and the archive.
- During an update, an instance of an older version does not know the setting for a connection. It has no public links either.
