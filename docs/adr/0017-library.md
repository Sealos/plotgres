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

- Something private looks to others as if it did not exist: 404 at every address, not in lists, and not in the history, in alerts or on dashboards that had it before. `library.MaySee` decides that. A query of a question that runs while it becomes private ends for everyone else.
- Moving an item to a folder of the team shares it. Only the owner or an administrator can move it back. What is new is shared as before, unless the person chooses the personal folder.
- A dashboard that others see never has a private question. Adding one, sharing the dashboard, or making the question private is refused, and says why. Whoever does it can share the questions in the same step. All of these lock the question, so that two changes at the same time cannot get around it.
- A schedule or an alert of someone who cannot see its question any more fails, as when they lose the access to its connection. It works again once they can see it.
- Administrators can open what is private to others, because they answer for the instance and somebody has to when a person leaves. It is not in their ordinary lists, but in one of its own. Taking it over, sharing it and making it private are in the audit log.
- The new owner has to be active, an editor or an administrator, and has to have access to the connection.

**Deleting a folder that is not empty needs a choice** about its contents. The answer of the server does not say what is in it, because that can include questions that this person may not see.

**A tag is only its name**, in lower case. There is no table of tags, so none is left over, and no suggestion can reveal a tag that only hidden items have: the web app suggests what is on the items that a person sees. An administrator renames a tag everywhere. If the new name exists already, the two become one, and the administrator has to say so.

**Who may do what.** Moving a question or changing its tags needs the same level as editing it. Every editor may make, rename, move and delete folders, because they hold no rights. Deletions of folders and new names of tags are in the audit log.

## Consequences

- The lists have the folder and the tags of each item, and the web app filters them in the browser. That is one request more when it starts, for the folders.
- Items can be dropped on a folder. A drag of a link to a question or a dashboard is enough for that. Everything that can be dragged can also be chosen with a checkbox and moved with a button, for the keyboard and for phones.
