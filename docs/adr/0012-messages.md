# 12. Messages to people

Status: accepted

## Context

New users and people who forgot their password need a link. Alerts and reports will follow, also through Slack. A mail server can be slow or away for hours, several instances can run, and a small installation has only PostgreSQL. A link opens an account, so it matters who can read what is stored: administrators of PostgreSQL, everyone with a backup, and whoever gets hold of either.

## Decision

- **A table is the queue.** A message is added in the transaction of what it is about. Each instance claims one at a time with `FOR UPDATE SKIP LOCKED`, sends it outside of the transaction and records the result. A claim ends after 2 minutes, so a message of an instance that died is sent by another one. An instance that stops gives its message back at once. A message can therefore arrive twice, but it is not lost.
- **The text is not stored**, except for the content of [reports](0021-scheduled-reports.md). The table has the kind of a message, the user and the address. A composer writes the text when it is sent. For a link this means that the token is made then, and the database only gets its hash, as for every other link. A later attempt makes a new token. The text also follows the settings of that moment: while passwords are turned off, an invitation says how to sign in through a provider, and every other message is cancelled.
- What ends a link also cancels the message that would bring one: a changed email or role, a deactivation, a newer link, a password. Both sides lock the user first, so one of them always sees the other. A message that the mail server is getting in that moment can still arrive. It is then recorded as sent, and its link does not work.
- **Channels and kinds are apart.** A message is a title, paragraphs, a link and a note. Each channel shows it in its own way and escapes it. Retries, limits and the list do not know about email.
- **Links that someone asks for at the sign-in have a table of their own.** Everyone can ask for one for everyone else. So this must not remove the password, end sessions, or replace any other link. A user can have several, and all of them end when one is used. The limit of 3 in an hour is as long as a link works, so whoever gets no other one still has some that work. Only messages that arrived count for it. A higher limit of 10 attempts keeps strangers from using the server to send without end while none arrives. Who asks while a message waits gets no second one: the next attempt is made at once.
- **A request for such a link is answered before Plotgres looks for the account.** The work waits in memory, with a limit. If the server stops in that moment, the person has to ask again.
- **Email uses SMTP and the standard library**, with STARTTLS or TLS. Plotgres stops if the server does not offer what is configured. The settings are environment variables only, so nobody who takes over an administrator can send the email, with its links, through a server of their own.

- **Slack is a second channel of the same table**, through an incoming webhook or `chat.postMessage` with a bot token. Slack says how long to wait when there were too many messages. This holds for the workspace, so every message to Slack then waits, on all instances. Errors that need someone to act, such as a revoked token or an archived channel, are final, and all that Plotgres does not know are too.
- **Text for Slack is plain text blocks**, in which Slack formats and links nothing, and `&`, `<` and `>` are escaped as well. Only the link of a message is written in the markup of Slack.
- **An administrator can connect Slack in the app**, unlike the SMTP server. No link that opens an account goes to Slack, so whoever takes over an administrator gains only what they could read anyway. The settings of the environment win.
- **The owner of a message to Slack, Teams or a webhook learns by email that it failed for good**, at most once a day for each channel. Nobody in the channel could tell them.
- **Microsoft Teams and webhooks are two more channels**, which share one package, one table and their routes: both are an address with a name. They differ only in the body and in the signature. An alert has the name and never the address. A name cannot change, because it is what alerts refer to, and it is what people choose.
- Several addresses are possible for each, because a workflow of Teams knows only one channel, and two programs should not share a secret.
- **For Teams, only workflows count.** Microsoft turned off the connectors in May 2026. A workflow answers before it posts, so "sent" means that it took the message. A bot would know more, but needs an app that each organization registers and approves.
- **Text for Teams is in `RichTextBlock`**, which has no Markdown. A `TextBlock` would make links of what looks like one, and Microsoft documents no way to escape it. Tables are lines in a font with a fixed width.
- **The body of a webhook has a version, and its signature follows [Standard Webhooks](https://www.standardwebhooks.com)**: HMAC-SHA256 of the identifier, the time and the body. So receivers find a library, and refuse what is old. The identifier is that of the delivery, so it is the same at each attempt. Plotgres makes the secret and shows it once. A secret that people choose would be weaker, and one for all receivers would let each of them imitate Plotgres to the others.
- **A pause that a receiver asks for holds only for the one message**, unlike that of Slack: two receivers have nothing to do with each other.
- A message names what it is about in `subject_id`, without a foreign key, because each kind has a table of its own. The composer finds out whether it still exists.

## Alternatives

- **Store the text, encrypted with the key for passwords.** A backup alone would reveal nothing. But the link would still exist in two places for as long as the server of the recipient is away, and the key would open it.
- **Send within the request.** Needs no table. But a slow server blocks the administrator, a failure is lost, and the time of the answer tells whether there is an account.
- **`LISTEN` and `NOTIFY`.** Not needed: the instance that adds a message wakes itself, and looks for others every 30 seconds. [ADR 10](0010-operations.md) has more reasons.
- **A library for Slack.** It is one request with a small JSON object.
- **Buttons in Slack for the link.** Slack sends every press to the app, which would need a public address for that.
- **A template for the body of a webhook**, so that it fits any program. It is a language of its own, with mistakes that show only when an alarm comes. Tools that connect programs can change the body.
- **Webhooks without TLS** for programs in the same network. The data and the link would be readable on the way, and see [ADR 8](0008-outbound-connections.md).
- **The interfaces of email providers.** Each one is different, and all of them have SMTP.

## Consequences

- Each channel sends one message at a time, so a webhook that does not answer delays the other webhooks by 15 seconds for each attempt.
- Whoever reads the table sees who was invited and who forgot a password, but gets no link.
- If a mail server takes a message but its answer gets lost, the person gets two messages, and only the link in the newer one works.
- A password that an administrator resets by email is gone at once, also if the message cannot be sent. The page of the user says so, and the administrator can hand over a link instead.
- Whoever deletes what a message is about need not look for messages: the composer cancels them.
