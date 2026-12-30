# Security

<!--
title: Security: read-only roles, encryption and access
description: Connect a PostgreSQL database safely: create a read-only role, use row-level security, look after the encryption key, and control who can sign in.
-->

Before you connect your first database, create [a read-only role](#a-read-only-role-for-your-data) for it and [back up the encryption key](#the-encryption-key). The rest of this page is a reference for whoever runs Plotgres: how access works, what leaves the server, and which risks remain.

## What Plotgres protects, and what it does not

Plotgres stands between people and your databases, and enforces these boundaries:

| Between | Plotgres makes sure that |
|---|---|
| Someone without an account and Plotgres | they see only the sign-in page, and guessing passwords is slow. If you allow these, a [public link](#public-links) shows one dashboard, a [signed embed](#signed-embedding) shows a dashboard filtered by the values that the other site signed, and an [access token](#access-tokens) gives at most the access of its owner, or what you named for a service token. With the secret of an [address for events](#addresses-for-events), a program can add events to one folder and change those it sent, but read nothing |
| Another website and the browser of your people | it cannot act in their name |
| A person and a connection | they can do only what their role and [access level](getting-started.md#roles-and-access-levels) allow. This is checked for every request, and again while a query runs |
| Plotgres and your databases | queries run in read-only transactions with limits, and the role cannot read Plotgres's own data |
| A copy of Plotgres's database and your databases | the passwords and keys in it are encrypted |

Plotgres is a young project, so don't rely on it alone. A [role that can only read](#a-read-only-role-for-your-data) and [backups](installation.md#back-up) limit the damage that a bug in Plotgres could do. See also [how mature it is](who-it-is-for.md#how-mature-it-is).

Plan for these risks, which Plotgres does not remove:

- Administrators of Plotgres can use every connection, read every query in the history, and see what is in other people's personal folders. They can see the rows that row-level security shows to someone else, by [viewing Plotgres as that person](#see-plotgres-as-someone-else). They can also connect to every host that [you allow](configuration.md#allowed-hosts).
- Anyone who controls the server, or has both Plotgres's database and the encryption key, can read the passwords and keys of your databases.
- People with the SQL level share a database role. On the same connection, they can see each other's running queries in `pg_stat_activity`, including the values in them, and stop them with `pg_cancel_backend` and `pg_terminate_backend`. If people must not see each other's work, make separate connections with separate roles.
- People with the SQL level can get around [row-level security](#tell-the-database-who-runs-a-query) by pretending to be someone else, unless the database [checks who asks](#let-the-database-check-it). Even then, the author of a question can write SQL that passes the rows of whoever opens it on to the author.
- The privileges of the role are the limit for SQL. Plotgres does not judge SQL by its text. If the role can do harm, so can someone with the SQL level.
- Heavy queries are bounded by the limits of the connection, but a few of them can still slow down a small server.
- Data that someone has already seen stays on their screen or in the file they exported after you take their access away.

If a query ignores the request to stop, Plotgres ends its process in PostgreSQL, up to about 20 seconds later. The query keeps its slot in the limit of the connection until the process has ended, or for a minute if Plotgres cannot end it. Ending a process needs one more database connection for a moment, so give the role [a higher connection limit](#a-read-only-role-for-your-data) than the connection has in Plotgres. If the address of a connection leads to several servers, such as read replicas, Plotgres may look on the wrong one and not find the process.

## The encryption key

Plotgres needs the passwords of your databases to connect, so it encrypts them instead of hashing them. The key comes from `PLOTGRES_ENCRYPTION_KEY` and is never written to the database. A copy of the database alone does not reveal the passwords.

Create a key:

```sh
openssl rand -base64 32
```

**Back up the key, and keep it apart from the backups of the database.** Someone who has both can read the passwords. Do not commit the key to a Git repository, even a private one.

Besides passwords, client keys and SSH keys of connections, the key protects:

- the tokens or addresses for [Slack](configuration.md#slack), [Microsoft Teams](configuration.md#microsoft-teams) and [webhooks](configuration.md#webhooks), their signing secrets, and the key for the [AI SQL assistant](configuration.md#ai-sql-assistant), if an administrator entered them in Plotgres
- the [keys of other sites](embedding.md) for signed embedding
- the keys with which a database [checks who runs a query](#let-the-database-check-it)
- people's [second factors](#two-factor-authentication-2fa)
- [stored results](#stored-results), values in the history of alerts, and [lookup tables](#lookup-tables)

If you lose the key, you have to enter all of these passwords, keys and addresses again and connect Slack again. Lookup tables have to be pasted again, and other sites need new keys. For each database that checks who runs a query, write the SQL again and have its owner run it. People with a second factor need a recovery code or a reset. The values in the history of alerts are gone. Questions, dashboards and accounts stay, and stored results are made again.

[ADR 6](adr/0006-credential-encryption.md) describes the encryption.

### Replace the key

On Kubernetes, the guides for [the chart](kubernetes.md#replace-the-encryption-key) and [Terraform](terraform.md#replace-the-encryption-key) have the commands for steps 2 and 5.

If someone may have seen the old key, these steps are not enough. [Replace the secrets themselves too](#if-someone-may-have-seen-the-old-key).

1. Run [the query below](#what-still-needs-the-old-key). Each `key_id` stands for one key. If there are several, an earlier replacement was not finished. To find out which key is current, save a connection that has a password and run the query again. The row that now contains this connection has the `key_id` of the current key, and the others are older.
2. Set the new key, and add the old one to `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`, which you have to [add as a setting](configuration.md#add-or-change-a-setting). **Keep the keys that are already in that list**, because they can still be needed. Plotgres can now read what any of these keys encrypted.
3. Move everything to the new key:

   | What | How |
   |---|---|
   | Passwords, client keys and SSH keys of connections, and the keys with which a database [checks who runs a query](#let-the-database-check-it) | Open each connection and save it. The database needs no new SQL |
   | Slack, and the addresses for Microsoft Teams and webhooks, if they were entered in Plotgres | Save Slack under **Settings**. For each address, choose **Change** and **Save** |
   | The key for the AI SQL assistant, if it was entered in Plotgres | Save it under **Settings** |
   | [Second factors](#two-factor-authentication-2fa) | Each person signs in with a code from the app. Nobody can do it for them, and a recovery code does not count |
   | [Lookup tables](daily-use.md#lookup-tables-csv) | Nothing to do: the server re-encrypts them when it starts with the new key. If you run several servers, those that still have only the old key report that they cannot read the lists until they are replaced too. **Don't paste the lists again because of that** |
   | [Keys of other sites](embedding.md) | They stay with the old key, so [replace them](embedding.md#stop-it): make a new one, give it to the site, and delete the old one |

4. Run the query again until only the new key is left. That is the row with the connections that you just saved. [Some second factors](#second-factors-that-stay-with-the-old-key) may stay with an older key.
5. Remove `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`. Keep a copy of the old key for as long as you have backups from before, because they need it.

#### If the old key is removed too early

If you still have the old key, add it to the list again and everything works as before. Without it, whatever still needed it is lost:

| What | What happens | What to do |
|---|---|---|
| Passwords, client keys and SSH keys of connections | Plotgres cannot connect, so questions, schedules and alerts there fail | Enter them again |
| The key with which a database [checks who runs a query](#let-the-database-check-it) | Queries on this connection fail | Write the SQL again, let the owner of the database run it, and save |
| Slack, and the addresses and signing secrets for Microsoft Teams and webhooks | Alerts and reports do not arrive there | Enter them again |
| The key for the AI SQL assistant | The assistant says that an administrator has to enter it again | Enter it again |
| Second factors | Codes from the app do not work, including those of administrators | Use a recovery code and set it up again, or have it reset |
| Keys of other sites | Dashboards there show **This dashboard is not available** | Make new keys, and give them to the sites |
| Lookup tables | Questions that use them fail | Replace each list by pasting it again. Only the owner of a private list can do that |
| Values in the history of alerts | They are missing | They cannot be recovered |

#### Second factors that stay with the old key

The query lists people until they enter a code from their app, for example when they sign in with their password. Wait for them, or choose **Reset two-factor authentication** under **Users**. Some people never enter a code, and their second factors may stay behind when you remove the old key:

- Deactivated people. If you activate one later, reset the second factor then.
- People who sign in only through a provider. They can go on doing so, because Plotgres does not ask them for a code there. Where Plotgres does ask for their password and a code, such as for a new access token, the code from the app no longer works. They need a recovery code or a reset.
- Everyone, if [signing in with a password is off](sign-in.md). If you turn it on again, for example because the provider is down, they need a recovery code or a reset.

You cannot reset your own second factor under **Users**, so enter a code from your app once before you remove the old key. If you are the only administrator and can't do that, sign in with a recovery code and set it up again. Or run `plotgres password-link` [on the server](sign-in.md#if-no-administrator-can-sign-in), which removes your second factor.

<a id="if-somebody-may-have-seen-the-old-key"></a>

#### If someone may have seen the old key

Anyone who has the old key and a copy of the database, such as a backup, can read everything that the key protected. Encrypting it again does not change that. Replace the key as above, and replace these too:

- Database passwords: change them in the databases, then enter them in the connections.
- Client keys: make new ones with new certificates, and let the databases refuse the old ones.
- SSH keys: make new ones, and remove the old public keys from the SSH servers.
- Keys with which a database checks who runs a query: write the SQL again, let the owner run it, and save. The new SQL removes the old key.
- The key for the [AI SQL assistant](configuration.md#ai-sql-assistant), if it was entered in Plotgres: make a new one, and revoke the old one at the provider.
- The token or the webhook of Slack, if it was entered in Plotgres: make a new one, and revoke the old one in Slack.
- Addresses and signing secrets for Microsoft Teams and webhooks, if they were entered in Plotgres: make new ones, and turn off the old ones there.
- Second factors: everyone has to set up theirs again. Reset those of other people right away instead of waiting for them.
- Keys of other sites: [replace them](embedding.md#stop-it), and delete the old ones at once.

[Stored results](#stored-results), [lookup tables](#lookup-tables) and values in the history of alerts can be read in such a copy too, and nothing can undo that.

#### What still needs the old key

Run this in Plotgres's own database. Each row is a key, with everything that it encrypts. If you [chose another schema](configuration.md#the-schema), write its name instead of `plotgres`, here and in the commands below. Put it in double quotes if it has capital letters, spaces or other special characters.

```sql
SELECT key_id, string_agg(name, ', ') AS connections FROM (
  SELECT key_id, name FROM plotgres.connections WHERE key_id IS NOT NULL
  UNION ALL SELECT k.key_id, c.name || ' (key for who runs a query)' FROM plotgres.connection_identity_keys k JOIN plotgres.connections c ON c.id = k.connection_id
  UNION ALL SELECT client_key_key_id, name || ' (client key)' FROM plotgres.connections WHERE client_key_key_id IS NOT NULL
  UNION ALL SELECT ssh_key_key_id, name || ' (SSH key)' FROM plotgres.connections WHERE ssh_key_key_id IS NOT NULL
  UNION ALL SELECT convert_from(substring(secret FOR 16), 'UTF8'), '(second factor of ' || email || CASE WHEN active THEN '' ELSE ', deactivated' END || ')'
    FROM plotgres.second_factors JOIN plotgres.users ON users.id = user_id
  UNION ALL SELECT key_id, '(Slack)' FROM plotgres.slack_workspace
  UNION ALL SELECT key_id, '(help with SQL)' FROM plotgres.sql_help_settings WHERE key_id IS NOT NULL
  UNION ALL SELECT key_id, '(key of the site ' || name || ')' FROM plotgres.embed_keys
  UNION ALL SELECT l.key_id, '(list ' || l.name || CASE WHEN is_private THEN ', private to ' || email ELSE '' END || ')'
    FROM plotgres.lists l JOIN plotgres.users u ON u.id = owner_id
  UNION ALL SELECT address_key_id, '(' || channel || ') ' || name FROM plotgres.webhooks
) AS encrypted GROUP BY key_id;
```

If you have moved to environment variables, the settings that were entered in Plotgres before are still stored. These commands remove them:

- Slack: `DELETE FROM plotgres.slack_channels; DELETE FROM plotgres.slack_workspace;`
- Addresses for Microsoft Teams: `DELETE FROM plotgres.webhooks WHERE channel = 'teams';`. For webhooks, write `'webhook'` instead.
- The model for the AI SQL assistant: `DELETE FROM plotgres.sql_help_settings;`

The query does not list stored results, values in the history of alerts, or reports that are waiting to be sent. [Stored results](#stored-results) are made again. Values in the history of alerts can only be read with the key that was in use at the time, and a report that was waiting during the change can be lost.

### Stored results

Plotgres stores the results of questions [with a schedule](daily-use.md#schedules), the values in the history of [alerts](daily-use.md#alerts), and the contents of a [report](daily-use.md#reports) until it is sent. All of them are in Plotgres's database, encrypted with the key. The only other data it stores is what people type or paste, such as [lookup tables](#lookup-tables).

Backups contain the results, encrypted, so someone with a backup and the key can read them. To leave them out, add `--exclude-table-data='plotgres.question_result*'` to `pg_dump`. The next runs bring them back. To leave out reports that are waiting to be sent too, add `--exclude-table-data='plotgres.report_contents'`.

**If you [chose another schema](configuration.md#the-schema), write its name instead of `plotgres`** in these options. Otherwise the results stay in the backup, and `pg_dump` does not tell you. A name with capital letters, spaces or other special characters needs double quotes: `--exclude-table-data='"My reports".question_result*'`.

Access to the connection is checked each time a result is shown, until its last row is sent. Results are deleted when the question, its defaults or the database of the connection change. If the key is lost or replaced, results that cannot be read count as missing, and the questions run again.

To store no results for a connection, choose **Do not store results** under **More rules**. This forbids schedules there and deletes the stored results. Alerts still work, but their history and messages have no values, and reports leave out the cards of this connection. Pausing a schedule is not enough, because an editor can remove it and make a new one.

A connection that [tells the database who runs a query](#tell-the-database-who-runs-a-query) never has stored results, because each person can get different rows.

[ADR 14](adr/0014-stored-results.md) describes the design.

<a id="pasted-lists"></a>

### Lookup tables

People can paste [lists](daily-use.md#lookup-tables-csv) from a spreadsheet, such as names and addresses of customers. Tell them what they may put there.

The values are encrypted in Plotgres's database, and so in its backups. The names of lists and columns are not encrypted. To leave the lists out of a backup, add `--exclude-table-data='plotgres.lists' --exclude-table-data='plotgres.list_columns'` to `pg_dump`. Keep `plotgres.team_list_names`, which contains only names: without it, someone with the Explore level could take over the name of a list that the team's questions use. After you restore such a backup, administrators and people with the SQL level have to paste the lists again, under the same names.

Each query that uses a list sends its values to your database as bound parameters. They are never written there, and never become part of the SQL. The column names do, quoted and without apostrophes and backslashes. If your PostgreSQL logs statement parameters, for example of slow statements with `log_min_duration_statement`, the values end up in that log. `log_parameter_max_length = 0` prevents it.

The values are not in Plotgres's own log, the history of queries or the audit log. The audit log records who made, replaced, shared and deleted a list. For a private list, it leaves out the name.

The owner of a list, administrators, and everyone with the SQL level on the connection can change it, and with it what a question, a public link or an embedded dashboard that uses the list shows. Before a list is replaced, the page names the public and embedded dashboards that use it, and the audit log records the change for each of them.

Everyone with the Explore level on the connection sees the team's lists there. If a question returns values from a list, everyone who can open the question sees them, and so do visitors if it is on a dashboard with a public link.

Only the owner sees and uses a private list, and only in their own private questions and SQL that is not saved. Administrators don't see it, and nobody can find out its name by trying names.

A list is deleted with its connection. When someone leaves, their private lists stay encrypted in the database, where nobody can use them. To remove them: `DELETE FROM plotgres.lists WHERE is_private AND owner_id = (SELECT id FROM plotgres.users WHERE email = 'name@example.com');`

[ADR 49](adr/0049-pasted-lists.md) describes the design.

<a id="alerts-leave-plotgres"></a>

### What alerts send out

Anyone who can see a question can make an [alert](daily-use.md#alerts) on it and send it to any address that you allow. Values can therefore reach people without an account, and stay in their inbox.

To limit where email goes, set `PLOTGRES_SMTP_ALLOWED_DOMAINS`. An administrator chooses the channels for Slack and the addresses for Microsoft Teams and webhooks. Plotgres checks the recipients when an alert is saved, and again when a message is sent.

- A message contains the value, the condition and the name of the question only if the owner of the alert chose to include them.
- Each check runs with the access that the owner has at that time. If they have lost it, nothing is sent, including messages that were already waiting.
- A value keeps the rules of the connection it was read from, even if the question moves to another one.
- All alerts of one person together send at most 200 messages a day, and each message names that person. At most half of an instance's workers check alerts at the same time.
- The audit log has the recipients of every alert that someone makes or changes. Administrators see all alerts, and can pause or delete them.
- Connections that [tell the database who runs a query](#tell-the-database-who-runs-a-query) cannot have alerts.

<a id="reports-leave-plotgres"></a>

### What reports send out

Anyone who can open a dashboard can send it as a [report](daily-use.md#reports) to any address that you allow, with tables, pictures of charts and files. The one exception is an administrator, who can open other people's private dashboards but not send them. The limits on recipients and messages are the same as for alerts.

To forbid reports for a connection, choose **Do not store results** there. Connections that tell the database who runs a query are never in a report either.

- A report contains only the cards that its owner can see at that moment. If none is left, nothing is sent. Before each message, Plotgres checks the access again, and whether the dashboard and its questions have been archived or made private to someone else.
- Missing cards are marked as missing, without the names of hidden cards, PostgreSQL errors or names of connections.
- The contents of a report are stored encrypted for at most 24 hours, and deleted with its last message.
- [Links in cells](daily-use.md#links-in-cells) lead to `http`, `https` or a dashboard. A value can fill only a part after the host, or be the whole address, which the reader then sees. Addresses of dashboards contain values from the row, so recipients who forward a link pass those on.
- Values are escaped for HTML and Slack, and never treated as Markdown in Microsoft Teams. Files are protected against spreadsheet formulas in the same way as [exports](daily-use.md#export-as-csv).
- Emails load nothing from the web, so nobody learns who opened them. Pictures of charts are part of the message, and leave out columns that are hidden in the card's table.
- The audit log has the recipients of every report that someone makes or changes, and every test that people send to themselves. Administrators see all reports, and can pause or delete them.

### Public links

Anyone who has a [public link](sharing.md) sees its dashboard without signing in. Public links are off until an administrator allows them, or `PLOTGRES_PUBLIC_LINKS` does.

Before you allow them:

- Every editor can then make data public that they have access to. To keep a connection out of it, turn on **Never show it in public links and other sites** in that connection. The dialog for a new link lists the tables that it makes public, and [a globe marks them](sharing.md#see-which-tables-are-public) in the list of tables afterwards.
- A link can be passed on, and Plotgres cannot tell by whom. Give it an end date, and revoke it if it reached the wrong people.
- Everything on the dashboard becomes public: texts, titles, names of the tabs that show something, column names, filters with their defaults, and whatever editors add later. Editors see a mark that the dashboard is public, and their changes are in the audit log.
- Visitors can read all columns of a table that are not [hidden](daily-use.md#tables). They can also read a hidden one if a visible link has its value in the address. A column that is renamed in the query is no longer hidden. Leave out of the question what must never be public.
- Charts, maps and pivot tables give visitors only the columns that they draw, but with all of their rows. A map gives the places, and what was chosen to be shown about them. A key figure gives its number, the number it is compared with, and whether it is the oldest or only the first of several. It leaves out the number of rows and the date.
- [Events](daily-use.md#event-markers) appear only if the person who makes the link turns them on. The dialog names each of them. Later events are not added, and private events and those from a question are never shown. Check the names, which can contain something like the name of a customer.
- Filters don't protect data. A visitor can enter any value, unless the filter accepts only values from a list. Then they can choose from that list if the link shows it, and get only the default if it does not.

How Plotgres limits a link:

- The link contains 256 random bits, and the database stores only a hash. It is not in any log of Plotgres, the history or the audit log, and browsers don't pass it on to other sites. A proxy that logs all headers could still record it.
- Lists of filters can contain more than the cards show, such as the names of all customers. Visitors get them only if the person who makes the link allows it, and only while that person has access to them. If a filter accepts only the values of a list that visitors don't see, they [cannot change it](adr/0043-lists-that-a-link-does-not-show.md), and don't learn which values are in the list.
- A link runs only the queries of its dashboard, with the access that its creator has at that time. It stops within a second when it is revoked or expires, when its creator is deactivated or loses the access, when the dashboard is deleted or moved to a personal folder, and when an administrator turns public links off. Questions that are deleted or made private disappear from it. If a question reads another one, [both have to be visible](daily-use.md#start-from-another-question).
- Responses contain no SQL, no names of connections, databases or people, no identifiers and no error details. Revoked, expired and non-existent links all get the same response.
- Clicking on a card can only set filters that the visitor could change by hand, and never a fixed, signed or hidden one. Visitors don't learn where else a click would lead. See [ADR 46](adr/0046-going-deeper-with-a-click.md).
- Visitors get [a small share](sharing.md#limits) of what a connection allows, after everyone who is signed in.
- Other sites can show only the page `/embed`, and only if they are in the list. It does not use the session of someone who is signed in with the same browser.
- Search engines are asked not to list the pages, which they can ignore.
- Visitors who request data without reading it, or who send slowly, take up no slot on your database, and only limited memory for up to 30 seconds. With several large results, they can make other visitors wait, but not people who are signed in. If that happens, revoke the link.
- The history marks the queries of visitors, and shows the creator of the link and the version of the question in place of the SQL. The audit log records every link that was made or revoked, and by whom.

[ADR 18](adr/0018-public-links.md) has the reasons.

<a id="dashboards-inside-of-other-sites"></a>

### Signed embedding

With [signed tokens](embedding.md), another site can show a dashboard to its own users, filtered by values that it signs for each of them. This is off until an administrator allows it, or `PLOTGRES_SIGNED_EMBEDDING` does.

Before you allow it:

- **The key of a site opens the data of all its customers**, in every dashboard that other sites can show, because whoever has it can sign for anyone. Keep it on a server, and delete it if it reached the wrong people.
- The site decides who a visitor is. If it takes the customer from the address or a form, visitors can choose it themselves.
- The SQL has to filter by the signed value. Plotgres makes sure that the value reaches each query, but cannot know whether the query uses it as a filter.
- Every editor can let other sites show a dashboard whose data they have access to. To keep a connection out of it, turn on **Never show it in public links and other sites** in that connection.

How Plotgres limits an embed:

- It accepts only tokens signed with HS256 that are valid for at most 10 minutes. They need a value for every signed filter, and an empty value is refused.
- If a visitor tries to change, leave out or add to a signed value, nothing runs.
- A card that a signed filter does not affect is never shown, even if someone changes the dashboard or the question later. If a signed filter is deleted, the whole dashboard is no longer shown.
- Cached results, shared queries and lists of values are kept separate for each embed and set of signed values. Lists that could contain the names of other customers are not shown.
- Access stops within a second when signed embedding is turned off, when the key is deleted, when an editor stops the embed, and when the person who saved it loses the access. A token that is not renewed expires.
- The secret of a key is stored encrypted, and shown once. Neither the secret nor a token is in a log, the history or the audit log.
- Other sites can show only `/embed/signed`, and only if they are in the list. It uses nobody's session.
- If something is refused, the visitor sees no reason. The server log has it.

[ADR 40](adr/0040-signed-embedding.md) has the reasons.

### Addresses for events

Editors can make [addresses to which programs send events](daily-use.md#event-markers), such as a release. Each has a secret of 260 random bits, and the database stores only a hash of it.

Someone with the secret can add events to one folder and change those that it sent. They can read nothing, and every error gets the same response. If you see events that you don't recognize, revoke the address and choose to delete the events that it sent too.

The secret can be at the end of the address, for programs that cannot send a header. Plotgres never logs it, but **your reverse proxy probably logs whole addresses**, and so do some of the programs that send them. Keep the path out of the log for `/api/incoming-events/`, or replace what comes after it, as in [Behind a reverse proxy](reverse-proxy.md#leave-secrets-out-of-the-log). If you can't, use the `Authorization` header, and make sure that the proxy does not log that one.

An address stops working when its owner is deactivated or is no longer an editor. It does not stop because they no longer sign in, so deactivate people who leave.

Requests are limited for each address for events and for each client IP. Behind a proxy, Plotgres knows the client IP only if you set [which proxies to trust](configuration.md#trusted-proxies). People outside see such an event only if someone chose to show it, and no longer once the program changes it.

[ADR 56](adr/0056-events-from-programs.md) has the reasons.

### Access tokens

With an [access token](public-api.md), a program reads data without signing in. Tokens are off until an administrator allows them, or `PLOTGRES_API_TOKENS` does.

Before you allow them:

- A token is as good as a password for the data that it opens, and ends up in files, scripts and other services. Choose a short maximum lifetime, and give each program a token of its own with only what it needs.
- Everyone, including viewers, can then make tokens with their own access. You see all tokens in the settings, and can revoke each one.
- Deactivate people who leave in Plotgres too, even if you removed them at your sign-in provider. As a safety net, tokens [pause 30 days after their owner's last sign-in](public-api.md#when-people-leave), and their running queries stop, if the owner has no password in Plotgres or gets a role or access from [a group](#groups-at-a-sign-in-provider). If signing in with a password is turned off, this applies to everyone. You can choose another number of days. With 0, only the time that you chose for groups applies, if there is one. Tokens of other people with a password never pause.
- Ending the sessions of a person does not end their tokens. If someone else used the account, revoke those too. A changed or reset password does end them.
- Making a token needs the password, and a code if the person has a [second factor](#two-factor-authentication-2fa). People without a password in Plotgres are asked for neither, so someone who takes over their session can make a token. The audit log shows it.

What a token can do:

- A token can never do more than its owner may at that moment, and less if it has fewer scopes. It cannot sign in, make public links, show a dashboard in another site, or change accounts, users, tokens, settings and connections. A token of an administrator has no administrator rights.
- With `library:write`, it can overwrite the shared questions and dashboards that its owner can edit, and write data into texts that others read. It cannot remove anything that others depend on. The log has the `token_id` of each change.
- It cannot publish data. That covers dashboards with a public link, with a report or that [another site shows](#signed-embedding), the questions on them, and questions with an alert. A token cannot change any of these, unless the report or alert belongs to the owner of the token and goes only to them. Alerts that a token makes go only to its owner. A program that was misled, such as an AI application, therefore cannot send your data out in this way. See [what it builds](public-api.md#what-it-builds).
- With `schedule:write`, it makes schedules and alerts that continue after the token has ended. They stop when their owner loses the access.
- Service tokens don't belong to a person. They have only the access that you name, and nothing from groups.

Tokens for [files](files.md#what-the-token-may-do) can do more. With `files:write`, a token can change what is public. With `admin:write`, it can change connections, groups and people, and so who can see which data. Only an administrator can make that one. It works only for the command `plotgres apply`, and ends when they lose the role. It cannot make administrators, end accounts or change settings. A person who is added by a file cannot get a password until an administrator who is signed in invites them. Files cannot contain secrets. They name a variable that begins with `PLOTGRES_SECRET_`, or a file in one directory, so that a file cannot send another secret of the server to a host of its choice.

How Plotgres protects tokens:

- A token contains 260 random bits, and the database stores only a hash. It is not in any log, the history or the audit log.
- Tokens begin with `plotgres_pat_` or `plotgres_svc_`, and those of applications that signed in with `plotgres_app_` or `plotgres_ref_`, so that secret scanners can find them in code.
- A token and its running queries stop within a second when it is revoked or expires, when its owner is deactivated or loses the access, and when an administrator turns tokens off. All tokens of a person end when their password changes or is reset, because someone else could have made one.
- Pages of other sites cannot use the API, even with a token.
- The history has every query with the name of the token. The audit log has every token that was made or revoked, what it could do, and what was done with it.

### AI applications

The [MCP server](public-api.md#the-mcp-server) lets an AI application read data and, if its token allows it, build questions and dashboards. It is off until you allow it, even if access tokens are allowed.

- **What an application reads leaves your network**, unless its model runs there too. Decide who may do that, and with which data.
- A model can follow instructions that someone wrote into the data. Plotgres tells it not to, which is no protection. In Plotgres, a misled model could change questions and dashboards if its token has the scope `library:write`, but it cannot publish or delete anything. The greater danger is what else the application can do with the data. See [what to look out for](public-api.md#before-you-connect-an-ai-application).

People can [connect an application by signing in](public-api.md#connect-by-signing-in), once you list its host. The application then gets an access token, so everything above applies. In addition:

- You trust the host, and everything on it. An application describes itself in a document at its host. The page shows that host, and an application cannot use a name such as Claude from a host that you did not allow. Do not add a host where anyone can upload files.
- Plotgres sends the response only to an address on that host, or to a program on the person's computer. It cannot tell which program that is, and the page says so.
- Opening a link approves nothing. The person has to confirm with a click, and enter their password if they have one.
- The application's token changes at least every hour. If a code or a refresh token is used twice, someone else may have it, so Plotgres ends the connection and logs a warning. A refresh token that was just replaced still works for a minute, because a response can get lost.
- Plotgres opens only `https://` addresses on the listed hosts, only for people who are signed in, and only if the name leads to a public address. These hosts don't need to be in `PLOTGRES_ALLOWED_HOSTS`.

[ADR 23](adr/0023-public-api.md), [ADR 27](adr/0027-building-with-tokens.md) and [ADR 34](adr/0034-sign-in-for-applications.md) have the reasons.

<a id="help-with-sql-leaves-plotgres"></a>

### What the AI SQL assistant sends

The [AI SQL assistant](daily-use.md#ai-sql-assistant) sends the names of your tables and what people type to a language model. It is off until someone sets up a model and an administrator allows it for a connection.

It sends what the person writes, the SQL in their editor, and the names, types, keys and comments of the tables that the connection can read. For an error, it sends the code and the position. The person can preview all of it.

It does not send rows, results, parameter values, the values that a type or a `CHECK` lists, the text of an error, the content of lookup tables, sizes of tables, or who asks. The server takes nothing else from the page.

Anything that someone types can go out, including names, values in their SQL, and what they write about people.

Names and comments of tables can reveal something too. If they must not leave your network, use a model on a server of your own, or don't allow the assistant for that connection. Comments are cut after 300 characters. [What the role cannot read](#hide-a-table-or-a-column) is not sent.

If the SQL or the text contains a lookup table as `{{list:name}}`, Plotgres replaces that name everywhere in both before it sends them. A name that never appears in this form is sent as typed, because Plotgres cannot know that the word is the name of a list. The same goes for a list that is named like a table, a column or an SQL keyword, and for a name directly beside other letters, as in Japanese or Chinese text without spaces.

How long the provider keeps the data, and whether it trains on it, is between you and the provider.

A comment in the database or in SQL can give the model instructions. Plotgres tells the model to ignore them, which is no protection. The answer is only text, though, so the worst result is a wrong or harmful proposal that someone reads, takes and runs. It then has the rights and limits of that person and of [the role of the connection](#a-read-only-role-for-your-data), like any other SQL. Links and pictures in an answer are shown as text, and invisible characters are removed, unless the SQL in the editor already has them.

Plotgres records who asked, when, for what kind of help, and how much was sent. It never records what was asked or answered, in the database or in the log. The audit log has changes to the settings and to what a connection allows. SQL that someone runs is in the history, as always.

[ADR 54](adr/0054-help-with-sql.md) has the reasons.

## A read-only role for your data

What the role may do in PostgreSQL is the real limit, so create one with as few privileges as possible before you connect a database. Everyone who can write SQL on the connection can read everything that this role can read.

Connect to the database that you want to explore, as an administrator. The first command needs a superuser or a role with `CREATEROLE`. The owner of the tables and schemas can run the others. Replace the names and the password:

```sql
CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO plotgres_reader;
```

The last line lets the role read tables that you create later. It applies only to tables created by the role that runs it, so repeat it for every role that creates tables. For more schemas, repeat the last three lines.

If PostgreSQL warns that "no privileges were granted", the command did nothing. The owner of the object or a superuser must run it.

Do not use `pg_read_all_data` or a superuser, which can read far more than you want to show. [Plotgres refuses or warns about](#enter-it-in-plotgres) only some of these roles. Do not use the role from `PLOTGRES_DATABASE_URL` either, because it owns the data of Plotgres.

To use tables of another database too, see [Combine databases](combine-databases.md). It needs a role of its own on the other server.

Plotgres runs each query in a read-only transaction and rolls it back, but that is only a second line of defence. If the role has the privileges, a query can still have effects that no rollback undoes:

- A function can reach outside the transaction, for example to another server or to a file.
- On PostgreSQL 14 and 15, a query can leave the read-only mode. Changes to tables are still rolled back, but a sequence keeps its new value.
- A role that can run programs on the database server can do anything there. [Plotgres refuses such a role](#roles-that-control-the-server), unless you allow it.

### Backslashes in strings

You can skip this unless your database has `standard_conforming_strings` turned off, usually because of an old application. The setting decides whether a backslash in `'…'` is an ordinary character, and has been on by default since PostgreSQL 9.1. From PostgreSQL 19 on, it can't be turned off.

Plotgres turns it on for each of its queries, whatever the server or the role says. It has to know where strings end, so that a value that someone chose cannot break out of one.

To check, sign in with another program as the role that Plotgres uses. In Plotgres itself, the answer is always `on`:

```sql
SHOW standard_conforming_strings;
```

If the answer is `off`, look at the questions that have a backslash in a string. They can find other rows without an error, so an alert can fire or stay silent by mistake. For example, `LIKE '%a\nb%'` used to look for a line break between a and b. Now it looks for `anb`, because `LIKE` drops a single backslash. Write an `E` in front of such a string, which means the same everywhere:

| Before | Now |
|---|---|
| `'a\nb'`, with a line break | `E'a\nb'` |
| `'it\'s'` | `'it''s'` or `E'it\'s'` |
| `'C:\\data'` | `'C:\data'` or `E'C:\\data'` |

Views are not affected. Functions can be: one in PL/pgSQL, or in SQL between `$$`, reads its strings when it runs. `ALTER FUNCTION … SET standard_conforming_strings = off` keeps the old meaning for that function.

### Hide a table or a column

Privileges add up. The commands above let the role read every table, so granting less afterwards hides nothing. Revoke the privilege first, then grant the columns that may be seen:

```sql
REVOKE SELECT ON customers FROM plotgres_reader;
GRANT SELECT (id, created_at) ON customers TO plotgres_reader;
```

To hide the whole table, leave out the second line. Then check a hidden column. The answer must be `false`:

```sql
SELECT has_column_privilege('plotgres_reader', 'customers', 'email', 'SELECT');
```

- New tables get the default privileges, so the role can read them at once. If a new table contains secrets, revoke `SELECT` in the same transaction that creates it. Or leave out `ALTER DEFAULT PRIVILEGES`, and grant each new table yourself.
- A view shows what its owner can read, so hide the views of a hidden table too.
- `GRANT SELECT ON ALL TABLES` makes everything visible again. Do not repeat it after you have hidden something.

### Check what the role can do

For a saved connection, open the connection and then **Database user**. It lists what the role may do besides reading, where each right comes from, and the SQL that takes it away. This also works for a connection that Plotgres refuses.

What helps depends on where the right comes from:

| The right comes from | What helps |
|---|---|
| The role itself | Revoke it from the role |
| A group that the role belongs to | Take the role out of the group, or revoke the right from the group. Revoking it from the role alone changes nothing |
| `PUBLIC` | Grant it to the roles that need it, then revoke it from everyone. [See below](#privileges-that-every-role-has) |

Plotgres never runs this SQL. Read it, and give it to whoever administers the database. The page says which role can run it. Then press **Look again**. The page reads only the system catalogs, and cannot know what a function does.

Plotgres also runs this check by itself, soon after you save a connection and then about once a day. If the role can do more than read, administrators see a warning in the list of connections and on the page of the connection until the rights are gone. With `PLOTGRES_DUE_WORK` set to `route` or `off`, the check runs only when the route is called or when Plotgres starts.

Rights that PostgreSQL gives to every role, such as temporary tables, don't trigger the warning. Neither do rights that only read, such as `pg_read_all_data`, or functions that run as their owner. If the role is meant to have its rights, press **Hide warning**. The warning comes back when the role gets another kind of right.

To check a role before you enter it, run the query below as an administrator, in the same database. It lists what the role may do besides reading, itself or through another role. It reads only the system catalogs and changes nothing:

```sql
WITH role AS (
  SELECT * FROM pg_roles WHERE pg_has_role('plotgres_reader', oid, 'MEMBER')
), relation AS (
  SELECT c.oid, c.relkind, format('%I.%I', n.nspname, c.relname) AS name
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE c.relkind IN ('r', 'p', 'v', 'f', 'S') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
), finding AS (
  SELECT 'member of' AS object, rolname::text AS name, 'everything that role can do' AS can
  FROM role WHERE rolname <> 'plotgres_reader'
  UNION ALL
  SELECT 'role', rolname, attribute
  FROM role, LATERAL (VALUES
    ('SUPERUSER', rolsuper), ('CREATEROLE', rolcreaterole), ('CREATEDB', rolcreatedb),
    ('REPLICATION', rolreplication), ('BYPASSRLS', rolbypassrls)) AS a (attribute, has)
  WHERE has
  UNION ALL
  SELECT 'database', datname, privilege
  FROM role, pg_database d, unnest(ARRAY['CONNECT', 'CREATE', 'TEMPORARY']) AS privilege
  WHERE datallowconn AND has_database_privilege(role.oid, d.oid, 'CONNECT')
    AND has_database_privilege(role.oid, d.oid, privilege)
    AND (datname <> current_database() OR privilege <> 'CONNECT')
  UNION ALL
  SELECT 'schema', nspname, 'CREATE'
  FROM role, pg_namespace n WHERE has_schema_privilege(role.oid, n.oid, 'CREATE')
  UNION ALL
  SELECT CASE relkind WHEN 'S' THEN 'sequence' ELSE 'table' END, relation.name, privilege
  FROM role, relation,
    unnest(ARRAY['INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER', 'USAGE']) AS privilege
  WHERE CASE
    WHEN relkind = 'S' THEN
      CASE WHEN privilege IN ('USAGE', 'UPDATE') THEN has_sequence_privilege(role.oid, relation.oid, privilege) END
    WHEN privilege = 'USAGE' THEN false
    WHEN privilege IN ('INSERT', 'UPDATE', 'REFERENCES') THEN has_any_column_privilege(role.oid, relation.oid, privilege)
    ELSE has_table_privilege(role.oid, relation.oid, privilege)
  END
  UNION ALL
  SELECT 'function', p.oid::regprocedure::text, 'run with the privileges of ' || pg_get_userbyid(proowner)
  FROM role, pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
  WHERE prosecdef AND prorettype NOT IN ('trigger'::regtype, 'event_trigger'::regtype)
    AND has_function_privilege(role.oid, p.oid, 'EXECUTE') AND has_schema_privilege(role.oid, n.oid, 'USAGE')
)
SELECT object, name, string_agg(DISTINCT can, ', ') AS can FROM finding GROUP BY object, name
UNION ALL
SELECT 'checked', current_database(), 'what the other rows say'
ORDER BY object, name;
```

The row `checked` names the database that you looked at. For the others:

| Row | What to do |
|---|---|
| `member of`, `role` | There must be none. Start again with a new role instead of repairing this one |
| `table`, `sequence` | There must be none. Revoke the privilege from the role, or from `PUBLIC` if everyone has it |
| `schema`, `database`, `function` | PostgreSQL gives some of these to everyone. [See below](#privileges-that-every-role-has) |

Then check that the role can sign in and read. `psql` asks for the password:

```sh
psql 'postgres://plotgres_reader@db.example.com:5432/shop?sslmode=verify-full&sslrootcert=system' \
  --command 'SELECT 1 FROM orders LIMIT 1'
```

`sslrootcert=system` uses the certificate authorities of your system and needs `psql` 16 or later. With an older version, or with a private authority, give the path of a certificate file instead.

**Never test with a real `DELETE` or `UPDATE`.** If the role can write after all, your data is gone.

<a id="what-everybody-may-do"></a>

### Privileges that every role has

Every role belongs to `PUBLIC`, which has some privileges by default. You cannot take them away from one role, only from everyone. Other applications may need them, so grant them to the roles of those applications first.

| The role can | Take it away from everyone | Who must run it |
|---|---|---|
| Create tables in the schema `public`. This is so on PostgreSQL 14, and in databases that were upgraded or restored from version 14 or older | `REVOKE CREATE ON SCHEMA public FROM PUBLIC` | Owner of the schema |
| Create temporary tables, which can fill the disk | `REVOKE TEMPORARY ON DATABASE shop FROM PUBLIC` | Owner of the database |
| Connect to the other databases of the server | `REVOKE CONNECT ON DATABASE other FROM PUBLIC` | Owner of that database |
| Run functions. One that is marked `SECURITY DEFINER` has the privileges of its owner, so it can write | `REVOKE EXECUTE ON FUNCTION name(arguments) FROM PUBLIC` | Owner of the function |

A superuser can run all of them. If anyone else does, PostgreSQL may only warn that "no privileges could be revoked" and change nothing, so run the query again afterwards. Also run it after you create functions, because everyone may run a new function.

The query does not show everything. The role can still change its own password, create large objects, and slow down the server with heavy queries. Functions of extensions such as `dblink` can reach other servers, so install such extensions only where you need them.

### Enter it in Plotgres

As an administrator, open **Connections**, then **New connection**, and enter the host, the database and this role.

- **TLS mode** starts at `verify-full`, which encrypts the connection and checks the certificate and the host. If the server's certificate was signed by a private certificate authority (CA), such as your own or that of your cloud provider, paste the CA certificate. With `require`, the connection is encrypted, but someone could pretend to be your server. With `disable`, the data can be read on the way. See [how the password is protected](#protect-the-password-in-transit).
- **Default access level** starts at **None**, so that only administrators can use the connection. Give access to [a group](getting-started.md#groups) or to each person, or choose a level for everyone.
- **Limits** protect the database: the time, the rows and the size of one query, and the number of connections. One person can use about half of these connections at once, and at least one.
- **Test connection** signs in and warns if the role is a superuser, can change data, can replicate, can read everything through `pg_read_all_data`, can see everyone's queries through `pg_monitor` or `pg_read_all_stats`, or can reach the files or programs of the server. It does not find everything that [the query above](#check-what-the-role-can-do) finds.

The password is never shown again. If you change the host, the port, the user, the encryption or the SSH tunnel, you have to enter it again. Otherwise an administrator who does not know the password could send it to another server.

**Keep your data in a different database from Plotgres's own.** It can be on the same server. In Plotgres's database, a function marked `SECURITY DEFINER` can show what the role cannot read itself. Plotgres cannot know what a function does, so the test only warns that there is one.

Plotgres refuses a role that could read its own data, such as the password hashes:

- in the database that holds the tables of Plotgres, every role that can read them, directly or through a view. This includes `pg_read_all_data`. The same goes for the tables of any other Plotgres in that database. Plotgres recognizes them by their content, whatever [the name of the schema](configuration.md#the-schema).
- in any database, every role that can read a foreign table that leads to these tables, [as far as Plotgres can know it](combine-databases.md#the-data-of-plotgres).
- in every database of the same server, a superuser, and a role that can reach the files or programs of the server.

#### Roles that control the server

A superuser, or a role that can run programs or write files on the database server, can take over that server. In Plotgres, everyone with the SQL level on the connection could then do the same. So Plotgres refuses these roles:

- superusers
- members of `pg_execute_server_program` or `pg_write_server_files`, and roles that may run `lo_export`
- on PostgreSQL 14 and 15, roles with `CREATEROLE`, because they can make themselves a member

The role that a managed service gives you often has `CREATEROLE`, so Plotgres refuses it on PostgreSQL 14 and 15. Some providers stop such a role from joining `pg_execute_server_program`, but Plotgres cannot know that. Use that role to [create one that can only read](#a-read-only-role-for-your-data), and enter the new one.

If you cannot use another role, turn on **Allow a user that can control the database server** for this connection, under **More rules**. The test still warns. **Everyone with the SQL level can then run programs on that server.** On the server that has the data of Plotgres, these roles are always refused, whatever you choose.

Plotgres refuses `COPY` commands for every role, before they reach the database. That prevents accidents, but it does not stop someone who wants to run one: a `DO` block that contains `COPY ... TO PROGRAM` does reach the database, and only the privileges of the role prevent it.

After [an update from version 0.1.0](#update-from-version-010), such roles can be allowed on every connection that you had before.

<a id="the-password-on-its-way"></a>

#### Protect the password in transit

With the TLS modes `require` and `disable`, someone in the network can pretend to be your server. Plotgres then never sends the password itself. It accepts only SCRAM and MD5, which prove that Plotgres knows the password.

- Use a long random password, for example from `openssl rand -hex 24`. A weak one can still be guessed from such a proof, and much faster with MD5 than with SCRAM, the default since PostgreSQL 14.
- If your server or your connection pooler asks for the password in clear text, for example with LDAP, PAM or `auth_type = plain` of PgBouncer, the connection fails with an explanation. Use `verify-full`, or `verify-ca` with the certificate of your own authority.
- With `verify-ca` and no certificate of your own, every public authority is trusted, for any host. Anyone with a valid certificate can then pretend to be your server.

#### SSH tunnels

If the database can be reached only from another server, open **SSH tunnel** in the connection and enter that server. Plotgres signs in there with SSH and connects to the database through it. Enter the database host as the SSH server knows it: `localhost` means the SSH server itself.

Prepare the SSH server first:

1. Make a key only for Plotgres: `ssh-keygen -t ed25519 -f plotgres_tunnel`.
2. Make a user without a shell, for example with `useradd --create-home --shell /usr/sbin/nologin plotgres-tunnel`.
3. Put the public key into that user's `.ssh/authorized_keys`, with this in front of it, so that the key works only for this database:

   ```text
   restrict,port-forwarding,permitopen="db.internal:5432" ssh-ed25519 AAAA...
   ```

   The host has to be exactly as in the form.

Then enter the SSH host, the user and the private key in the form. If the key has a passphrase, enter that too. It is used once, and the key is stored encrypted, without the passphrase.

Compare the key of the SSH server. Plotgres connects only to a server with the public key that is in the form, and never accepts a new one by itself. **Read the key from the server** fills it in and shows its fingerprint. Someone else could be answering at that moment, so compare it on the server with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`. If the server's key changes later, every query of the connection fails and says so. Find out why before you enter the new one.

- If you change the SSH host, its port, its user or its key, you have to enter the private key and the password of the database again.
- The tunnel protects the way to the SSH server. Behind it, the TLS mode decides, and `verify-full` still checks the host name of the database.
- Several queries share one tunnel. It closes with the last database session, after at most 5 minutes without a query. If it breaks, the queries in it fail, and the next one opens a new tunnel.
- SSH passwords, agents, SSH certificates and connections through several SSH servers are not supported.
- [`PLOTGRES_ALLOWED_HOSTS`](configuration.md#allowed-hosts) has to list both hosts. Plotgres cannot see which address the name of the database has behind the tunnel, so the name itself has to be in the list. A network that contains its address is not enough.

#### Client certificates

Some databases ask for a client certificate, in place of the password or in addition to it. In `pg_hba.conf`, that is `cert` or `clientcert=verify-full`. Open **Client certificate** under **Encryption**, and paste the certificate and its key, both in PEM format.

- The TLS mode has to be one that encrypts. A client certificate says nothing about the server, so keep `verify-full` if you can.
- If an intermediate authority signed the certificate, paste its certificate below yours.
- The key must not have a passphrase. `openssl pkey -in client.key -out client-plain.key` writes one without. Delete that file afterwards. Plotgres stores the key encrypted, and never shows it again.
- If you change the certificate, the host, the port, the user or the encryption, you have to enter the key again.
- The form shows when the certificate expires. After that, every query of the connection fails and says why. Plotgres does not renew it, and sends no reminder.

#### Tell the database who runs a query

With this setting, policies for row-level security can read the person's email with `current_setting('plotgres.user', true)`. If policies are new to you, [begin with an example](guides/row-level-security.md).

**By itself, this protects saved questions and dashboards, but not against people with the SQL level.** They can write `set_config('plotgres.user', ...)` into their query and see anyone's rows. Give the SQL level on such a connection only to people who may see all rows that the role can read, or [let the database check it](#let-the-database-check-it).

Materialized views have no policies. They contain the rows that their owner could see when they were filled. Do not let the role read one that has rows of several people.

Plotgres refuses roles that row-level security does not apply to: superusers and roles with `BYPASSRLS` or `REPLICATION`, on any server.

Such a connection has no schedules, stored results, alerts, reports, public links or signed embedding, because no signed-in person is there to name. For those, use [a second connection](#two-connections-for-row-level-security-and-automation).

<a id="who-runs-a-query-that-several-people-ask-for"></a>

##### When people share the result of a query

On a connection without this setting, everyone who can see a question gets the same rows. If someone opens a question while the same query is already running for another person, both get its result, and the database runs it once. It has to be the same version of the question on the same dashboard, with the same values.

Each person's access is checked first, and again every second until they have the rows. Someone who loses the access, signs out or is deactivated gets none. The history has an entry for each person. PostgreSQL sees one query, with the identifier of whoever asked first in its `application_name`.

Nothing is shared between people on a connection that tells the database who runs a query. The same goes for access tokens, for exports, for SQL that is not saved, and while an administrator [sees Plotgres as someone else](#see-plotgres-as-someone-else).

##### Two connections, for row-level security and automation

If you need row-level security and also schedules, alerts, reports, public links or signed embedding, make two connections to the same database:

| | For people | For automation |
|---|---|---|
| Role in PostgreSQL | `plotgres_people`, with policies that read who asks | `plotgres_jobs`, another role that can only read |
| **Tell the database who runs a query** | On | Off |
| Default access | View or Explore | None. Give it only to those who may see all of its rows |
| Use it for | Questions and dashboards that show each person their own rows | Schedules, alerts, reports, public links and [signed embedding](embedding.md) |

Policies apply to the second role too, and usually give it no rows, because it names no person. The best solution is to let it read only views with totals, and no tables:

```sql
CREATE SCHEMA totals;

-- Made by the owner of the table, and without security_invoker: it adds up all rows, whatever the policies say.
CREATE VIEW totals.revenue_by_month AS
SELECT date_trunc('month', paid_at) AS month, sum(total) AS revenue
FROM orders GROUP BY 1;

CREATE ROLE plotgres_jobs LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT USAGE ON SCHEMA totals TO plotgres_jobs;
GRANT SELECT ON totals.revenue_by_month TO plotgres_jobs;
```

Do not let `plotgres_people` read these views, because they bypass the policies on purpose. If the owner of the table is subject to its policies, because of `FORCE ROW LEVEL SECURITY`, the view shows only what they allow.

If a job needs the rows themselves, for example for signed embedding, let the role read the table, and add a policy for it:

```sql
GRANT SELECT ON orders TO plotgres_jobs;
CREATE POLICY jobs_read_all ON orders FOR SELECT TO plotgres_jobs USING (true);
```

- **Anyone who can use the second connection sees everything that its role can read**, whatever the policies say about them. Don't give access to it by default, and keep its dashboards in a folder of their own.
- Alerts and reports go out with these rows, so check who receives them.
- With signed embedding, only the signed filter separates your customers from each other. [Read what to look out for](embedding.md#what-to-look-out-for).
- A question belongs to one connection. To have the same numbers in both places, copy it and change its connection. A [view](daily-use.md#views-as-a-semantic-layer) keeps the definition in one place.

##### Let the database check it

With **Let the database check it**, Plotgres signs the email, and a function in the database checks the signature. People who write SQL can then no longer act as someone else in it. This works on PostgreSQL 14 and later, without an extension, and through a pooler in transaction mode.

1. In the settings of the connection, turn on both settings and choose **Write the SQL**.
2. Let the owner of the database run this SQL in that database, **with a different PostgreSQL user from the one in the connection**. It creates the schema `plotgres_identity`. The SQL contains a secret key, so send it like a password. Plotgres never runs it, and shows it only once. If your server logs all statements, the key is in that log too.
3. Write the policies with the function, and change those that read `plotgres.user`:

   ```sql
   ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
   CREATE POLICY own_rows ON orders TO plotgres_reader
     USING (owner = (SELECT plotgres_identity.email()));
   ```

4. Choose **Test connection**. It says whether the database checks who runs a query, and what is still missing. Then save.

Keep the `SELECT` around the function. Without it, PostgreSQL checks the signature again for every row, which is hundreds of times slower.

**Nothing in the database may still read `plotgres.user`**, because everyone who writes SQL can set it. The same goes for `plotgres.signed_user`, which only `plotgres_identity.email()` checks. While a policy, a view or a function reads one of them, Plotgres refuses the connection and names it. All connections to this database that tell who runs a query therefore have to change together.

Without a signature, the function returns null, so people who use the database in another way see no rows of such a policy. Give them a policy of their own.

Plotgres refuses the connection if its user, or a role that this user belongs to, could get the key: by reading its table or the files of the server, by running programs there, or by seeing the statements of others, as with `pg_monitor`. It also refuses an owner of tables with row-level security. [A read-only role](#a-read-only-role-for-your-data) has none of these rights.

To manage the keys:

- To replace a key, choose **Write the SQL with a new key**, let the owner run it, and save. In between, queries on the connection fail. The new SQL removes the old key. Do this if someone saw the SQL, and whenever other people administer a copy of the database, because a copy has the key too.
- Another connection to the same database gets a key of its own, and does not affect the first one.
- When you test the connection, Plotgres names the keys that none of its connections uses. They come from SQL that was run but never saved, from a deleted connection, or from another Plotgres. **Whoever has such a key can act as anyone**, so remove those that no other Plotgres needs.
- To remove a key of a connection that you deleted, or on which you turned this off: `DELETE FROM plotgres_identity.keys WHERE id = '...'`. The settings of a connection show the identifier of its key, and the audit log has it from when a key was added, replaced or removed.
- `DROP SCHEMA plotgres_identity CASCADE` removes everything, including the policies that use the function. Their tables then show no rows.

The check does not cover everything:

- A question runs as the person who opens it, and its author can write it so that it passes on what that person sees, for example through the list of running queries. PostgreSQL cannot tell that from an honest question, even with a role for each person. Give the SQL level only to people whom the others can trust with their rows, and if you're not sure about a question, look at its SQL before you open it.
- If a function in the database has `EXCEPTION WHEN OTHERS` and the key is removed at the very moment it runs, it can hide the refusal, and the query can succeed with a wrong number.
- With `EXPLAIN`, someone can find out whether a frequent value exists in rows that they cannot see. This is true of all row-level security in PostgreSQL.
- Views and functions that run with the rights of the table's owner bypass its policies, because the owner is exempt from them. From PostgreSQL 15 on, create such views with `security_invoker`.

Schedules, alerts, reports, stored results, public links, dashboards on other sites and service tokens still don't work on such a connection. If a report should have the same rows for everyone, make another connection to this database, with a role whose policies show just these rows, and without telling the database who asks. Personal access tokens and AI applications act as their owner.

[ADR 44](adr/0044-firm-row-level-security.md) has the design and its tests, and [ADR 53](adr/0053-jobs-as-their-owner.md) compares the ways to run jobs.

#### Hosts

By default, administrators can point Plotgres at almost every host that it can reach, including those inside your network. Only addresses that cannot be a database, such as the metadata service of a cloud, are always refused. [`PLOTGRES_ALLOWED_HOSTS`](configuration.md#all-settings) limits this.

## Users and passwords

An administrator adds users. Each gets a link and chooses a password with it. If [email](configuration.md#email) is set up, Plotgres can send the link. Otherwise the administrator hands it over, as [Getting started](getting-started.md#invite-a-colleague) shows. With a [default role for a sign-in provider](sign-in.md#who-can-sign-in), people of your organization get an account when they first sign in.

**Create a second administrator, and check that they can sign in.** Without email, nobody can reset their own password. If the only administrator forgets theirs, someone who can run commands on the server has to [make a link](sign-in.md#if-no-administrator-can-sign-in). Plotgres refuses to deactivate the last administrator who can sign in, or to take away their role.

- A link works once, within 24 hours, and whoever has it can take the account. An administrator who hands it over sees it once, and should send it in a way that only this person can read. If it doesn't work for the right person, someone else may have used it first: reset the password at once. A newer link, a deactivation, and a change of the email or the role end the previous link.
- **Reset password** is for someone who forgot it. Check that the request really comes from this person. The old password stops working and all their sessions end at once, before the new link arrives or is used. Leave **Also disconnect them** on if someone else may have known the password, because that person can have connected a [sign-in provider](sign-in.md) of their own. A script that sets a password [through the API](api.md#users) disconnects providers too, unless it says otherwise.
- **Deactivate** a person who leaves. They are signed out at once, and what they run stops, [as described below](#when-access-ends). Plotgres keeps what they made, and remembers their access in case you activate them again. If their email address is given to someone else, [change the email of the old account](sign-in.md#when-an-email-address-gets-a-new-owner).

Everyone can change their own password and end their own sessions, in their account.

People can also sign in [through Google, Microsoft or another provider](sign-in.md). Whoever administers the provider can then sign in as anyone in the domains that you listed.

<a id="a-second-factor"></a>

### Two-factor authentication (2FA)

Anyone with a password can add a code from an authenticator app, in their account under **Two-factor authentication (2FA)**. The sign-in then asks for the code after the password, so a leaked password is not enough. People who sign in through a [provider](sign-in.md) are not asked for a code, so set up 2FA at the provider for them.

To require it from everyone with a password, open **Settings**, or set [`PLOTGRES_REQUIRE_SECOND_FACTOR`](configuration.md#all-settings) to `true`, which nobody can then change in Plotgres. Anyone who signed in with only a password is signed out, and has to set up an app during the next sign-in before they see anything. An administrator who turns it on needs a second factor first.

**Someone who knows the password of an account without a second factor can add their own.** Require it early, and look for **Set up two-factor authentication** in the activity log.

- When you set up 2FA, Plotgres shows ten recovery codes, once. Each works for one sign-in in place of the app. To get new ones, set up the app again.
- If someone lost their phone and the recovery codes, an administrator opens that person under **Users** and chooses **Reset two-factor authentication**. Check that the request really comes from this person. A new password alone does not remove the second factor.
- If the last administrator lost both, run `plotgres password-link` on the server, as in [If no administrator can sign in](sign-in.md#if-no-administrator-can-sign-in). It prints a link to choose a new password and removes the second factor. It also ends the old password and all sessions of that administrator, and disconnects their sign-in providers.
- The fifth wrong code in a row blocks codes from the app for a minute, and each one after that for twice as long, up to an hour. A recovery code still works.
- Each code works once. If you are asked for one again right after signing in, wait for the next. The clock of the server has to be right to about 30 seconds, or no code works.

Two entries in the activity log can mean that someone else has the password. For a failed sign-in **with the right password but no valid code**, reset the password. **Someone entered the right password of …, and was asked for a code of their two-factor authentication** is the first step of every sign-in with 2FA. It is suspicious only if the person did not sign in right after it.

Setting up or turning off 2FA signs the person out in every other browser. Their access tokens keep working, because programs cannot enter a code. Each token has its own rights and expiry, and the account lists them. Making a token, connecting a provider or an application, and making a key for another site ask for a code too.

A fake sign-in page can pass on a code while it is valid, so look at the address before you enter one. A provider with passkeys protects against that.

### Groups at a sign-in provider

If you let [groups at a provider](sign-in.md#groups) decide about roles and access, whoever manages these groups decides who can read your data. Groups can make someone an administrator only if you allow it for that provider, with a setting of the server.

Without a new sign-in, access from a group does not end. A session lasts until it has not been used for 7 days, and for 30 days at most, unless you choose a shorter time under **Settings**. The person's alerts, reports and public links need no session and continue without a limit. So do the dashboards that they show [in other sites](embedding.md), including to people outside. To take access away at once, deactivate the person. To make them sign in again, choose **End all sessions**.

What a group gave ends when the person signs in through that provider without the group, and also when they sign in with a password or through another provider. Nobody can keep it by going around the provider.

Plotgres reads groups only from what the provider signed or answered about this person. If they cannot be read, the person keeps what they had, and administrators see that. By default there is no time limit for this, however often they sign in. [Choose a shorter time](sign-in.md#when-changes-apply) to set one.

- Nobody gets a higher role because a group was not confirmed. A lower role from a group stays until the provider confirms the same account again, or an administrator chooses a role.
- Plotgres stores only which of the groups in your list a person is in, and how many groups the provider named. The names of other groups are not stored or logged.
- The last administrator who can sign in keeps the role, whatever the groups say. An administrator whose role comes only from a group counts as another one, even after they have left the group, so [keep one by hand](sign-in.md#administrators-from-groups).

<a id="groups-that-are-made-in-plotgres"></a>

### Groups in Plotgres

Only administrators see [these groups](getting-started.md#groups) and decide who is in them. No sign-in confirms or ends a membership, so take people out when their work changes. A deactivated person stays in the group without any access, and has it again when you activate them.

**Setting a lower level for one person does not limit what a group gives them.** If you choose None for someone who is in a group with SQL on this connection, they still have SQL. The page of the person says which group it is.

<a id="see-plotgres-as-somebody-else"></a>

### See Plotgres as someone else

An administrator can see the library, dashboards and questions as another person does: open the user, then **See as this user**. [Getting started](getting-started.md#see-what-somebody-sees) shows it. The database gets the email of that person, so [row-level security](#tell-the-database-who-runs-a-query) shows their rows.

**Administrators can therefore read everyone's rows.** They could also do that by giving a user someone else's email. Choose administrators accordingly, and check the audit log. The person is not told, so if your company has rules about this, let your people know that it is possible.

- It is read-only. The server refuses changes, exports, messages, access tokens, links and signing in as someone else, for all tabs of this browser. The page also offers no printing and no pictures of charts, although the browser can still print the page as it is, with the bar at the top.
- Nothing from the person's personal folder is shown, and none of their private [lists](#lookup-tables) and [events](daily-use.md#event-markers). The page does not say whether there are any.
- It ends after 15 minutes, and at once if the administrator or the person signs out in any browser, gets another role or is deactivated. A query that is running then is stopped.
- The audit log records the beginning and the end, with both names. The history of queries shows the administrator, and the name of the person they saw Plotgres as.
- You cannot see Plotgres as another administrator, or do this with an access token or an AI application.

[ADR 52](adr/0052-see-as-somebody-else.md) has the reasons.

### Links by email

With email set up, everyone can ask for a link at the sign-in if they forgot their password.

**Anyone who can read a person's email can get their account**, as with every service that resets passwords by email. If a mailbox was taken over, change the email of the user in Plotgres, or deactivate the user, before you reset the password.

- Asking for a link changes nothing. The password and the sessions stay until the link is used, and then all sessions end. The link works once, within one hour. It does not end any other link, so a stranger cannot lock someone out by asking. They can only cause up to 3 messages an hour, or 10 attempts if none arrives.
- Such a link also disconnects your [sign-in providers](sign-in.md), because someone who knew the old password can have connected one. If you have any, the page says so, but not which. To keep them, clear **Also disconnect my sign-in providers**. You can connect them again in your account.
- People who have no password and sign in through a provider get no link, because a password would be another way in that the provider does not control. If they need one, an administrator makes a link for them.
- The response is always the same, and is sent before Plotgres looks for the account. Nobody can find out who has one, even by measuring the time.
- No link is stored. A waiting message contains only its subject and recipient. The link is made when the message is sent, and the database gets only its hash, so neither the database nor a backup has a link that works.
- Links start with `PLOTGRES_PUBLIC_URL`, never with an address from a request.
- While [passwords are turned off](sign-in.md#turn-off-passwords), there are no such links, and waiting messages with one are cancelled.

### When access ends

Every request checks the session, the role and the access level. If a request was accepted but its data arrives late, it is checked again before it does anything.

A running query or export is told to stop within about a second, on every instance of Plotgres, if the person could no longer start it:

- they are deactivated, or their role or access level is now too low
- the session that started it ended: they signed out, changed their password in another browser, or signed in again there, or an administrator ended the session or reset the password, or it [reached its limit](#what-plotgres-does)
- the connection was deleted
- they signed in again without the group at the provider that gave them the access or the role
- an administrator took them out of a group, deleted it, or changed what it gives

The same applies while Plotgres reads the tables and columns of a connection, the keys in a JSON column, or the values of a column, for someone who writes a question. If you change your own password, you stay signed in at that browser, and what its tabs run continues.

The person keeps the rows that had already arrived. While Plotgres cannot reach its own database, it cannot notice a change, and queries continue until their time limit.

<a id="earlier-versions"></a>

## Other applications on the same host

Plotgres can run [below a path](reverse-proxy.md#below-a-path), with other applications on the same host. **A script of any of these applications can then act as whoever is signed in to Plotgres in that browser.** It can read every result that they can see, run queries and change dashboards. If they sign in without a password, it can also make an access token that keeps working later. For an administrator, that is nearly everything. Nobody notices, because to the browser and to Plotgres the requests look like those of Plotgres itself.

**Give Plotgres a host name of its own**, such as `analytics.example.com`, unless you trust everything on the host, and whoever can change it, as much as Plotgres. Use a path for applications that belong together, for example Plotgres and the internal tool that links to it.

Plotgres cannot prevent this, because browsers separate sites by origin: the scheme, the host and the port, without the path. The check that refuses requests from other sites lets these through. Scripts cannot read the session cookie, but the browser sends it with their requests. The browser's storage is shared too, including SQL that someone has not saved yet.

The other application doesn't have to be malicious. A vulnerability that lets an attacker run a script in it is enough. Common cases are a wiki, a blog with comments, or anything that shows files of its users.

What is different below a path:

- The cookies have the path, so the browser does not send them to the other applications. Their servers never get anyone's session, but their pages can use it, as above.
- The cookies have the prefix `__Secure-` instead of `__Host-`, which browsers allow only for the whole host. Another host of your domain, such as `blog.example.com`, can therefore set a cookie with the same name. It cannot read anyone's session, but it can sign someone in to another account, or keep them from signing in.
- Two instances of Plotgres below different paths have separate sessions, and separate names in the browser's storage. A script of one can still act in the other. Do not put one below the path of the other, as with `/analytics` and `/analytics/team`, because the browser then sends the session of the outer one to the inner one too.
- `Strict-Transport-Security` applies to the whole host, and so to the other applications.

## Version history

Plotgres keeps the state of questions and dashboards before each change, with their SQL. **If someone wrote a secret into SQL or a description, changing it is not enough**, because the version before still has it. Change the secret itself. To remove the versions, delete the question permanently and save it as a new one, or wait until they are [too old](configuration.md#all-settings).

Anyone who can change a question or a dashboard sees its [earlier versions](daily-use.md#version-history), as far as their present access allows. A version on another connection needs access to that connection. What was replaced in a personal folder stays with whoever owned it then and the administrators. A card in an earlier version of a dashboard needs access to its question as it is now, and to the connection that the question had then. Visitors with a public link or on a site that embeds a dashboard get no versions.

## What everyone who signs in can see

- The names, descriptions and authors of all dashboards, with their tabs and texts, except for those in [personal folders](daily-use.md#the-library). Everyone also sees the names of all team folders. Do not write anything secret there.
- The names, descriptions and authors of all [events](daily-use.md#event-markers) that are not in a personal folder. Events from a question need access to the question. Without it, nothing shows that there are any.
- For a card whose data they may not see, only that it exists. It shows "No access", without its title.
- The filters of a dashboard with their labels and defaults, if they act on at least one card that the person can see. Do not use a secret as the default of a filter. An editor can also find out that a filter with a certain name exists although they cannot see it, because they get an error when they use the same name.

Editors and administrators also see the names and email addresses of everyone who has an active account, to choose who gets an [alert](daily-use.md#alerts) or a [report](daily-use.md#reports). Viewers see only their own address there. Without [email](configuration.md#email), nobody sees any, and people whose domain Plotgres may not write to are left out.

What people can do with the data depends on their [access level](getting-started.md#roles-and-access-levels) on the connection:

- **View**: see the name of the connection and its saved questions with their results, and export them. The SQL stays hidden, but the names of parameters and columns do not.
- **Explore**, for an editor: also read everything in the tables that the role of the connection can read, except system tables, and change and delete questions that were made in the visual query builder.
- **SQL**, for an editor: also change and delete every question, and run any SQL.

Every editor can change and delete every dashboard that is not private.

## What is recorded

The history of queries records who ran each query, when, the SQL and the outcome, without the result or the values of parameters. Queries of schedules are there too, with the owner of the schedule. Showing a stored result is not recorded, because no query runs, and neither is the short look at one column with which the SQL editor [suggests values](daily-use.md#values-while-you-write).

People who write SQL find their own queries in the editor. Administrators see everyone's under **Activity**, and can cancel those that are running. If an administrator ran a query while they saw Plotgres as someone else, it is recorded as the administrator's, with the name of that person beside it. A badge marks the queries that read a [list of values](daily-use.md#lists-to-choose-from) for a filter or a parameter, which people don't find among their own.

The audit log, also under **Activity**, records who did something, when, and from which IP address. It covers:

- sign-ins and failed sign-ins, second factors that were set up or lost, requests for a new password, and who saw Plotgres [as someone else](#see-plotgres-as-someone-else)
- changes to users, connections, access, groups and their members
- changes to schedules, alerts, reports, public links, dashboards in other sites and their keys, access tokens and addresses for events
- changes to the settings for Slack, the API and the AI SQL assistant, and to the addresses for Microsoft Teams and webhooks
- exports and deletions
- private questions and dashboards that were shared, and those that were made private or given to another owner

For a changed connection, it names the fields that changed. It has the old and the new value only for the default access, and for whether public links, suggested values, the AI SQL assistant and a user that can control the server are allowed. It never contains a password. An administrator of PostgreSQL can change the audit log, so copy it elsewhere if you need proof against them.

The audit log does not have:

- new or changed questions and dashboards, unless the dashboard is public or in another site, or the question is used there for a card or the list of a filter
- new events, and changed ones that no visitor can see
- cancelled queries. The history shows that a query was cancelled, and the server log says by whom

Old entries of both are deleted. You can set [how long they are kept](configuration.md#history-and-audit-log).

The address of a dashboard contains the values of its filters. Plotgres does not log addresses with their values, but browsers keep them, and your reverse proxy probably logs them. See [Daily use](daily-use.md#filters-of-a-dashboard).

## What Plotgres does

- Passwords of users are stored as Argon2id hashes. They need at least 12 characters.
- Sessions end after 7 days without use, and 30 days after signing in. The database holds only a hash of each session token, and of each link to choose a password.
- A sign-in through a provider needs a signed response that belongs to this browser and this sign-in. An email connects someone to an account only if the provider verified it and you listed its domain, and only once for each account.
- SAML responses are accepted only for a request that Plotgres made in the same browser, once and within 10 minutes. The signature must cover what is read, and unusual documents are refused. [ADR 20](adr/0020-saml.md) has the list.
- Guessing passwords gets slower after several failed attempts, for each address and for each account. No account is ever locked. An attacker with very many addresses can still keep the sign-in busy. The limits are in [Development](development.md#users-and-sessions).
- The first administrator needs a one-time token from the log.
- Requests from other sites are refused, and the browser may load files only from the host of Plotgres.
- Responses are compressed, except those that can contain a new secret, such as an access token or a link, because their size would reveal something about it. If your reverse proxy compresses too, turn that off for `/api/`. [ADR 31](adr/0031-many-questions-and-small-servers.md) has the reasons.
- HTTPS stays on. If [`PLOTGRES_PUBLIC_URL`](configuration.md#the-public-address) starts with `https://`, browsers are told to open this host only with HTTPS for a year. That includes [other applications on it](#other-applications-on-the-same-host).
- Messages to Slack go only to Slack's own hosts, over TLS with a checked certificate and without following redirects. Values in them cannot mention anyone or create links. Everyone in the channel can read them, with or without an account in Plotgres.
- Messages to Microsoft Teams and webhooks go only to the addresses that administrators enter, over TLS with a checked certificate and without following redirects. They follow the same [rules for addresses](configuration.md#allowed-hosts) as connections, and what the name leads to is checked at each request. An error shows only the status of the receiver's response, never its content, so an address cannot be used to read something inside your network. Messages to webhooks are [signed](webhooks.md#check-the-signature).
- The [AI SQL assistant](#what-the-ai-sql-assistant-sends) sends requests only to the address that an administrator or whoever runs Plotgres chose, without following redirects. An address that an administrator enters needs HTTPS and follows the allowed hosts. If a request fails, people see the status and the kind of error, such as `not_found_error`, and nothing else of the response.
- An import from [Metabase or Redash](import.md) is only for administrators. It follows the [allowed hosts](configuration.md#allowed-hosts) and no redirects, only reads from the other tool, and never stores the key. What it imports is private at first, and a new connection has no password and is only for administrators.
- The container runs as an unprivileged user, has no shell, and works with a read-only file system.

## Update from version 0.1.0

**[Make a backup](installation.md#back-up) first.** The update changes the tables of Plotgres, and version 0.1.0 no longer starts with them. To go back, you have to [restore the backup](installation.md#restore-a-backup), and lose what people made after the update. No new setting is required.

Some connections can stop working. Look for these before you update:

| Connection | What happens | What to do |
|---|---|---|
| TLS mode `require` or `disable`, and the server or the connection pooler asks for the password in clear text, as with LDAP, PAM or `auth_type = plain` of PgBouncer | It fails | Use `verify-full`, or `verify-ca` with the certificate of your own authority. [Why](#protect-the-password-in-transit) |
| On the server that has the data of Plotgres, or one that does not let the role see which server it is (`pg_control_system()`), with a role that may run `lo_export`, or that has `CREATEROLE` on PostgreSQL 14 or 15 | It is refused, and no setting allows it | [Create a role that can only read](#a-read-only-role-for-your-data) |

More people can see or send data after the update, so decide about these too:

- The Explore level now lets editors read data. Before, they saw only the names of tables and columns. Now they can [build questions without SQL](daily-use.md#visual-query-builder), and so read every table that the role of the connection can read. If that is too much for some of them, choose the View level instead, also where Explore is the default access level.
- Results can be stored. Editors can put the questions that they can change on a [schedule](daily-use.md#schedules), and the results are then in Plotgres's database, encrypted. To forbid this, choose [**Do not store results**](#stored-results) in the connection after the update.
- Everyone who can open a question can make an [alert](#what-alerts-send-out) on it, including viewers. Nothing is sent until you set up email, Slack, Microsoft Teams or a webhook.

After the update:

- Reload the tabs in which Plotgres is open, including on screens that always show a dashboard. Until then they run the old app, which still shows results. If someone saves a question in such a tab, the question loses all chart settings that are new in this version.
- **Allow a user that can control the database server** is on for every connection that you had before, so that it keeps working, apart from those in the table. Everyone with the SQL level on it can then do [what its role can do on that server](#roles-that-control-the-server), such as running programs. Turn it off in each connection, and press **Test connection**. If Plotgres then refuses the role, create a better one. For new connections it is off.
- A query or an export now stops when the person loses the access or [their session ends](#when-access-ends).
- One person can run about half as many queries at once as the connection allows. Their other queries wait for up to 5 minutes, and appear in the history once they run. If someone needs more, for example for a script, raise the maximum number of connections.
- The oldest queries in the history can be deleted earlier, because their SQL now has [a size limit](configuration.md#history-and-audit-log).
- With an `https://` address, browsers use [only HTTPS](configuration.md#the-public-address) for that host name from then on.
- In the [HTTP API](api.md), a card of a dashboard now takes the values of [filters](api.md#filters), and refuses `values`. Saving connections to more than 20 new hosts in a minute is refused too.

If you replace several instances one by one, the old ones do not know these rules yet. A connection that is created on an old one has **Allow a user that can control the database server** turned off.

## Check what you install

Every version after 0.1.0 is signed on GitHub by the workflow that built it. With the [GitHub CLI](https://cli.github.com), you can check that an image was built from the code of its version in this repository. Replace `1.2.3`, twice:

```sh
gh attestation verify oci://ghcr.io/sealos/plotgres:1.2.3 --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v1.2.3
```

This covers both architectures. The command fails if the image was not signed. For the Helm chart, download the package first:

```sh
helm pull oci://ghcr.io/sealos/charts/plotgres --version 1.2.3
gh attestation verify plotgres-1.2.3.tgz --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v1.2.3
```

For [the program without Docker](installation.md#without-docker), from version 0.3.0 on:

```sh
gh attestation verify plotgres_linux_amd64.tar.gz --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v1.2.3
```

A tag such as `latest` moves. To run exactly what you checked, use the digest that the command prints.

## Report a vulnerability

Please do not open a public issue. Use the [private form on GitHub](https://github.com/Sealos/plotgres/security/advisories/new).
