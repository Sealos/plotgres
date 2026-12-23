# 12. Messages to people

Status: accepted

## Context

New users and people who forgot their password need a link. Alerts and reports will follow, also through Slack. A mail server can be slow or away for hours, several instances can run, and a small installation has only PostgreSQL. A link opens an account, so it matters who can read what is stored: administrators of PostgreSQL, everyone with a backup, and whoever gets hold of either.

## Decision

- **A table is the queue.** A message is added in the transaction of what it is about. Each instance claims one at a time with `FOR UPDATE SKIP LOCKED`, sends it outside of the transaction and records the result. A claim ends after 2 minutes, so a message of an instance that died is sent by another one. An instance that stops gives its message back at once. A message can therefore arrive twice, but it is not lost.
- **The text is not stored.** The table has the kind of a message, the user and the address. A composer writes the text when it is sent. For a link this means that the token is made then, and the database only gets its hash, as for every other link. A later attempt makes a new token. The text also follows the settings of that moment: while passwords are turned off, an invitation says how to sign in through a provider, and every other message is cancelled.
- What ends a link also cancels the message that would bring one: a changed email or role, a deactivation, a newer link, a password. Both sides lock the user first, so one of them always sees the other. A message that the mail server is getting in that moment can still arrive. It is then recorded as sent, and its link does not work.
- **Channels and kinds are apart.** A message is a title, paragraphs, a link and a note. Each channel shows it in its own way and escapes it. Retries, limits and the list do not know about email.
- **Links that someone asks for at the sign-in have a table of their own.** Everyone can ask for one for everyone else. So this must not remove the password, end sessions, or replace any other link. A user can have several, and all of them end when one is used. The limit of 3 in an hour is as long as a link works, so whoever gets no other one still has some that work. Only messages that arrived count for it. A higher limit of 10 attempts keeps strangers from using the server to send without end while none arrives. Who asks while a message waits gets no second one: the next attempt is made at once.
- **A request for such a link is answered before Plotgres looks for the account.** The work waits in memory, with a limit. If the server stops in that moment, the person has to ask again.
- **Email uses SMTP and the standard library**, with STARTTLS or TLS. Plotgres stops if the server does not offer what is configured. The settings are environment variables only, so nobody who takes over an administrator can send the email, with its links, through a server of their own.

## Alternatives

- **Store the text, encrypted with the key for passwords.** A backup alone would reveal nothing. But the link would still exist in two places for as long as the server of the recipient is away, and the key would open it.
- **Send within the request.** Needs no table. But a slow server blocks the administrator, a failure is lost, and the time of the answer tells whether there is an account.
- **`LISTEN` and `NOTIFY`.** Not needed: the instance that adds a message wakes itself, and looks for others every 30 seconds. [ADR 10](0010-operations.md) has more reasons.
- **The interfaces of email providers.** Each one is different, and all of them have SMTP.

## Consequences

- Whoever reads the table sees who was invited and who forgot a password, but gets no link.
- If a mail server takes a message but its answer gets lost, the person gets two messages, and only the link in the newer one works.
- A password that an administrator resets by email is gone at once, also if the message cannot be sent. The page of the user says so, and the administrator can hand over a link instead.
- A new kind of message with other content, such as an alert, needs a column that refers to it.
