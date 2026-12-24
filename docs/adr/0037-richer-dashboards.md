# 37. Texts, tabs, copies and full screen of dashboards

Status: accepted

## Context

A dashboard was one page of cards. People want headings and links between them, more than one page, a copy to begin from, and the numbers on a screen on the wall. A dashboard also leaves Plotgres in other forms: through [public links](0018-public-links.md), in [reports](0021-scheduled-reports.md), and through the [API](0023-public-api.md). Whatever is added has to work in all of them, and must not show more than before.

## Texts

- **A small part of Markdown**: headings of three levels, lists, bold, italic, code and links. Line breaks stay where somebody made them. What is not known stays as it was written. [Daily use](../daily-use.md#texts-on-a-dashboard) lists all of it.
- **No text becomes HTML.** `web/src/richtext/parse.ts` returns blocks and pieces of text, and React makes elements of them. There is nothing to clean, because nothing is ever read as HTML. Pictures are left out: they would load something from another server for each reader.
- **A link leads to `http`, `https`, `mailto` or a page of Plotgres**, which begins with one slash. An address with `@` before its path is refused, because it looks like another host than it is. A link that is refused stays on the page as it was typed, so that its author sees it.
- Links to other sites open in a new tab, which cannot reach the page and does not learn its address. So do all links on a public page, also inside of a frame.
- **Two parsers with one list of examples.** A report is written by the server, so `internal/richtext` does the same in Go. Both are about 200 lines, and the tests of both read `web/src/richtext/cases.json`. A library for each side would know much more than we want, differ in details, and need HTML to be turned off. It would also make the page larger that people without an account load.
- **What was written before stays as it was.** `cards.format` says how a text is read. Old ones are `plain`, new ones are `markdown`, and an editor can change it. To read old texts as Markdown would change some of them, such as one with stars.
- A report has the text as HTML in an email, and as plain text with the addresses beside the links in Slack and in the plain part. A link to a page of Plotgres has the address of the server there.

## Tabs

- **A table, `dashboard_tabs`, and `cards.tab_id`.** A dashboard without tabs has none, as before. With tabs, every card is on one: a card that does not say where goes onto the first. The database keeps a card from being on the tab of another dashboard, and refuses to delete a tab that has cards.
- **In a request, a card names its tab by the name**, as it names filters. New tabs have no identifier yet, and programs and models can read names. So two tabs of a dashboard have different names. There are at most 20.
- **The name of a tab is for everybody who may open the dashboard**, as the name of the dashboard and its texts are. The titles of cards without access stay hidden.
- **Only the open tab asks the database.** What still runs when another one opens is stopped, and runs again later. While somebody edits, it goes on, because a card can move to another tab meanwhile. After a refresh, a tab runs when it opens. Its time is that of its own numbers.
- **Filters are for the whole dashboard**, and stand above the tabs. A filter for one tab would be a second kind of filter, and nobody would see why the number on another tab is a different one.
- The address has the tab as `tab-id`, a name that no filter can have. It is the identifier, so it goes on working after somebody renames the tab. If the tab is gone, the first one opens.
- **A public link to the whole dashboard has the tabs that show something.** A tab whose cards are all left out is left out too, without a word, as such cards are. Visitors get a key for each tab that is good only for this link.
- **A link to one card has no tabs.** It goes on working when the card moves to another tab.
- **A report has all tabs**, one after the other, each with its name above it. A report is read from the top to the bottom, and nobody can press a tab there. The limit of 30 cards with questions is for all of them together. Whoever wants one tab makes a dashboard of it.
- In the API a tab is only a name. `tabs` has all of them, `rename_tabs` changes names, and a tab with cards cannot be removed: a model that forgets one in the list would otherwise delete its cards.

## Copies

- **The copy belongs to whoever makes it**, and goes where they say. The dialog begins with the personal folder, and the API refuses to guess.
- It has what this person sees: the texts, tabs, filters and the cards with their places. A card without access is left out, because nobody may put a question on a dashboard that they cannot see. So is one whose question is gone or in the archive. The answer has their number.
- **It becomes the input that the editor would send**, and everything is checked as for a new dashboard. A filter that acts only on hidden cards is not copied. One that does not fit a card any more, because its question changed, stays on that card: it then refuses to run with a value there too, instead of showing all rows. A list of values whose source the person may not know is left out: the owner of the copy would publish it in their own name.
- **Without the questions**, both dashboards show the same ones. A private question then cannot get onto a copy that others see.
- **With the questions**, each is copied once, into the folder of the copy, also one that only gives a list. It needs the level to change the question, as duplicating one does. Another one stays shared, and the answer says how many. Their names end with “(copy)”, and the cards keep the titles that they had.
- **The copies belong together.** If one starts from another, or has its list of values from it, its copy reads the copy of that one. What is not copied stays the original, and a private one is then refused where others would read it. A link in a cell to the original dashboard leads to the copy, and sets its filters. If the copy does not have a filter that the link sets, because it acts only on hidden cards, the link still leads to the original: without the filter, it would show more than it says. An address that somebody wrote by hand stays as it is.
- **Public links, reports, schedules, alerts and favourites are never copied.** Each of them sends or runs something, and nobody would expect that from a copy.

## Full screen

- It has an address, `/dashboards/<id>/screen`, so that a computer at the wall can open it when it starts. From the menu, or with F, the browser gives the whole screen. If the page is only opened by its address, the browser keeps its frame until somebody presses F11, because it allows no page to do that by itself.
- It has no menus and no fields. The filters are written there with their values, because a number without them can be misunderstood. Tabs stay, for a screen that people can touch.
- **It refreshes as the dashboard says**, and at once when the network comes back. It has no interval of its own, which would be a second place to set the same. If the server is not there yet when the computer starts, the page tries again by itself, also before it knows who is signed in.
- **It says when its numbers are not to be trusted**, with the time from which they are: when the server does not answer, when a refresh or a card fails, and when the last answer is older than two intervals and half a minute. The numbers stay, because old ones with a time are better than none. If the question changed since, the card shows the error instead: old numbers would be an answer to something else.
- It asks the browser to keep the screen awake. That needs HTTPS. Without it, the settings of the computer decide.
- Escape ends it. It needs a session, which ends after 30 days. For a screen where nobody can sign in, there is a public link.

## Links that others made

- The owner of a dashboard decides who sees it: in `internal/library`, only the owner and administrators can move it into a personal folder. A public link of somebody else took that away from them. So **the owner sees the public links that others made for their dashboard, and can withdraw them**, if they are an editor. The right goes to the next owner with the dashboard.
- They see who made each one, and never the link itself, which nobody sees twice. The activity log has who withdrew whose link.
- For everybody else, nothing changes: an editor who did not make a link learns only that the dashboard is public.

## Alternatives

- **A visual editor for texts**: more comfortable, and a large library with a format of its own. A preview below the field shows what a text looks like.
- **Tabs as dashboards that belong together**: each would have its own filters, owner, folder and links, and moving a card between them would be a new card.
- **Loading all tabs in the background**: they would open at once, and a dashboard with ten tabs would start all queries for whoever looks at one.
- **A tab as a choice of a report, or of a public link**: possible later as a column. Nobody asked for it yet.

## Consequences

- Whoever changes the rules of the texts changes two parsers, and adds an example to the list that both read.
- A dashboard with many tabs can have more cards than a report takes. The report then says which are missing.
- A model that builds dashboards could write Markdown before, and people saw its signs. Those texts stay plain until somebody formats them.
