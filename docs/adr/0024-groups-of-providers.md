# 24. Roles and access from groups of sign-in providers

Status: accepted

## Context

Organizations keep in groups who works on what. They want these groups to decide who may use Plotgres, with which role and on which connections, so that nobody has to do it twice. Then a mistake in reading a group opens data, and so does a group that somebody left and that still counts. [ADR 13](0013-sign-in-providers.md) and [ADR 20](0020-saml.md) decide who someone is. This is about what they get.

## Decision

**A group gives a role, access to connections, or both.** Administrators say so in the app. Roles can also come from environment variables, for installations without clicks. At the start they are written into the same table, so there is one place that decides. Access is only given in the app, because connections are only made there.

**Reading groups is off** until the operator names the claim or the attribute. The operator is who knows whether people can write into it. A name that starts with `/` is a path as in RFC 6901, and every other name is a claim at the top, also one with dots or slashes inside, such as `https://example.com/groups`. With dots for paths, `a.b` could mean two claims, and a provider that lets people add claims would let them choose which one counts.

**Three answers are kept apart:**

| The provider | Meaning |
|---|---|
| sends a list, or one text | These groups. One text is one group and is never split |
| sends nothing, an empty list or null | No group. Dex, Microsoft and others leave the claim out then. If this counted as an error, someone who left their last group would keep everything |
| sends another type, more than 5,000, or only a hint that there are more, or does not answer | Not known. The person keeps what they had, it is logged, and administrators see it |

A list with one entry of a wrong type is not known as a whole.

**Only mapped groups are stored**, for each identity: which of them the person was in at the last sign-in. So nothing that a stranger could write is stored, shown or logged, only how many groups there were. A new mapping therefore applies at the next sign-in, and a change or removal of one at once.

**Names are compared byte by byte.** No case, no spaces, no Unicode forms are folded: at some providers, people can create groups, and `admins ` is not `admins`.

**What groups give is apart from what people give.** Grants by hand stay in `connection_grants`. The level is the highest of the groups and of the grant, or the default without a grant. So a group never lowers access. It is computed in `internal/access` each time, which everything asks already: running queries, stored results, alerts, reports, links and exports end without code of their own.

**The role** has to be in `users.role`, which many queries read. It is always the one that applies. While a group decides, `role_by_hand` keeps the other. A role from a group applies also if it is lower. Otherwise a person who was made an editor by hand once would never be a viewer again, whatever the organization decides. With several groups, the highest counts, as for access.

**What groups give lasts only as long as sign-ins confirm it.** A sign-in with a password, or through another provider, ends what came from groups, for the whole account. Otherwise someone who was removed at the provider would keep it for good with the password from before. So only the groups of the provider of the last sign-in count. Connecting a provider while signed in is no sign-in, and ends nothing. A new password is none either, but it does not make the session longer for someone with something from groups.

This costs something. Whoever uses both ways in turn loses the access each time and gets it back at the provider, also in browsers where they are signed in already, and their alerts, reports and links fail meanwhile. We accept that: the way out is to use the provider, and the other mistake opens data.

**A role never gets higher because something was not said.** A lower role from a group stays if somebody signs in another way, disconnects the provider, or does not confirm the groups in time, and if the operator turns the reading of groups off. It ends when the same account at the provider is confirmed again, or when an administrator chooses a role or removes the group. If its groups are not read any more, or it has another issuer, only the last two are left, and the page of the person says so. If the role that the group gives is changed, the held one changes with it. Another provider, another account there, or a new password release nothing. A group that is confirmed at another provider decides the role all the same, also a higher one: an administrator said what that group gives, and the provider that the person is in it. When it ends, what is held counts again. The table `role_holds` remembers it. Without this, someone could get out of a group that lowers their role. If several accounts of a person are held, the lowest role counts, because an older one with more was confirmed at another time. An instance that does not read the groups of a provider treats those that another one stored in the same way.

If the reading is off, the roles from the environment have to go too, because they need the claim. So the mappings keep them, and administrators can change them in the app. When the groups are read again, the environment decides again. Removing one group from a list while groups are read is a decision about that group, as in the app, and ends its role.

**An account that exists only because of a group ends with it.** If there is no `DEFAULT_ROLE`, the operator lets in only members of groups. Someone who left would still have the default access, and their alerts and reports would go on. So they are deactivated, which stops everything, and come back with the group. An administrator who deactivates or activates them has the last word. Whoever gets a password from an administrator is not one of them any more.

**Administrators from groups** need a setting for each provider, in the environment and not in the app: an administrator of today must not be able to hand the decision to someone outside.

**The last administrator who can sign in keeps the role** when a sign-in or a start would take it. It is logged, recorded and shown. In the app, such a change is refused, because somebody is there who can do something else first, unless they are only kept already. Whether another administrator can sign in is what Plotgres knows: they have a password, or an account at a provider that is set up. It does not know whether they left there. The guide says to keep one by hand.

**When a change arrives.** Groups are read at each sign-in. A session can last for 30 days, which is long for someone who left a group. Administrators can choose a shorter time, from an hour. It is about the age of what the provider said:

- A session of someone with something from a group ends when the groups are that old, whichever way it began.
- At a sign-in, what is older ends, so a provider that does not answer does not make it last longer. They get in with what they have by hand. Only an account that exists because of a group ends then, until the groups can be read again: it has nothing by hand.
- Without this time there is no limit for groups that are not known. That is the default, because otherwise each failure of a provider would take access away.
- Schedules and links do not end with it. An alert that stops each night would be no use.

**Personal access tokens pause.** A token needs no sign-in, so it would keep what groups gave without a limit. So the tokens of everyone with something from a group pause as those of people without a password do, [some days after the last sign-in](0023-public-api.md), and also when the groups are older than the shorter time, if there is one. A token is no schedule: it lies outside of Plotgres, and whoever left still has it. Whether the token needs the group makes no difference, because that can change with each request. If an administrator removes the group, the pause goes on until the next sign-in: otherwise tidying up would wake the tokens of somebody who left. Service tokens are in no group.

**Refreshing in the background was rejected.** It needs a refresh token of each person, a secret that opens their account at the provider, stored for weeks. Providers want another scope for it, some replace the token at each use, which two instances can break, SAML has nothing like it, and each fails in its own way. Signing in again takes one click while the session at the provider lasts.

**Order.** Sign-ins through providers run one after the other, as before. An answer that is older than the last one that was used does not change groups: someone could hold one back from before they left a group. The time is that of the provider, but never later than now, so a clock that was wrong once does no harm.

**Microsoft** leaves groups out of the token above 200. The token says so, and names an address, which belongs to an interface that does not exist any more. Plotgres ignores the address. It asks `POST /me/checkMemberGroups` of Microsoft Graph with the access token of the sign-in, for exactly the mapped groups, 20 at a time. The permission `User.Read` is enough for that. It is the least that Microsoft documents for this call. Listing all groups would need more rights and say more than we need. If any request fails, nothing changes. How many groups there are is not known then, so it is not shown. Only identifiers of groups are accepted, because one text that is no identifier makes Microsoft refuse the whole request. App roles, the claim `roles`, have no such limit and are supported too.

**Google** sends no groups in its tokens. The Cloud Identity API can list the groups of a person, with an additional scope for all groups that the person can see, and [it leaves out silently](https://docs.cloud.google.com/identity/docs/reference/rest/v1/groups.memberships/searchDirectGroups) those whose members they may not see. So an incomplete answer looks like a complete one, and we do not read it.

## Alternatives

- **Computing the role in each query**: no second column, but every place that reads a role would have to know about groups, and one that is forgotten is a hole.
- **Writing access from groups as grants with a mark**: then the grant by hand of the same person and connection has no place, and has to be saved somewhere else.
- **Storing all groups of a person**: a new mapping would apply at once. But they are personal data that nobody needs, and could be thousands.
- **A group can also forbid**, with the level `none`: then the order of groups matters, and nobody can tell from one page why someone has no access.
- **Refusing a sign-in when groups are not known**: a failure of Microsoft Graph would lock everybody out.
- **A limit in `access.ValidSession`**: each request would look for the groups. The end of a session is written into it instead.

- **Ending groups only for the session with the password**: alerts, reports and links have no session, and every place that computes access would need to know how somebody signed in.
- **Refusing a password for people with groups**: then nobody gets in while the provider is down, and administrators neither.

## Consequences

- Whoever manages the groups at the provider decides about data in Plotgres. The guide says so.
- Someone who left a group and never signs in again uses what it gave until their session ends, after 30 days at most. Their alerts, reports and links go on until they are deactivated.
- Someone who is administrator only through a group is not after a sign-in with a password, unless they are the last one. The guide says to keep one by hand.
- An account that exists only because of a group ends also when the person signs in through another provider, and comes back with the first one.
- If the provider stops sending the claim by mistake, people lose their access at the next sign-in, and get it back at the one after the repair.
- With a shorter time, a failure of Microsoft Graph takes access from people in very many groups once the time is over.
- If instances run with different settings for a while, each one ends what it does not read, at its start and at sign-ins. No role gets higher by that.
- Someone who can make their groups unreadable keeps what they had, for example by creating 150 groups where Microsoft sends them with SAML. A shorter time limits that, and administrators see it.
- A name of a group with spaces around it, or with a control character, cannot be mapped.
