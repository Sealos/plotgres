# 17. The library of a team

Status: accepted

## Context

With many questions and dashboards, a flat list is not enough. People want to put things in order, to find what a colleague made, and to hand it over. Tools of this kind often let folders decide who may see what. Together with rules for each database, nobody can then say any more who sees some data.

## Decision

**Folders organise, and nothing else.** They never grant or restrict access to data. The connection of a question decides that, as before, so there is one place to check. Everybody sees the names of all team folders.

**Every item is in exactly one folder.**

- One folder is at the top and always exists. It has a fixed identifier, so that columns can have it as their default. What existed before is in it, and what an older instance saves during an update goes there too.
- Below it, folders can be 4 levels deep. That is enough to sort by team and topic, and few enough to be shown as a tree on a phone.
- Whoever changes the tree locks the folder at the top. So two moves that are right alone cannot make a circle or too many levels together, and a name is unique in its place whatever its case is.
- Saving into a folder locks only that folder, so that it cannot be deleted at that moment.
- Moving an item is no change of the item: its version and the time of its last change stay, and nobody who edits it gets a conflict.

**Deleting a folder that is not empty needs a choice** about its contents. The answer of the server does not say what is in it, because that can include questions that this person may not see.

**A tag is only its name**, in lower case. There is no table of tags, so none is left over, and no suggestion can reveal a tag that only hidden items have: the web app suggests what is on the items that a person sees. An administrator renames a tag everywhere. If the new name exists already, the two become one, and the administrator has to say so.

**Who may do what.** Moving a question or changing its tags needs the same level as editing it. Every editor may make, rename, move and delete folders, because they hold no rights. Deletions of folders and new names of tags are in the audit log.

## Consequences

- The lists have the folder and the tags of each item, and the web app filters them in the browser. That is one request more when it starts, for the folders.
- Items can be dropped on a folder. A drag of a link to a question or a dashboard is enough for that. Everything that can be dragged can also be chosen with a checkbox and moved with a button, for the keyboard and for phones.
