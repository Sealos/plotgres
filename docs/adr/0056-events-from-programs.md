# 56. Events from programs

Status: accepted. It extends [48](0048-events-on-charts.md), where only people and questions gave events.

## Context

A release is the event that explains most charts, and a program does it. People forget to write it down. The program should say it: a deployment script, a pipeline, or a tool that can only send something to an address.

[Access tokens](0023-public-api.md) exist already. They have the access of a person, an administrator has to allow them, and they end after some time. For a line on a chart that is too much power, and too much work.

## Decision

**An editor makes an address for one folder of the team.** It has a name, such as "Deployments", and a secret. `POST /api/incoming-events` with the secret takes one event.

**The secret is stored and shown as that of an access token.** It has 260 random bits, begins with `plotgres_evt_`, is shown once, and the database has only its SHA-256. A new secret takes the place of the one before at once.

**It comes in the header `Authorization`, or at the end of the address.** Many programs can only set an address, and without that, they would need something between. But addresses end up in logs. Plotgres logs the route and not the path, so its own log never has a secret. The interface shows the header first, and the guide says what a proxy may log. Whoever finds a secret there can do little with it, see below.

### A leaked secret is boring

- **It adds events to one folder, and changes those that it sent.** It reads nothing. The answer is always empty, and says nothing about the events of others. About those of the same address, it can: at the limit of a day, an identifier that is known is still taken, and a new one is refused.
- **Every secret that does not work gets the same answer**: an unknown one, a malformed one, one that was replaced or withdrawn, and one whose folder or person is gone. The secret is checked before the body, so an error in the body says nothing either.
- **What visitors see is never what a program wrote last.** An event from a program reaches a public link or another site only if somebody chose it there, as every event. If the program changes it afterwards, it is taken from visitors, and the audit log has it. Nobody has read what it says now.
- **Sessions do not count.** The route has a policy of its own, `Secret`, which never looks at cookies. Pages of other sites are refused as everywhere.
- **It hides nothing of others.** A chart and the list have the latest 1,000 events that people wrote, and apart from them the latest 2,000 that programs sent. An address keeps 500, so it takes at most a quarter of the second number, whatever times it gives to its events. Where somebody chooses events for visitors, those of people come first.
- **An address keeps the 500 events that it sent last, and the oldest make room.** A limit that refuses would stop the releases of a team one day, and nobody would notice. So that nobody can push out the earlier ones quickly, there are at most 100 new ones in 24 hours. Changes do not count there. What somebody moved to another folder does not make room, because it is not one of the address any more.
- **Requests are limited** for each place and for each address, in memory and in each instance, as for access tokens. They are not those of the sign-in: a pipeline with an old secret would otherwise keep the people of its office from signing in. A body has at most 32 KB.
- **Withdrawing can delete everything that the address sent**, for after somebody misused it.
- Names and descriptions are plain text, as from people. In addition, signs without any use are refused: control characters, those that turn the direction of writing, and those that show nothing, such as a space without a width. So is a name in which nobody sees anything. Joiners, variation selectors and the tags of flags pass wherever they are, because emoji and writings such as Persian need them, and rules about where they make sense refused names that people really write. **So two names that differ only in such a sign can look the same.** That is less bad than an event that is lost.

### The person who made it

An address works only while its person is active and an editor or an administrator. That is asked for each request, again in the transaction that saves the event, after the locks. The list says why one stopped. It works again when the person may write again.

Whoever has a new secret writes in the name of that person, so an administrator sees all addresses and can withdraw them, but not replace their secrets.

If the folder is deleted, its events move to the folder above, as always, and the address stops. It does not follow them: its events would be on many more charts than its person chose, up to all of them.

**It does not pause when the person has not signed in for long**, as access tokens do. Those can read data. This one can only write lines, and a pipeline that stops because somebody was on parental leave would help nobody. Whoever leaves the company has to be deactivated in Plotgres, or an administrator withdraws the address.

### An identifier

- A program can name its event, such as `release-2.4`. Sending the same again changes it. What is missing in the request stays as it was, so a retry does not move the event to another time.
- Two addresses can use the same identifier for different events.
- If somebody corrects an event, the program still replaces it. If somebody moves it to another folder, it is not one of the address any more, and the next request makes a new one.
- **Sending something again that did not change does nothing**, so it takes nothing from visitors.

## Alternatives

- **A scope for access tokens**: one kind of secret less. But a token has the access of a person, is off until an administrator allows it, cannot stand in an address, and ends after 90 days.
- **Only the header**: no secret in any log, and no use for half of the programs.
- **Only for administrators**: the harm is a wrong line on a chart, which every editor can already draw.
- **A signature of the body in place of the secret**: nothing in a log could be used. No simple program can do it.
- **Reading what GitHub and others send**: each has a format of its own, which changes. A step in GitHub Actions can send the simple one. It can come later.
- **The author is the person who made the address**: people would ask them about releases that they know nothing of.

## Consequences

- An address that nobody needs any more stays until somebody withdraws it. The list has the last use.
- A withdrawn address stays in the database without its secret, because its events have its name.
- Behind a proxy that Plotgres does not [trust](../configuration.md#trusted-proxies), all programs share the limit of one place.
