# 33. Groups of people, and what folders are not for

Status: accepted. It extends [24](0024-groups-of-providers.md), which is about groups at sign-in providers, and confirms [17](0017-library.md) about folders.

## Context

An administrator who adds a tenth person to the sales team chooses the same levels for the tenth time. Groups solve that, but until now only those of a sign-in provider existed. Many teams have no provider, or cannot change the groups there, or want others in Plotgres.

With grants, the default of a connection, groups of providers and groups of our own, four things decide what somebody may do. If they are not combined in one place and by one rule, nobody can say who sees what.

## Decision

**A group that is made in Plotgres has people and access to connections.** Administrators make it, and only they see it. It has a name, any number of people, and a level for each connection that it gives something on.

**The highest level counts.** For one person on one connection:

1. The grant of the person counts. Without one, the default of the connection.
2. If a group of theirs gives more, whichever kind it is, that counts.
3. The role is the upper limit: a viewer gets at most View, and an administrator has everything.

So these rules win where two differ:

| Case | What counts | Why |
|---|---|---|
| A group gives more than the grant by hand | the group | The same as for groups at providers since ADR 24. Two kinds of groups with two rules would be a trap |
| The grant is None, and a group gives something | the group | A grant of None takes away the default, and not what somebody has from a group. Whoever should not have it is taken out of the group |
| Two groups give different levels | the higher one | No order of groups has to be known, and a new group never takes something from anybody |
| The default is higher than what the group gives | the default | A group adds. To give a connection only to a group, set the default to None |

**One place decides.** `access.GroupAccess` is a relation with everybody who is in a group of either kind, and what it gives. `internal/access` computes every level from it: for a person, a public link, a token, for what runs, and for who does not see a dashboard. The pages that explain an access to administrators read the same relation, so they cannot say something else than what applies. Questions, dashboards, exports, schedules, alerts, reports, public links, tokens and the MCP server ask `internal/access` already, and needed no change.

**Taking somebody out works at once**, and so do a lower level and the deletion of the group. It is the same as for a grant: the next request has the new level, and what runs is stopped within about a second.

**No sign-in ends it.** What a group at a provider gives ends when a sign-in does not confirm it, because the provider decides who is in it and Plotgres hears of it only then. Here an administrator decides, in Plotgres. So the time after which people sign in again does not apply, tokens do not pause because of it, and a sign-in with a password changes nothing. This is why the two kinds have tables of their own: `access.HasGroups` and all that follows from it is only about providers.

**A group here gives no role.** A role says what somebody may do in all of Plotgres, there are three, and each person has one. If several groups gave one, an administrator would have to find out which. Groups at providers can do it, because there the point is that nobody has to do anything in Plotgres.

**A group at a provider cannot have people who were added here**, and a group here cannot have a group in it. Otherwise nobody could tell from one page who is in it. Somebody who needs the same without the provider gets into a group here with the same access.

**In the app, both kinds are in one list**, because the question is the same: who gets what. Each says where it was made. The page of a group at a provider shows the people of their last sign-in, and says that only the provider can change them. The page of a person and that of a connection name the group behind each access.

**Folders stay for order.** They do not restrict who sees questions or dashboards, also not for groups. The wish behind it is real: not everybody should see everything. But a folder is the wrong place for it:

- **It would protect nothing.** Whoever has Explore or SQL on a connection reads the same tables without the question. A folder that looks like a border and is none is worse than no border.
- **It would be a second answer to the same question.** Now somebody sees the data of a question if they may use its connection. With folders, that would be the connection and each of up to five levels of folders. The page that says why somebody has access could not say it in one line any more.
- **Everything that crosses folders would need a rule.** A dashboard has questions from several of them. So do alerts, reports, links, favourites, the search, the archive and the history. Moving something, which is only tidying up today, would change who sees it.

These exist for what people want from it:

- What only one person should see is in their personal folder.
- Data that only some may see gets a connection of its own, with a role in PostgreSQL that can read exactly that, the default None, and a group. Several connections can lead to one database.
- Who may see which rows is for row-level security in PostgreSQL, with the setting that tells the database who asks.

If this is not enough, the next step is a rule for who may *change* what is in a folder. That protects work and not data, so it does not have these problems. Nobody has asked for it yet.

## Alternatives

- **Groups here as rows of `group_mappings`**, with Plotgres as a provider: no new tables. But each place that ends, holds or confirms groups of providers would have to leave them out, and one that is forgotten takes access from people, or pauses their tokens.
- **Copying the access of a group into grants**: nothing would have to be computed. But then nobody knows which grants to remove when somebody leaves, and an exception by hand has no place.
- **A grant by hand always wins**, also over groups: an exception could then take away what a group gives. That is useful, but it would have to be the same for groups at providers. There, a grant of View from last year would keep somebody at View although the organization gave them more, and nobody would look for it.
- **None as a level of a group**: see ADR 24. The order of groups would matter.

## Consequences

- To take a connection from one person of a group, take the person out and give them the rest by hand, or make a second group.
- Deleting a group cannot be undone. The audit log then has everyone who was in it, and all that it gave.
- A group without people or without access is allowed, because one of the two always comes first.
- Someone who is deactivated stays in their groups, as they keep their grants, and has the access again when they are activated.
- Service tokens are in no group. They have grants of their own.
