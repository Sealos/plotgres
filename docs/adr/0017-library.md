# 17. The library of a team

Status: accepted

## Context

With many questions and dashboards, a flat list is not enough. People want to put things in order, to find what a colleague made, to work on something before others see it, and to hand it over. Tools of this kind often let folders decide who may see what. Together with rules for each database, nobody can then say any more who sees some data.

## Decision

**Folders organise, and nothing else.** They never grant or restrict access to data. The connection of a question decides that, as before, so there is one place to check. Everybody sees the names of all team folders.

**Every item is in exactly one folder.**

- One folder is at the top and always exists. It has a fixed identifier, so that columns can have it as their default. What existed before is in it, and what an older instance saves during an update goes there too.
- Below it, folders can be 4 levels deep. That is enough to sort by team and topic, and few enough to be shown as a tree on a phone.
- Whoever changes the tree locks the folder at the top. So two moves that are right alone cannot make a circle or too many levels together, and a name is unique in its place whatever its case is.
- Saving into a folder locks only that folder, so that it cannot be deleted at that moment.
- Moving an item is no change of the item: its version and the time of its last change stay, and nobody who edits it gets a conflict.

**Each person has a personal folder**, which only they and administrators can see. It has no row: an item without a folder is in the personal folder of its owner. So the owner and the folder can never disagree, no folder is left over, and a new owner has the item in their own personal folder at once.

- Something private looks to others as if it did not exist: 404 at every address, not in lists, and not in the history, in alerts or on dashboards that had it before. `library.MaySee` decides that. A query of a question that runs while it becomes private ends for everyone else, and so do exports and reading a stored result. All of them end for everyone when it goes to the archive.
- Moving an item to a folder of the team shares it. Only the owner or an administrator can move it back. What is new is shared as before, unless the person chooses the personal folder.
- A dashboard that others see never has a private question. Adding one, sharing the dashboard, or making the question private is refused, and says why. Whoever does it can share the questions in the same step. All of these lock the question, so that two changes at the same time cannot get around it.
- A schedule or an alert of someone who cannot see its question any more fails, as when they lose the access to its connection. It works again once they can see it. An alert on a question that became private, and a report of such a dashboard, go on only for the owner of it, and not for administrators, because they carry the data to others.
- Public links stop while their dashboard is private or in the archive, and nobody can make one for a private dashboard. See [ADR 18](0018-public-links.md).
- Administrators can open what is private to others, because they answer for the instance and somebody has to when a person leaves. It is not in their ordinary lists, but in one of its own. Taking it over, sharing it and making it private are in the audit log.
- Giving a private dashboard away takes its private questions along, but only those that nothing else needs: no other private dashboard of the old owner, also in the archive, and no schedule or alert of theirs. For the others, the new owner gets a copy without a schedule and alerts, and the dashboard uses it. Otherwise a present to one person would break the work of the other. The dialog says before what goes along and what is copied.
- Reports, alerts and public links stay with the person who made them, because they run with the access of that person. They end when that person cannot see the dashboard or the question any more. The dialog names them too.
- The new owner has to be active, an editor or an administrator, and has to have access to the connection.

**Deleting is archiving.** What is deleted goes to an archive, from which whoever may edit it can restore it.

- In the archive, something counts as deleted everywhere, for everyone. So no page has a state of its own for it, except that the card of a dashboard says where its question went, to those who could see it.
- It keeps its folder, its cards, its schedule, its alerts and its reports. The schedules are suspended, which is independent of a pause: one that was paused before is paused after it comes back too. The stored result is deleted.
- A dashboard can be shared while a private question on it is in the archive. When the question comes back, the person decides: it is shared in the folder of the dashboard, or it stays private and leaves the dashboard.
- Unsaved changes of something in the archive stay in the browser until it is deleted for good there.
- Schedules and alerts whose question is in the archive, or cannot be seen by their owner any more, and reports of such a dashboard, do not count for the limits, because their owner could not find them to remove one. So someone can have more than the limit after questions come back. New ones are refused then.
- Only what is in the archive can be deleted for good, and only by its owner or an administrator. A connection cannot be deleted while the archive has a question on it.
- Nothing is deleted from the archive by itself. It is small, and a surprise would be worse.

**A person's own order.** Favourites are stored on the server, so they are there in every browser. What was opened last stays in the browser, as before: it changes with every visit, and storing it would tell the server who looks at what.

**Owner, author and editor** are three people. The author never changes, the owner decides who sees something, and the last editor is who changed what it asks or shows. Where a question is used lists only dashboards that the person can see. Of the alerts and reports that depend on something, people see their own, and administrators all. The question before something is deleted says that they stop, whether there are any or not.

**Deleting a folder that is not empty needs a choice** about its contents: they move to the folder above, or go to the archive as far as the person may delete them. The answer of the server does not say what is in it, because that can include questions that this person may not see.

**A tag is only its name**, in lower case. There is no table of tags, so none is left over, and no suggestion can reveal a tag that only hidden items have: the web app suggests what is on the items that a person sees. An administrator renames a tag everywhere. If the new name exists already, the two become one, and the administrator has to say so. Whoever saves says from which tags they began. So a tag that got another name meanwhile does not come back with older work, without a list of former names.

**PostgreSQL searches.** `GET /api/library/search` finds what has all words, each at the beginning of a word, in any of the texts of an item: its name, its description, its tags, the names of its author, its owner and its connection, and its SQL.

- The words of the name, the description and the SQL are stored in generated columns. Those of the SQL have a column of their own, which counts only for people with the level `sql` on the connection. Otherwise the search would tell others what is in it.
- Punctuation becomes a space first. PostgreSQL would take `orders.total` for the name of a computer, and nobody would find `total`.
- The configuration is `simple`: it knows no language, because a team can write in several, and names of tables are not words of one.
- There is no index. The texts are spread over tables, so none could combine them. With 10,000 questions of about 3,000 characters of SQL and 2,000 dashboards, a search takes about 150 ms, on PostgreSQL 14 and 18.
- The lists also filter in the browser while somebody types. What the server finds joins that a moment later. In a library with more than 200 questions or dashboards, the server does both: see [ADR 31](0031-many-questions-and-small-servers.md).

**Who may do what.** Moving a question or changing its tags needs the same level as editing it. Every editor may make, rename, move and delete folders, because they hold no rights. Deletions of folders and new names of tags are in the audit log.

## Consequences

- **An update with several instances has a gap.** Instances of the version before know neither personal folders nor the archive. As long as one runs beside a new one, it shows private items to everyone with access to the connection, shows what is in the archive, and deletes for good. We accept this short time instead of a version in between. Whoever cannot stops all instances first, or uses the strategy `Recreate`: the documentation for [Kubernetes](../kubernetes.md#upgrades) and the [installation](../installation.md#update) say so.
- The change of the database locks the questions and dashboards until it is done, because it writes them anew with the words for the search. That took 5 seconds for 10,000 questions.
- The lists have the folder and the tags of each item, and the web app filters them in the browser. Only the search asks the server. That is one request more when it starts, for the folders.
- Items can be dropped on a folder. A drag of a link to a question or a dashboard is enough for that. Everything that can be dragged can also be chosen with a checkbox and moved with a button, for the keyboard and for phones.
