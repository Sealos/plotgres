# Security

<!--
title: Security: read-only roles, encryption and access
description: How to connect a PostgreSQL database safely: a role that can only read, row-level security, the encryption key, sign-in and the audit log.
-->

This page is for people who run Plotgres. It says what you have to do yourself, and what Plotgres does.

## What Plotgres protects, and what it does not

Plotgres stands between people and your databases. These are the borders that it guards:

| Between | Plotgres makes sure that |
|---|---|
| Someone without an account and Plotgres | they see nothing but the sign-in, and guessing passwords is slow. With a [public link](#public-links), if you allow them, they see that dashboard and nothing else, [in another site](#signed-embedding) only what that site signed for them, and with an [access token](#access-tokens) what it is for. With the secret of an [address for events](#addresses-for-events), they add events to one folder and see nothing |
| Another website and the browser of your people | it cannot act in their name |
| A person and a connection | they do only what their role and [access level](getting-started.md#roles-and-access-levels) allow. It is checked again for every request, and while a query runs |
| Plotgres and your databases | queries run in read-only transactions with limits, and the role cannot read the data of Plotgres itself |
| A copy of Plotgres's database and your databases | the passwords and keys in it are encrypted |

Plotgres is a young project, without an external security audit so far. So keep the borders in PostgreSQL too: a [role that can only read](#a-read-only-role-for-your-data) and [backups](installation.md#back-up) limit what a mistake of Plotgres can cost. [How mature it is](who-it-is-for.md#how-mature-it-is) has more.

It does not protect against these. Plan for them:

- **Administrators of Plotgres.** They can use every connection, read every query in the history, see what is in the personal folders of others, see [as somebody else](#see-plotgres-as-somebody-else) the rows that row-level security shows to that person, and connect to every host that [you allow](configuration.md#allowed-hosts).
- **Whoever controls the server of Plotgres, or has both its database and the key.** They can read the passwords and keys of your databases.
- **People with the level SQL, against each other.** Everyone who writes SQL on a connection uses the same database role. They can see the queries of the others on this connection while they run, with the values in them, in `pg_stat_activity`. They can also stop them with `pg_cancel_backend` and `pg_terminate_backend`. For people who must not see each other's work, make separate connections with separate roles.
- **People with the level SQL, where you use [row-level security](#tell-the-database-who-runs-a-query).** They can pretend to be someone else, unless you let the database [check who asks](#let-the-database-check-it). Also then, a question that somebody wrote can pass the rows of whoever opens it on to its author.
- **What the role may do in PostgreSQL.** Plotgres does not judge SQL by its text. If the role may do harm, someone with the level SQL can do it.
- **Heavy queries.** The limits of a connection bound them, but a few heavy ones can still slow down a small server. SQL can ignore a request to stop. Plotgres then ends its process in PostgreSQL, up to about 20 seconds later, and gives its place to nobody before, unless it cannot end it within a minute. For that it needs one more connection for a moment, so give the role [a limit](#a-read-only-role-for-your-data) above that of the connection. If the address of a connection leads to several servers, such as read replicas, Plotgres may look on another one and not find the process.
- **What someone has already seen.** A result that is on a screen, or in an exported file, stays there when you take the access away.

## The encryption key

You give Plotgres the passwords of your databases. It has to read them back to connect, so it cannot store them as hashes. It encrypts them with the key in `PLOTGRES_ENCRYPTION_KEY`. The key is never written to the database, so a copy of the database alone does not reveal the passwords.

Create a key:

```sh
openssl rand -base64 32
```

**Make a backup of the key, and keep it apart from the backups of the database.** Someone who has both can read the passwords. Someone who has only one cannot.

- The key also protects what [connects Slack](configuration.md#slack) and the key for the [AI SQL assistant](configuration.md#ai-sql-assistant), if an administrator entered them in Plotgres, and the [keys of other sites](embedding.md).
- It also protects the addresses for [Microsoft Teams](configuration.md#microsoft-teams) and [webhooks](configuration.md#webhooks), and their signing secrets.
- It also protects the [second factors](#two-factor-authentication-2fa) of people. If you replace it, keep the old one as a previous key until everyone has signed in with a code from the app again. Without it, they need a recovery code or a reset.
- It also protects the keys with which a database [checks who runs a query](#let-the-database-check-it).
- If you lose the key, you have to enter the password, the client key and the SSH key of every connection again, write the SQL again for each database that checks who runs a query, which its owner then has to run, connect Slack again, enter those addresses again, and make new keys for other sites. People with a second factor need a recovery code or a reset. Everything else survives.
- Do not commit the key to a Git repository, also not to a private one.
- To replace the key, follow [these steps](#replace-the-key).

[ADR 6](adr/0006-credential-encryption.md) describes the encryption.

### Replace the key

On Kubernetes, the guides for [the chart](kubernetes.md#replace-the-encryption-key) and [Terraform](terraform.md#replace-the-encryption-key) have the commands for steps 2 and 5.

1. Run [the query below](#what-still-needs-the-old-key). Each `key_id` names a key. If there are several, an earlier replacement was not finished. To see which one is in use, save a connection that has a password, and run the query again: the row with this connection is the key in use, and the others are older.
2. Set the new key, and move the old one to `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`, which you have to [add as a setting](configuration.md#add-or-change-a-setting). Plotgres can then read what either of them encrypted.
3. Bring everything over to the new key:

   | What | How |
   |---|---|
   | Passwords, client keys and SSH keys of connections, and the keys with which a database [checks who runs a query](#let-the-database-check-it) | Open each connection and save it. The database needs no new SQL |
   | Slack, and the addresses for Microsoft Teams and webhooks, if they were entered in Plotgres | Save Slack under **Settings**. For each address, choose **Change** and **Save** |
   | The key for the AI SQL assistant, if it was entered in Plotgres | Save it under **Settings** |
   | [Second factors](#two-factor-authentication-2fa) | Each person signs in with a code from the app. Nobody can do it for them, and a recovery code does not count |
   | [Lookup tables](daily-use.md#lookup-tables-csv) | Nothing: the server does it when it starts with the new key. If several servers run, those that have only the old key cannot read the lists until they are replaced too, and say so. **Do not paste anything again because of that** |
   | [Keys of other sites](embedding.md) | They stay with the old key, so [replace them](embedding.md#stop-it): make a new one, give it to the site, and delete the old one |

4. **Run the query again, until only the new key is left.** That is the row with the connections that you just saved. [Some second factors](#second-factors-that-stay-with-the-old-key) may stay with an older key.
5. Remove `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`. Keep a copy of the old key for as long as you have backups from before, because they need it.

In step 2, **keep what is in the list already**, and add to it. An older key there can still be needed.

**Did somebody see the old key?** Then this is not enough, see [below](#if-somebody-may-have-seen-the-old-key).

#### If the old key is removed too early

If you still have the old key, add it to the list again, and everything works as before. Without it, this is lost for whatever still needed it:

| What | What happens | What to do |
|---|---|---|
| Passwords, client keys and SSH keys of connections | Plotgres cannot connect, so questions, schedules and alerts there fail | Enter them again |
| The key with which a database [checks who runs a query](#let-the-database-check-it) | Queries on this connection fail | Write the SQL again, let the owner of the database run it, and save |
| Slack, and the addresses and signing secrets for Microsoft Teams and webhooks | Alerts and reports do not arrive there | Enter them again |
| The key for the AI SQL assistant | The help says that an administrator has to enter it again | Enter it again |
| Second factors | Codes from the app do not work, also for administrators | Use a recovery code and set it up again, or have it reset |
| Keys of other sites | Dashboards there show **This dashboard is not available** | Make new keys, and give them to the sites |
| Lookup tables | Questions that use them fail | Replace each list by pasting it again. A private one only its owner can |
| Values in the history of alerts | They are missing | Nothing brings them back |

#### Second factors that stay with the old key

The query names people until they enter a code from the app, for example when they sign in with their password. Some never do. For everybody else, wait, or choose **Reset two-factor authentication** under **Users**. These may stay when you remove the old key:

- **Deactivated people.** If you activate one later, reset the second factor then.
- **People who sign in only through a provider.** They can go on doing so, because Plotgres does not ask them for a code there. But where it asks for their password and a code, such as for a new access token, the code from the app does not work any more. They need a recovery code or a reset.
- **Everybody, if [signing in with a password is off](sign-in.md).** If you turn it on again, for example because the provider is down, they need a recovery code or a reset.

You cannot reset your own second factor under **Users**. Enter a code from your app once, before you remove the old key. If you are the only administrator and cannot, sign in with a recovery code and set it up again, or run `plotgres password-link` [on the server](sign-in.md#if-no-administrator-can-sign-in), which removes it.

#### If somebody may have seen the old key

Whoever has the old key and a copy of the database, such as a backup, can read everything that the key protected. Encrypting it again does not change that. So replace the key as above, and also make all of this new:

- **Passwords** of the database users: change them in the databases, then enter them in the connections.
- **Client keys**: make new ones with new certificates, and let the databases refuse the old ones.
- **SSH keys**: make new ones, and remove the old public keys from the SSH servers.
- **Keys with which a database checks who runs a query**: write the SQL again, let the owner run it, and save. It takes the old key away.
- **The key for the [AI SQL assistant](configuration.md#ai-sql-assistant)**, if it was entered in Plotgres: make a new one, and revoke the old one at the provider.
- **The token or the webhook of Slack**, if it was entered in Plotgres: make a new one, and revoke the old one in Slack.
- **Addresses and signing secrets** for Microsoft Teams and webhooks, if they were entered in Plotgres: make new ones, and turn off the old ones there.
- **Second factors**: everybody sets up theirs again. Do not wait for the others, but reset theirs.
- **Keys of other sites**: [replace them](embedding.md#stop-it), and delete the old ones at once.

[Stored results](#stored-results), [lookup tables](#lookup-tables) and values in the history of alerts can be read in such a copy too. Nothing changes that afterwards.

#### What still needs the old key

Run this in the database of Plotgres. Each row is a key, with everything that it encrypts. In this command and those below it, write the name of the schema instead of `plotgres` if you [chose another](configuration.md#the-schema), in double quotes if it has capital letters, spaces or other special characters:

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

If environment variables set up Slack since then, the earlier settings are still stored: `DELETE FROM plotgres.slack_channels; DELETE FROM plotgres.slack_workspace;` removes them. The same is true for addresses: `DELETE FROM plotgres.webhooks WHERE channel = 'teams';` removes those for Teams, and `'webhook'` those for webhooks. `DELETE FROM plotgres.sql_help_settings;` removes the model for the AI SQL assistant.

What Plotgres stored of your data is not in the list. It makes [stored results](#stored-results) again. The values in the history of alerts can only be read with the key of their time. A report that was waiting to be sent at that moment can be lost.

### Stored results

The key also encrypts the results of questions [with a schedule](daily-use.md#schedules), which are in the database of Plotgres, the values in the history of [alerts](daily-use.md#alerts), and what a [report](daily-use.md#reports) found until it is sent. Besides that, Plotgres stores only what people type or paste, such as [lists](#lookup-tables).

- **Backups contain them**, encrypted. Someone who has a backup and the key can read them. To leave them out, add `--exclude-table-data='plotgres.question_result*'` to `pg_dump`. The next runs bring them back. Reports that wait for the mail server are in `plotgres.report_contents`, which the same option leaves out. **If you [chose another name for the schema](configuration.md#the-schema), write it instead of `plotgres`.** Otherwise the results stay in the backup, and `pg_dump` does not say so. A name with capital letters, spaces or other special characters needs double quotes: `--exclude-table-data='"My reports".question_result*'`.
- If the key is lost or replaced, results that cannot be read count as missing. The questions run again, so there is nothing to do.
- The access to the connection is checked each time a result is shown, and until its last row is sent. Results are deleted when the question, its defaults or the database of the connection change.
- **Tell the database who runs a query** and stored results exclude each other, because each person can get other rows.
- To have none, choose **Do not store results** in a connection, under **More rules**. This forbids schedules there, and deletes the results that are there. Alerts are still possible, but neither their history nor their messages have a value. Reports leave out the cards of the connection. Pausing a schedule is not enough: an editor can remove it and make a new one.

[ADR 14](adr/0014-stored-results.md) describes this.

<a id="pasted-lists"></a>

### Lookup tables

People can paste [lists](daily-use.md#lookup-tables-csv) from a spreadsheet, such as names and addresses of customers. Tell them what they may put there.

- **The values are encrypted** in the database of Plotgres with the encryption key, and backups contain them like that. The names of lists and columns are not encrypted. To leave the lists out of a backup, add `--exclude-table-data='plotgres.lists' --exclude-table-data='plotgres.list_columns'` to `pg_dump`. Keep `plotgres.team_list_names`, which has only names: without it, somebody who may only explore could make a list again that questions of the team use. After such a backup was restored, administrators and people with the access SQL paste the lists again, under the same names.
- **They go to your database as bound values** with each query that uses them, and are never written there. No value becomes a part of the SQL. The names of the columns do, in quotes, and without apostrophes and backslashes. If your PostgreSQL logs the parameters of statements, for example of slow ones with `log_min_duration_statement`, the values are in that log. `log_parameter_max_length = 0` prevents it.
- **They are not in the log of Plotgres, the history of queries or the audit log.** The audit log has who made, replaced, shared and deleted a list. Of a private one it does not have the name.
- **Who changes them**: the owner of a list, administrators, and everybody with the access SQL to the connection. Whoever uses a list in a question, a public link or a dashboard for another site trusts these people, because they can change what it shows. The page names such dashboards before a list is replaced, and the audit log has the change for each of them.
- **Who sees them**: everybody who may explore the connection sees the lists of the team there. A private list is only for its owner, and administrators do not see it either. Nobody learns its name by trying names. It is deleted with its connection. When somebody leaves, their private lists stay encrypted in the database, and nobody can use them: `DELETE FROM plotgres.lists WHERE is_private AND owner_id = (SELECT id FROM plotgres.users WHERE email = 'name@example.com');` removes them.
- **Whoever may open a question sees what it makes of a list**, also through a public link if it is on a shared dashboard. A question that shows a whole list shows it to all of them.

[ADR 49](adr/0049-pasted-lists.md) describes this.

### Alerts leave Plotgres

Everyone who may see a question can make an [alert](daily-use.md#alerts) on it, and send it to any address that you allow. So a value can reach people without an account, and stays in their inbox. This is no more than what the person could write in an email of their own, but it happens by itself.

- To limit where email goes, set `PLOTGRES_SMTP_ALLOWED_DOMAINS`. For Slack, an administrator chooses the channels, and for Microsoft Teams and webhooks the addresses. All are checked when an alert is saved and again when a message is sent.
- A message has a value, the condition and the name of the question only if the owner of the alert chose them.
- Each check needs the access that the owner has at that time. Without it nothing is sent, also not what was waiting.
- A value keeps the rules of the connection from which it was read, also after the question moved to another one.
- The alerts of one person send at most 200 messages a day together, and each message names that person. At most half of the workers of an instance check alerts at the same time.
- The audit log has the recipients of every alert that somebody makes or changes. Administrators see all alerts, and can pause or delete them.
- Connections that [tell the database who runs a query](#tell-the-database-who-runs-a-query) cannot have alerts.

### Reports leave Plotgres

Everyone who may open a dashboard can send it to any address that you allow, as a [report](daily-use.md#reports), with tables, pictures of charts and files of what they may see. What holds for alerts holds for them too, and this:

- Each time, a report has only the cards that its owner may see at that moment. If none is left, nothing is sent. The access is checked again before each message, and so is whether the dashboard and its questions are in the archive or private to someone else. An administrator can open a private dashboard of others, but not send it.
- Cards that are missing say so, without the names of hidden ones, errors of PostgreSQL or names of connections.
- What a report found is stored for at most 24 hours, encrypted, and deleted with its last message.
- Connections that tell the database who runs a query, or where stored results are not allowed, are never in a report.
- [Links in cells](daily-use.md#links-in-cells) lead to `http`, `https` or a dashboard. A value is only a part behind the host, or the whole address that people read. The address of a dashboard has values of the row, so recipients who forward it pass these on.
- Values are escaped for HTML and for Slack, are never Markdown in Microsoft Teams, and files are protected against formulas in spreadsheets as [exports](daily-use.md#export-as-csv) are. An email loads nothing from the web, so nobody learns who opened it. Pictures of charts are parts of the message, and show no column that is hidden in the table of the card.
- The audit log has the recipients of every report that somebody makes or changes, and every test that somebody sends to themselves. Administrators see all reports, and can pause or delete them.

To forbid reports for a connection, choose **Do not store results** there.

### Public links

With a [public link](sharing.md), everybody who has it sees a dashboard without signing in. They are off until an administrator allows them, or `PLOTGRES_PUBLIC_LINKS` does. Before you do:

- **Every editor can then make data public** that they have access to. To keep a connection out of it, turn on **Never show it in public links and other sites** in that connection.
- **You see which tables that concerns.** The dialog lists them before a link is made, and later [a globe marks them](sharing.md#see-which-tables-are-public) in the list of tables.
- **A link can be passed on**, and Plotgres cannot know by whom. Give it an end. Whoever thinks that a link got into the wrong hands revokes it.
- **Everything on the dashboard counts**: the texts, the titles, the names of the tabs that show something, the names of columns, the filters with their defaults, and what editors add later. They see a mark that it is public, and their changes are in the audit log.
- **Of a table, all columns that are not [hidden](daily-use.md#tables) can be read**, and a hidden one too if a visible link has its value in the address. A column that gets another name in the query is not hidden any more, so leave out of the question what must never be public. Of a chart, a map or a pivot table only those that it draws, but with all of their rows. A map draws the places, and what is chosen to be shown of them. Of a key figure only its number, the one that it is compared with, and whether it is the oldest or only the first of several. The number of rows and the date stay back.
- **[Events](daily-use.md#event-markers) are shown only if whoever makes the link turns them on.** The dialog names each of them. Later ones are not added, and those that are private or come from a question are never there. Their names can say more than the charts, such as the name of a customer.
- Filters are not a protection. A visitor can enter any value, unless the filter takes only those of a list. Then they have the values of that list if the link shows it, and only the default if it does not.

What Plotgres does:

- The link has 256 random bits, and the database has only a hash of it. It is not in any log, the history or the audit log, and browsers do not tell it to other sites. A proxy could still log it if you make it write down all headers.
- The list of a filter can have more than the cards show, such as the names of all customers. So visitors get no lists, unless whoever makes the link allows it. The lists then need the access of that person too. Visitors also do not learn whether a value is in a list that they do not see: a filter that takes only the values of such a list [cannot be changed](adr/0043-lists-that-a-link-does-not-show.md) with the link.
- It runs only the queries of that dashboard, with the access that its maker has at that time. It stops within a second when it is revoked or too old, when its maker is deactivated or loses the access, when the dashboard is deleted or moved to a personal folder, and when an administrator turns public links off. A question that is deleted or private disappears from it. If a question reads another one, [both have to be visible](daily-use.md#start-from-another-question).
- Answers have no SQL, no names of connections, databases or people, no identifiers and no details of errors. A link that was revoked, one that is too old and one that never existed get the same answer.
- A click on a card can only set filters that the visitor can change by hand. It never touches one that is fixed, signed or hidden. Where else a click leads is not in what visitors get. [ADR 46](adr/0046-going-deeper-with-a-click.md) has the attempts to get around it.
- Visitors get [a small part](sharing.md#limits) of what a connection allows, after everybody who is signed in.
- Only the page `/embed` can be shown in other sites, and only by those in the list. The session of someone who is signed in at the same browser is not used there.
- Search engines are asked not to list the pages. That is a request, not a protection.
- Someone who asks and does not read, or sends slowly, holds no place of your database, and memory only within a limit and for 30 seconds. With several large answers they can still make other visitors wait, but not people who are signed in. If that happens, revoke the link.
- The history has the queries of visitors, marked, with the maker of the link and the version of the question in place of the SQL. The audit log has every link that was made or revoked, and by whom.

[ADR 18](adr/0018-public-links.md) has the reasons.

<a id="dashboards-inside-of-other-sites"></a>

### Signed embedding

With [signed tokens](embedding.md), another site shows a dashboard to people who are signed in there, each with only their own rows. This is off until an administrator allows it, or `PLOTGRES_SIGNED_EMBEDDING` does. Before you do:

- **The key of the site opens the data of all its customers**, in every dashboard that other sites can show. Whoever has it can sign for anybody. Give it only to a server, and delete it if it got into the wrong hands.
- **The site decides who somebody is.** If it takes the customer from an address or a form, visitors can choose it.
- **The SQL of the questions decides what the signed value means.** Plotgres makes sure that the value reaches each query. It cannot know whether the query filters by it.
- Every editor can let other sites show a dashboard whose data they have access to. To keep a connection out of it, turn on **Never show it in public links and other sites** in that connection.

What Plotgres does:

- It accepts tokens with one algorithm, HS256, that live at most 10 minutes. They need a value for every signed filter, and an empty one is refused.
- A visitor cannot change, leave out or add to a signed value. If they try, nothing runs.
- A card on which a signed filter does not act is never shown, also if somebody changes the dashboard or the question later. If a signed filter is deleted, the dashboard is not shown at all.
- Answers in memory, queries that are shared and lists of values belong to one embed with the same signed values. Lists that could have the names of other customers are not shown.
- It stops within a second when it is turned off, when the key is deleted, when an editor stops it, and when the person who saved it loses the access. A token that was not renewed ends by itself.
- The secret of a key is encrypted, and shown once. Neither it nor a token is in a log, the history or the audit log.
- Only `/embed/signed` can be shown in other sites, and only by those in the list. Nobody's session is used there.
- The visitor learns no reason if something is refused. The server log has it.

[ADR 40](adr/0040-signed-embedding.md) has the reasons.

### Addresses for events

Editors can make [addresses to which programs send events](daily-use.md#event-markers), such as a release. Each has a secret of 260 random bits, of which the database has only a hash.

- **With the secret, someone can add events to one folder and change those that it sent.** They read nothing, and get the same answer for whatever is wrong. If you see events that nobody sent, revoke the address and let it delete what it sent.
- **It can stand at the end of the address**, for programs that cannot send a header. Plotgres never logs it. **Your reverse proxy probably logs whole addresses**, and so do some programs that send. Leave the path out of the log for `/api/incoming-events/`, or replace what comes after it. [Behind a reverse proxy](reverse-proxy.md#leave-secrets-out-of-the-log) shows how. If you cannot, let programs use the header `Authorization`, and make sure that the proxy does not log that one.
- The address stops when its person is deactivated or is no editor any more. It does not pause when somebody only stops to sign in, so deactivate people who leave.
- There are limits for each address and for each place from which requests come. For the second, Plotgres has to know [which proxies to trust](configuration.md#trusted-proxies).
- People outside see such an event only if somebody chose it, and not any more once the program changes it.

[ADR 56](adr/0056-events-from-programs.md) has the reasons.

### Access tokens

With an [access token](public-api.md), a program reads data without signing in. There are none until an administrator allows them, or `PLOTGRES_API_TOKENS` does. Before you do:

- **A token is as good as a password for the data that it opens**, and lies in files, scripts and other services. Choose a short longest time, and give each program its own token with only what it needs.
- **Everyone can then make tokens with their own access**, also viewers. You see all of them in the settings, and can revoke each.
- Programs that look for secrets in code can find tokens by their beginning, `plotgres_pat_` and `plotgres_svc_`. Those of applications that signed in begin with `plotgres_app_` and `plotgres_ref_`.

What Plotgres does:

- A token never does more than its person may at that moment, and less if it has fewer scopes. It cannot sign in, change accounts, users, tokens, settings and connections, or make public links or show a dashboard in another site. The token of an administrator does not administer anything.
- It stops within a second, also what it runs, when it is revoked or expires, when its person is deactivated or loses the access, and when an administrator turns tokens off. All tokens of a person end when their password changes or is reset, because someone else could have made one. **Ending the sessions of a person does not end their tokens**: revoke those too if someone else used the account.
- **Whoever leaves the company has to be deactivated in Plotgres**, also if you removed them at your provider. As a safety net, the tokens of people without a password in Plotgres, or with something from [a group](#groups-at-a-sign-in-provider), [pause 30 days after their last sign-in](public-api.md#when-people-leave), with what they run. You can choose fewer days. With 0 there is no such net, except for the time that you chose for groups. It does not exist for other people with a password.
- It has 260 random bits, and the database has only a hash of it. It is not in any log, the history or the audit log.
- Making one needs the password, and a code if the person has a [second factor](#two-factor-authentication-2fa). People who only sign in through a provider have none, so whoever takes over their session can make a token. You see it in the audit log.
- Pages of other sites cannot use the API, also not with a token.
- **A token cannot publish.** It cannot change a dashboard with a public link, with a report or that [another site shows](#signed-embedding), a question on it, or one with an alert, unless the report or alert is of its person and tells only them. Its own alerts tell only its person. So a program that was misled, such as an AI application, does not send your data out in this way. See [what it builds](public-api.md#what-it-builds).
- It can overwrite the shared questions and dashboards that its person can edit, and write data into texts that others read. It takes away nothing that others depend on. The log has the `token_id` of each change.
- With the scope `schedule:write`, it makes schedules and alerts that go on when the token has ended. They end with the access of their person.
- **Tokens for [files](files.md#what-the-token-may-do) are the exception.** With `files:write`, a token changes what is public. With `admin:write`, it changes connections, groups and people, and so who can see which data. Only an administrator can make that one, for the command `plotgres apply` alone, and it ends with their role. It makes no administrators, ends no accounts, and changes no settings. A person whom a file adds cannot get a password until an administrator who is signed in invites them. A file cannot have a secret in it. It names a variable that begins with `PLOTGRES_SECRET_`, or a file in one directory, so that it cannot send another secret of the server to a host of its choice.
- Service tokens are no users. They have only the access that you name, and nothing from groups.
- The history has every query with the name of the token. The audit log has every token that was made or revoked, with what it could do, and the token of everything that was done with one.

### AI applications

The [MCP server](public-api.md#the-mcp-server) lets an AI application read data and, if its token allows it, build questions and dashboards. It is off until you allow it, also if tokens are allowed.

- **What an application reads leaves your network**, unless its model runs there too. Decide who may do that with which data.
- **A model can follow instructions that somebody wrote into the data.** Plotgres tells it not to, but that is no protection. In Plotgres, it could change questions and dashboards if its token has the scope `library:write`, but publish nothing and delete nothing. The greater danger is what else the application can do with the data. [What to look out for](public-api.md#before-you-connect-an-ai-application).

People can [connect an application by signing in](public-api.md#connect-by-signing-in), once you name its host. What they allow is an access token, so all of the above holds for it. In addition:

- **The hosts are what you trust.** An application is what the document at its host says. The page shows the host, and nobody can use a name such as Claude from a host that you did not allow. Do not add a host where everybody can put files.
- Plotgres sends the answer only to an address on that host, or to a program on the computer of the person. It cannot tell which program that is, and the page says so.
- Agreeing needs a click, and the password of people who have one. Nothing happens by opening a link.
- What the application holds changes at least every hour. A code or a refresh token that comes twice ends the connection, because somebody else has it. The log has a warning then. There is one exception: a refresh token that was just replaced still works for a minute, because an answer can get lost on its way.
- Plotgres opens only `https://` addresses at the hosts of the list, only for people who are signed in, and only if the name leads to an address of the internet. These hosts need not be in `PLOTGRES_ALLOWED_HOSTS`.

[ADR 23](adr/0023-public-api.md), [ADR 27](adr/0027-building-with-tokens.md) and [ADR 34](adr/0034-sign-in-for-applications.md) have the reasons.

<a id="help-with-sql-leaves-plotgres"></a>

### What the AI SQL assistant sends

With the [AI SQL assistant](daily-use.md#ai-sql-assistant), Plotgres sends something to a language model. It is off until someone sets up a model, and an administrator allows it for a connection.

- **What is sent**: what the person writes, the SQL in their editor, and the names, types, keys and comments of the tables that the connection can read. Of an error, its code and its place. The person can read all of it before.
- **What is not sent**: rows, results, values of parameters, the values that a type or a `CHECK` lists, the text of an error, the content of lookup tables, sizes of tables, and who asks. The server takes nothing else from the page.
- **The names of lookup tables** are replaced if the SQL or the text has them as `{{list:name}}`, everywhere in both. Without that, Plotgres cannot know that a word is the name of a list, so a name that someone only mentions is sent as they typed it. The same goes for a list that is called like a table, a column or a word of SQL, and for a name directly beside other letters, as in Japanese or Chinese text without spaces.
- **Whatever somebody types can go out**: names, values in their SQL, and what they write about people. The preview shows it.
- **Names and comments of tables can tell something too**. If that must not leave your network, use a model on a server of your own, or do not allow it for that connection. A comment is cut after 300 characters. [What the role cannot read](#hide-a-table-or-a-column) is not sent.
- **What the provider does with it** is between you and the provider: how long it is kept, and whether it is used for training.
- **A comment in the database can give the model orders**, and so can a comment in SQL. Plotgres tells the model to ignore them, but that is no protection. What protects is that an answer is only text: the worst is a wrong or harmful proposal, which somebody reads, takes and runs. Then it has the rights and limits of that person and of [the role of the connection](#a-read-only-role-for-your-data), as any SQL. Links and pictures in an answer are shown as text, and characters that nobody can see are removed, unless the SQL in the editor has them already.
- **What is recorded**: who asked when, for what kind of help, and how much was sent. Never what was asked or answered, neither in the database nor in the log. The audit log has changes of the settings and of what a connection allows. SQL that somebody runs is in the history, as always.

[ADR 54](adr/0054-help-with-sql.md) has the reasons.

## A read-only role for your data

Plotgres only wants to read your data: each query runs in a read-only transaction that is rolled back. That is a second line of defence, not the first. If the role has the privileges, a query can still have effects that no rollback undoes:

- A function can reach outside of the transaction, for example to another server or to a file.
- On PostgreSQL 14 and 15, a query can leave the read-only mode. Changes to tables are still rolled back, but a sequence keeps its new value.
- A role that can run programs on the database server can do anything there. [Plotgres refuses such a role](#roles-that-control-the-server), unless you allow it.

**What the role may do in PostgreSQL is the real limit.**

So prepare a role with as few privileges as possible, before you connect the database to Plotgres. Everyone who may write SQL on the connection can read everything that this role can read. Connect to the database that you want to explore, as an administrator. The owner of the tables and schemas can run everything except the first command, which needs a superuser or a role with `CREATEROLE`. Replace the names and the password:

```sql
CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO plotgres_reader;
```

- The last line lets the role read tables that you create later. It applies only to tables created by the role that runs it. Repeat it for every role that creates tables. For more schemas, repeat the last three lines.
- If PostgreSQL warns that "no privileges were granted", the command did nothing. The owner of the object or a superuser must run it.
- Do not use `pg_read_all_data` or a superuser. They can read far more than you want to show. [Plotgres refuses or warns about](#enter-it-in-plotgres) only some of these roles.
- Do not use the role from `PLOTGRES_DATABASE_URL`. It owns the data of Plotgres.

If you want to use tables of another database too, see [Combine databases](combine-databases.md). It needs a role of its own on the other server.

### Backslashes in strings

PostgreSQL has a setting, `standard_conforming_strings`, that says whether a backslash in `'…'` is an ordinary character. It is on by default since version 9.1. **Plotgres turns it on for each of its queries**, whatever the server or the role says, because it has to know where strings end. Otherwise something that people chose could get out of a string.

This concerns you only if your database has it off, usually because of an old application. Ask it, as the role that Plotgres uses:

```sql
SHOW standard_conforming_strings;
```

In Plotgres itself, the answer is always `on`. If the answer in another program is `off`, look at the questions that have a backslash in a string. **They can find other rows, without an error**, and so an alert can fire or stay silent. For example, `LIKE '%a\nb%'` looked for a line break between a and b, and now looks for `anb`, because `LIKE` leaves out a single backslash. Write an `E` in front of such a string, which means the same everywhere:

| Before | Now |
|---|---|
| `'a\nb'`, with a line break | `E'a\nb'` |
| `'it\'s'` | `'it''s'` or `E'it\'s'` |
| `'C:\\data'` | `'C:\data'` or `E'C:\\data'` |

Views are not concerned, but functions can be: one in PL/pgSQL, or in SQL between `$$`, reads its strings when it runs. `ALTER FUNCTION … SET standard_conforming_strings = off` keeps the old meaning for one of them.

### Hide a table or a column

Privileges add up. The commands above let the role read every table, so granting less afterwards hides nothing. Take the privilege away first, then give back the columns that may be seen:

```sql
REVOKE SELECT ON customers FROM plotgres_reader;
GRANT SELECT (id, created_at) ON customers TO plotgres_reader;
```

To hide the whole table, leave out the second line. Then check a hidden column. The answer must be `false`:

```sql
SELECT has_column_privilege('plotgres_reader', 'customers', 'email', 'SELECT');
```

- New tables get the default privileges, so the role can read them at once. If a new table has secrets, revoke `SELECT` in the same transaction that creates it. Or leave out `ALTER DEFAULT PRIVILEGES`, and grant each new table yourself.
- A view shows what its owner can read. Hide the views of a hidden table too.
- `GRANT SELECT ON ALL TABLES` makes everything visible again. Do not repeat it after you hid something.

### Check what the role can do

**Plotgres does this for a connection that you saved.** Open the connection, then **Database user**. It says in words what the role may do besides reading, where each right comes from, and the SQL that takes it away. That depends on where the right is from:

| The right comes from | What helps |
|---|---|
| The role itself | Take it from the role |
| A group that the role belongs to | Take the role out of the group, or take the right from the group. Taking it from the role alone changes nothing |
| `PUBLIC` | Take it from everybody, and give it to the roles that need it before. [See below](#what-everybody-may-do) |

Plotgres never runs this SQL. Read it, and give it to whoever administers the database. The page says which role can run it. Then press **Look again**. It also works for a connection that Plotgres refuses. It reads only the system catalogs, and cannot know what a function does.

#### Plotgres looks regularly

Plotgres also looks by itself: soon after a connection was saved, and then about once a day. If the user can do more than read, administrators see it in the list of connections and at the top of the page of the connection, with the worst that it can do. The warning ends by itself once the rights are gone, after the next look or when you open **Database user**.

- **What counts** is what somebody gave to the user or to a group of it. What PostgreSQL gives to every role, such as temporary tables, does not count. If every role can change data or control the server, that counts too.
- **What only reads does not count**, such as `pg_read_all_data`. A function that runs with the rights of its owner does not count either, because Plotgres cannot know what it does. The tab lists both.
- **Hide warning** is for a user that is meant to be like that. The warning comes back when the user can do something of another kind, for example change data and not only create tables. Hiding it is in the activity log.
- If the database does not answer, the last result stays, with the time when it was found.

#### Check a role before you enter it

Use the query below. It lists what the role may do besides reading, itself or through another role. It only reads the system catalogs, so it changes nothing, even if the role can do too much. Run it as an administrator, in the same database:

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
| `table`, `sequence` | There must be none. Revoke the privilege from the role, or from `PUBLIC` if everybody has it |
| `schema`, `database`, `function` | PostgreSQL gives some of these to everybody. [See below](#what-everybody-may-do) |

Then check that the role can sign in and read. `psql` asks for the password:

```sh
psql 'postgres://plotgres_reader@db.example.com:5432/shop?sslmode=verify-full&sslrootcert=system' \
  --command 'SELECT 1 FROM orders LIMIT 1'
```

`sslrootcert=system` uses the certificate authorities of your system and needs `psql` 16 or later. With an older one, or with a private authority, give the path of a certificate file instead. **Never test with a real `DELETE` or `UPDATE`.** If the role can write after all, your data is gone.

### What everybody may do

Every role belongs to `PUBLIC`, and PostgreSQL gives `PUBLIC` some privileges by itself. You cannot take them away from one role, only from everybody. Other applications may need them, so first grant them to the roles of those applications.

| The role can | Take it away from everybody | Who must run it |
|---|---|---|
| Create tables in the schema `public`. This is so on PostgreSQL 14, and in databases that were upgraded or restored from version 14 or older | `REVOKE CREATE ON SCHEMA public FROM PUBLIC` | Owner of the schema |
| Create temporary tables, which can fill the disk | `REVOKE TEMPORARY ON DATABASE shop FROM PUBLIC` | Owner of the database |
| Connect to the other databases of the server | `REVOKE CONNECT ON DATABASE other FROM PUBLIC` | Owner of that database |
| Run functions. One that is marked `SECURITY DEFINER` has the privileges of its owner, so it can write | `REVOKE EXECUTE ON FUNCTION name(arguments) FROM PUBLIC` | Owner of the function |

A superuser can run all of them. If anyone else does, PostgreSQL may only warn that "no privileges could be revoked", and nothing changes. So run the query again afterwards. Run it again after you create functions too, because everybody may run a new function.

Some things remain that the query does not show. The role can change its own password, create large objects, and slow down the server with heavy queries. Functions of extensions such as `dblink` can reach other servers, so install such extensions only where you need them.

### Enter it in Plotgres

An administrator opens **Connections**, then **New connection**, and enters the host, the database and this role.

- **TLS mode** starts at `verify-full`, which encrypts the connection and checks the certificate and the host. If your own authority or your cloud provider's signed the certificate, paste the certificate of that authority. With `require`, the connection is encrypted, but someone could pretend to be your server. With `disable`, the data can be read on the way. [What this means for the password](#the-password-on-its-way).
- **Test connection** signs in and warns if the role is a superuser, can change data, can replicate, can read everything through `pg_read_all_data`, can see the queries of everyone through `pg_monitor` or `pg_read_all_stats`, or can reach the files or programs of the server. It does not find everything that [the query above](#check-what-the-role-can-do) finds.
- Plotgres refuses a role that could read its own data, such as the hashes of passwords:
  - in the database that holds the tables of Plotgres, every role that can read them, also through a view. This includes `pg_read_all_data`. It is the same for the tables of every other Plotgres in that database. Plotgres recognises them by their content, whatever [the name of the schema](configuration.md#the-schema).
  - in any database, every role that can read a foreign table that leads to these tables, [as far as Plotgres can know it](combine-databases.md#the-data-of-plotgres).
  - in every database of the same server, a superuser, and a role that can reach the files or programs of the server.
- **Keep your data in another database than Plotgres.** It can be on the same server. In the database of Plotgres, a function marked `SECURITY DEFINER` can show what the role cannot read itself. Plotgres cannot know what a function does, so the test only warns that there is one.
- **Default access level** starts at **None**, so that only administrators can use the connection. Give access to [a group](getting-started.md#groups) or to each person, or choose a level for everybody.
- **Limits** protect the database: the time, the rows and the size of one query, and the number of connections. One person can have about half of these connections at once, and at least one.
- The password is never shown again. If you change the host, the port, the user, the encryption or the SSH tunnel, you have to enter it again, so that an administrator who does not know it cannot send it to another server.

#### Roles that control the server

A superuser, and a role that can run programs or write files on the database server, can take over that server. In Plotgres, everyone with the level SQL on the connection could then do the same. So Plotgres refuses these roles:

- superusers
- members of `pg_execute_server_program` or `pg_write_server_files`, and roles that may run `lo_export`
- on PostgreSQL 14 and 15, roles with `CREATEROLE`, because they can make themselves a member

If you cannot use another role, turn on **Allow a user that can control the database server** for this connection, under **More rules**. The test still warns. This does not help on the server that has the data of Plotgres: there, these roles are always refused.

**The role that a managed service gives you** often has `CREATEROLE`, so Plotgres refuses it on PostgreSQL 14 and 15. Some providers stop such a role from joining `pg_execute_server_program`, but Plotgres cannot know that. Do not enter that role. Use it to [create one that can only read](#a-read-only-role-for-your-data), and enter the new one.

**SQL that is a `COPY` command is refused** for every role, before it reaches the database. This prevents accidents, and does not stop someone who wants to run it: a `DO` block that contains `COPY ... TO PROGRAM` does reach the database. Only the privileges of the role prevent that. So where you allow a user that can control the server, everyone with the level SQL can run programs there. [After an update from version 0.1.0](#update-from-version-010), this can be so for every connection that you had before.

#### The password on its way

With the TLS modes `require` and `disable`, someone in the network can pretend to be your server. Plotgres then never sends the password itself. It accepts only the methods SCRAM and MD5, which prove that Plotgres knows the password.

- **Use a long random password**, for example from `openssl rand -hex 24`. A weak one can still be guessed from such a proof, and with MD5 much faster than with SCRAM, the default since PostgreSQL 14.
- If your server or your connection pooler asks for the password in clear text, for example with LDAP, PAM or `auth_type = plain` of PgBouncer, the connection fails with an explanation. Use `verify-full`, or `verify-ca` with the certificate of your own authority.
- With `verify-ca` and without a certificate of your own, every public authority is trusted, for any host. Then someone else with a valid certificate can pretend to be your server.

#### SSH tunnels

If only another server can reach the database, open **SSH tunnel** and enter that server. Plotgres signs in there with SSH, and reaches the database through it. The host of the database is then as the SSH server knows it: `localhost` is that server itself.

Prepare the SSH server first:

1. Make a key only for Plotgres: `ssh-keygen -t ed25519 -f plotgres_tunnel`.
2. Make a user without a shell, for example with `useradd --create-home --shell /usr/sbin/nologin plotgres-tunnel`.
3. Put the public key into the `.ssh/authorized_keys` of that user, with this in front of it. Then the key is good for this database and nothing else:

   ```text
   restrict,port-forwarding,permitopen="db.internal:5432" ssh-ed25519 AAAA...
   ```

   The host has to be exactly as in the form.

Then enter the SSH host, the user and the private key in the form. If the key has a passphrase, enter it too: it is used once, and the key is stored without it, encrypted.

**Compare the key of the SSH server.** Plotgres connects only to a server with the public key that is in the form, and never accepts one by itself. **Read the key from the server** fills it in and shows its fingerprint. Whoever answers at that moment can be someone else, so compare it on the server, with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`. If the server gets another key later, every query of the connection fails and says so. Find out why before you enter the new one.

- If you change the SSH host, its port, its user or its key, you have to enter the private key and the password of the database again.
- The tunnel protects the way to the SSH server. Behind it, the TLS mode decides, and `verify-full` still checks the name of the database.
- Several queries share one tunnel. It closes with the last session of the database, after at most 5 minutes without a query. If it breaks, the queries in it fail, and the next one opens a new tunnel.
- Passwords for SSH, agents, certificates of SSH and ways over several SSH servers are not supported.
- [`PLOTGRES_ALLOWED_HOSTS`](configuration.md#allowed-hosts) has to list both hosts. Plotgres cannot see which address the name of the database has behind the tunnel, so a name counts only if the list has this name, and not because of a network.

#### Client certificates

Some databases want a certificate from whoever connects, in place of the password or in addition to it. In PostgreSQL that is `cert` or `clientcert=verify-full` in `pg_hba.conf`. Open **Client certificate** under **Encryption**, and paste the certificate and its key, both in PEM form.

- The TLS mode has to be one that encrypts. A client certificate says nothing about the server, so keep `verify-full` if you can.
- If an authority in between signed the certificate, paste that one below it.
- The key must not have a passphrase. `openssl pkey -in client.key -out client-plain.key` writes one without. Delete that file afterwards: Plotgres stores the key encrypted, and never shows it again.
- If you change the certificate, the host, the port, the user or the encryption, you have to enter the key again.
- The form shows until when the certificate is valid. After that, every query of the connection fails and says why. Plotgres does not renew it, and sends no reminder.

#### Tell the database who runs a query

With this setting, policies for row-level security can read the email of the person with `current_setting('plotgres.user', true)`. If policies are new to you, [begin with an example](guides/row-level-security.md).

**It protects saved questions and dashboards, not against people with the level SQL.** They can write `set_config('plotgres.user', ...)` into their query, and then see the rows of anyone. So give the level SQL on such a connection only to people who may see all rows that the role can read, or let the database check who asks.

**Materialized views have no policies.** They contain the rows that their owner could see when they were filled. Do not let the role read one that has rows of several people.

Plotgres refuses every role that row-level security does not apply to: superusers and roles with `BYPASSRLS` or `REPLICATION`, on any server.

##### Who runs a query that several people ask for

On a connection **without** this setting, everybody who may see a question gets the same rows. So if someone asks for one while the same query of another person runs, they get its answer, and the database runs it once. It has to be the same version of the question on the same dashboard, with the same values.

- **Each person's access is checked before**, and again every second until they have the rows. Whoever loses it, signs out or is deactivated gets none.
- **The history has an entry for each of them**, with their name.
- **PostgreSQL sees one query**, with the identifier of whoever asked first in its `application_name`.
- **Nothing is shared between people** on a connection that tells the database who runs a query, with an access token, while an administrator [sees Plotgres as someone else](#see-plotgres-as-somebody-else), for exports, and for SQL that is not saved.

##### Two connections, for row-level security and automation

A connection that tells the database who runs a query has no schedules, stored results, alerts, reports, public links or signed embedding, because nobody is there to ask for. If you need both, make two connections to the same database:

| | For people | For automation |
|---|---|---|
| Role in PostgreSQL | `plotgres_people`, with policies that read who asks | `plotgres_jobs`, another role that can only read |
| **Tell the database who runs a query** | On | Off |
| Default access | View or Explore | None. Give it only to those who may see all of its rows |
| Use it for | Questions and dashboards that show each person their own rows | Schedules, alerts, reports, public links and [signed embedding](embedding.md) |

Policies hold for the second role too, and without a name they usually give it no rows. The better way is to let it read only views with totals, and no table:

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

Do not let `plotgres_people` read these views: they pass the policies by on purpose. If the owner of the table is not exempt from its policies, because of `FORCE ROW LEVEL SECURITY`, the view gives no more than they allow.

Only if a job needs the rows themselves, for example for signed embedding, let the role read the table, and add a policy for it:

```sql
GRANT SELECT ON orders TO plotgres_jobs;
CREATE POLICY jobs_read_all ON orders FOR SELECT TO plotgres_jobs USING (true);
```

- **Whoever may use the second connection sees all that its role can read**, whatever the policies say about them. So do not give it by default, and keep its dashboards in a folder of their own.
- **An alert or a report goes out with these rows.** Check who gets it.
- **For customers**, the second connection is not what separates them: the signed filter of the embed does. [Read what to look out for](embedding.md#what-to-look-out-for).
- A question belongs to one connection. For the same numbers in both places, copy it and change its connection. A [view](daily-use.md#views-as-a-semantic-layer) keeps the definition in one place.

##### Let the database check it

With **Let the database check it**, Plotgres signs the email, and a function in the database checks the signature. Then nobody can act as someone else in the SQL that they write. It works on PostgreSQL 14 and later, without an extension, and through a pooler in transaction mode.

1. In the settings of the connection, turn on both settings and choose **Write the SQL**.
2. Let the owner of the database run it there, **as another user than the one of the connection**. It creates the schema `plotgres_identity`. The SQL has a secret key, so send it like a password. Plotgres never runs it, and shows it only once. If your server logs all statements, the key is in that log too.
3. Write the policies with the function, and change those that read `plotgres.user`:

   ```sql
   ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
   CREATE POLICY own_rows ON orders TO plotgres_reader
     USING (owner = (SELECT plotgres_identity.email()));
   ```

4. Choose **Test connection**. It says whether the database checks who runs a query, and what is still missing. Then save.

- **Keep the `SELECT` around the function.** Without it, PostgreSQL checks the signature again for every row, which is hundreds of times slower.
- **Nothing may read `plotgres.user` any more**, because everyone who writes SQL can set it. The same is true for `plotgres.signed_user`, which only `plotgres_identity.email()` checks. Plotgres refuses the connection while a policy, a view or a function in the database does, and names it. So all connections to this database that tell who runs a query have to change together.
- Without a signature the function gives null, so people who use the database in another way see no rows of such a policy. Give them a policy of their own.
- Plotgres refuses the connection if its user, or a role that this user belongs to, could get the key: by reading its table or the files of the server, by running programs there, or by seeing the statements of others, as with `pg_monitor`. It also refuses an owner of tables with row-level security. [A read-only role](#a-read-only-role-for-your-data) has none of this.
- Another connection to the same database gets a key of its own, and does not disturb the first one.
- **To replace the key**, write the SQL again, let the owner run it, and save. In between, queries on the connection fail. The new SQL takes the old key away. Do this if someone saw the SQL, and for every copy of the database that others administer, because a copy has the key too.
- **Keys that no connection here uses** are named when you test the connection: from SQL that was run but never saved, from a deleted connection, or of another Plotgres. Whoever has such a key can act as anybody. Remove those that no other Plotgres needs.
- **To remove a key** of a connection that you deleted, or on which you turned this off: `DELETE FROM plotgres_identity.keys WHERE id = '...'`. The settings of a connection show the identifier of its key, and the audit log has it when a key was added, replaced or removed. `DROP SCHEMA plotgres_identity CASCADE` removes everything, also the policies that use the function. Their tables then show no rows.

What it does not cover:

- **SQL that somebody else wrote.** A question runs as the person who opens it. Whoever wrote it can make it pass on what that person sees, for example through the list of running queries. PostgreSQL cannot tell that from an honest question, also not with a role for each person. So give the level SQL only to people whom the others can trust with their rows, and look at the SQL of a question before you open it if you are not sure.
- **Functions that catch every error.** If a function in the database has `EXCEPTION WHEN OTHERS` and the key goes in just the moment in which it runs, it can hide the refusal, and the query can succeed with a wrong number.
- **Estimates.** With `EXPLAIN`, somebody can find out whether a frequent value exists in rows that they do not see. All row-level security in PostgreSQL is like that.
- Views and functions that have the rights of the owner of a table, who is exempt from its policies. From PostgreSQL 15 on, create such views with `security_invoker`.

Schedules, alerts, reports, stored results, public links, dashboards on other sites and service tokens stay impossible on such a connection, because they have no person to name, or would show the rows of one person to others. [ADR 53](adr/0053-jobs-as-their-owner.md) compares the ways. If a report should have the same rows for everybody, make another connection to this database: with a role whose policies show just these rows, and without telling the database who asks. Personal access tokens and AI applications act as their person.

[ADR 44](adr/0044-firm-row-level-security.md) has what was tried, and the reasons.

#### Hosts

By default, administrators can point Plotgres at almost every host that it can reach, also inside your network. Only addresses that cannot be a database, such as the metadata service of a cloud, are always refused. [`PLOTGRES_ALLOWED_HOSTS`](configuration.md#all-settings) limits this.

## Users and passwords

An administrator adds users. With a [default role for a sign-in provider](sign-in.md#who-can-sign-in), people of your organization also get an account when they first sign in. Everyone else gets a link and chooses a password with it. If [email](configuration.md#email) is set up, Plotgres can send the link. Otherwise the administrator gets it and hands it over. [Getting started](getting-started.md#invite-a-colleague) shows how.

- **A link works once and for 24 hours.** Whoever has it can take the account. An administrator who hands it over sees it once, and should send it in a way that only this person can read. If someone else used it first, it does not work for the right person: then reset the password at once.
- A newer link, a deactivation, and a change of the email or the role end the link before.
- **Reset password** is for someone who forgot it. The old password stops working and all sessions of the person end at once, not only when the new link is used or arrives. Check that the request really comes from this person. Leave **Also disconnect them** on if someone else may have known the password: that person can have connected a [sign-in provider](sign-in.md) of their own. A script that sets a password [through the API](api.md#users) disconnects them too, unless it says otherwise.
- **Deactivate** a person who leaves. They are signed out at once, and what they run stops, [as described below](#when-access-ends). What they made stays, and so does their access, for when you activate them again. If their email address is given to someone else, [change the email of the old account](sign-in.md#when-an-email-address-gets-a-new-owner).
- Everyone can change their own password and end their own sessions, in their account.

**Create a second administrator, and check that they can sign in.** Without email, nobody can reset their own password. If the only administrator forgets it then, someone who can run commands on the server has to [make a link](sign-in.md#if-no-administrator-can-sign-in). Plotgres refuses to deactivate the last administrator who can sign in, or to take away their role.

People can also sign in [through Google, Microsoft or another provider](sign-in.md). Then whoever administers the provider can sign in as anyone of the domains that you listed.

<a id="a-second-factor"></a>

### Two-factor authentication (2FA)

Everyone with a password can add a code from an authenticator app on their phone, in their account under **Two-factor authentication (2FA)**. From then on, the sign-in asks for the code after the password, so a password that leaked is not enough. People who sign in through a [provider](sign-in.md) are not asked: set it up at the provider.

- **To require it from everybody with a password**, open **Settings**, or set [`PLOTGRES_REQUIRE_SECOND_FACTOR`](configuration.md#all-settings) to `true`, which nobody can then change in Plotgres. Whoever signed in with only a password is signed out. They set up an app during the next sign-in, before they see anything. An administrator who turns it on needs a second factor first.
- **Whoever knows the password of an account without a second factor can add their own.** Require it early, and look for **Set up two-factor authentication** in the activity log.
- **Recovery codes.** Setting it up shows ten codes, once. Each signs in once in place of the app. New ones come with setting up the app again.
- **Someone lost their phone and the codes.** An administrator opens them under **Users** and chooses **Reset two-factor authentication**. Check that the request really comes from this person. A new password alone does not remove it.
- **The last administrator lost both.** Run `plotgres password-link` on the server, as in [If no administrator can sign in](sign-in.md#if-no-administrator-can-sign-in). It gives a new password and removes the second factor.
- **Wrong codes.** The fifth in a row stops all codes of the app for a minute, and each one after that for twice as long, up to an hour. A recovery code still works. Each code of the app works once: if you are asked for one again right after signing in, wait for the next. If you see a failed sign-in **with the right password but no valid code** in the activity log, somebody has the password: reset it.
- **A right password without a code** is in the activity log too: **Someone entered the right password, and was asked for a code of their two-factor authentication**. It is the first step of every such sign-in. If the person did not sign in right after it, someone else can have the password.
- **What ends.** Setting it up or turning it off signs the person out in every other browser. Access tokens go on, because programs cannot enter a code. Each has its own rights and end, and the account lists them. Making one, connecting a provider or an application, and making a key for another site needs a code too.
- **The clock of the server has to be right**, to about 30 seconds. Otherwise no code works.
- Someone who shows a false sign-in page can pass on a code while it is valid. Look at the address before you enter one. A provider with passkeys protects against that.

### Groups at a sign-in provider

If you let [groups at a provider](sign-in.md#groups) decide about roles and access, whoever manages these groups decides who can read your data.

- Groups can make someone an administrator only if you allow it for that provider, with a setting of the server.
- **What a group gave lasts only as long as sign-ins confirm it.** It ends when the person signs in through that provider without the group, and also when they sign in with a password or through another provider. So nobody keeps it by going around the provider.
- **Without a new sign-in, nothing ends it.** A session goes on until it was not used for 7 days, and for 30 days at most, unless you choose a shorter time under **Settings**. Alerts, reports and public links of the person need no session, and go on without a limit. So do the dashboards that they show [in other sites](embedding.md), also to people outside. To take access away at once, deactivate the person. **End all sessions** makes them sign in again.
- The groups are read only from what the provider signed or answered about this person. If they cannot be read, the person keeps what they had, and administrators see it. By default there is no limit for that, however often they sign in there. [Choose a shorter time](sign-in.md#when-changes-apply) to set one.
- Nobody gets a higher role because a group was not confirmed. A lower role from a group stays until the provider confirms the same account again, or an administrator chooses a role.
- Plotgres stores only which of the groups in your list a person is in, and how many groups the provider named. The names of others are not stored and not logged.
- The last administrator who can sign in keeps the role, whatever the groups say. Another one counts also if they have it only from a group and left since, so [keep one by hand](sign-in.md#administrators-from-groups).

### Groups that are made in Plotgres

Administrators decide who is in [these groups](getting-started.md#groups), and only they see them. No sign-in confirms or ends them, so take people out when their work changes. A deactivated person stays in the group, without any access, and has it again when you activate them.

**An exception for one person does not limit what a group gives.** If you choose None for somebody who is in a group with SQL on this connection, they still have SQL. The page of the person says which group it is.

### See Plotgres as somebody else

An administrator can see the library, dashboards and questions as another person does: open the user, then **See as this user**. [Getting started](getting-started.md#see-what-somebody-sees) shows it. The database gets the email of that person, so [row-level security](#tell-the-database-who-runs-a-query) shows their rows.

- **It only looks.** The server refuses everything else, also what the page does not offer: changes, exports, messages, access tokens, links and signing in as somebody else. It does so for all tabs of this browser. The page also offers no printing and no pictures of charts. The browser can still print the page as it is, with the bar at the top.
- **What is private to the person is not shown**: nothing from their personal folder, and none of their private [lists](#lookup-tables) and [events](daily-use.md#event-markers). The page does not say whether there are some.
- It ends after 15 minutes, and at once if one of the two signs out in any browser, gets another role or is deactivated. A query that runs then is stopped.
- The audit log has the beginning and the end, with both names. The history of queries has the administrator, and as whom they looked.
- It is not possible as another administrator, and not with an access token or an AI application.
- **The person is not told.** If your company has rules about this, tell your people that it is possible.

**So administrators of Plotgres can read the rows of everybody.** They could before, by giving somebody else's email to a user. Choose them accordingly, and look at the audit log. [ADR 52](adr/0052-see-as-somebody-else.md) has the reasons.

### Links by email

With email, everyone can ask for a link for a forgotten password at the sign-in.

- **Whoever can read the email of a person can get their account.** This is so with every service that resets passwords by email. If a mailbox was taken over, change the email of the user in Plotgres, or deactivate the user, before you reset the password.
- Asking changes nothing. The password and the sessions stay until the link is used, and then all sessions end. The link works once and for one hour. It ends no other link, so a stranger who asks cannot keep the person out. They can only cause up to 3 messages an hour, or 10 attempts if none arrives.
- **Such a link also disconnects your [sign-in providers](sign-in.md)**, because someone who knew the old password can have connected one. If you have any, the page says so, but not which. Remove the tick at **Also disconnect my sign-in providers** to keep them. You can connect them again in your account.
- **Someone who has no password and signs in through a provider gets no link.** A password would be another way in, which the provider does not control. If they need one, an administrator makes a link for them.
- The answer is always the same, and it is sent before Plotgres looks for the account. So nobody can find out who has one, also not by measuring the time.
- **No link is stored.** A message that waits says only what it is about and to whom it goes. The link is made when the message is sent, and the database gets only its hash. So neither the database nor a backup has a link that works.
- Links start with `PLOTGRES_PUBLIC_URL`, never with an address from a request.
- While [passwords are turned off](sign-in.md#turn-off-passwords), there are no such links. A message with one that still waits is cancelled.

### When access ends

Every request checks the session, the role and the access level. A request that was already accepted, but whose data arrives late, is checked again before it does anything.

A query or an export that runs is told to stop within about a second, on every instance of Plotgres, if the person could not start it any more:

- they are deactivated, or their role or access level is too low now
- the session that started it ended: they signed out, or changed their password in another browser, or signed in again there, or an administrator ended the session or reset the password, or it [reached its limit](#what-plotgres-does)
- the connection was deleted
- they signed in again without the group at the provider that gave them the access or the role
- an administrator took them out of a group, deleted it, or changed what it gives

The same holds while Plotgres reads the tables and columns of a connection, the keys in a JSON column, or the values of a column, for someone who writes a question. Who changes their own password stays signed in at that browser, and what its tabs run goes on.

The rows that arrived before stay with the person. While Plotgres cannot reach its own database, it cannot notice a change, and queries go on until their time limit.

<a id="earlier-versions"></a>

## Other applications on the same host

Plotgres can be [below a path](reverse-proxy.md#below-a-path), with other applications on the same host. **A script of any of these applications can act as whoever is signed in to Plotgres in that browser.** It can read every result that they can see, run queries and change dashboards. For someone who signs in without a password, it can also make an access token, which goes on working later. For an administrator, that is nearly everything. Nobody notices, because to the browser and to Plotgres it looks like the page of Plotgres.

Browsers separate sites by their origin, which is the scheme, the host and the port. The path does not count. So Plotgres cannot prevent this:

- The check that refuses requests from other sites lets these through.
- The cookie of the session cannot be read by a script, but the browser sends it with the requests that the script makes.
- The storage of the browser is shared too. It has SQL that someone has not saved yet.

This is also true if the other application means no harm, but has a mistake that lets an attacker run a script in it. A wiki, a blog with comments or anything that shows files of its users is a common case.

- **Give Plotgres a host name of its own**, such as `analytics.example.com`, unless you trust everything on the host as much as Plotgres, and whoever can change it.
- Use a path for applications that belong together, for example Plotgres and the tool of your company that has it in its menu.

What is different below a path:

- **The cookies have the path**, so the browser does not send them to the other applications. A server of another application therefore never gets the session of anyone, but its pages can use it, as above.
- **Their prefix is `__Secure-` and not `__Host-`**, because browsers allow `__Host-` only for the whole host. So another host of your domain, such as `blog.example.com`, can set a cookie with the same name. It cannot read the session of anyone, but it can sign somebody in to another account, or keep them from signing in.
- **Two Plotgres on one host** below different paths have different sessions, and names of their own in the storage of the browser. A script of one can still act in the other. Do not put one below the path of the other, as with `/analytics` and `/analytics/team`: the browser then sends the session of the outer one to the inner one too.
- `Strict-Transport-Security` is about the whole host, and so also about the other applications.

## Version history

Plotgres keeps what questions and dashboards were before each change, with their SQL. Who may change one sees its [earlier versions](daily-use.md#version-history), if their present access allows it: a version on another connection needs the access there, and what was replaced in a personal folder stays with whoever owned it then and the administrators. A card in an earlier version of a dashboard needs access to its question as it is now, and to the connection that the question had then. Visitors with a public link, and those of a site that embeds a dashboard, get no versions.

If something secret was written into SQL or a description, changing it is not enough, because the version before still has it. Change the secret itself. To remove the versions, delete the question permanently and save it as a new one, or wait until they are [too old](configuration.md#all-settings).

## What everyone who signs in can see

- The names, descriptions and authors of **all dashboards**, and their tabs and the texts that were written on them, except for those in [personal folders](daily-use.md#the-library). The names of all folders of the team too. Do not write anything secret there.
- The names, descriptions and authors of **all [events](daily-use.md#event-markers)** that are not in a personal folder. Events from a question need access to the question. Without it, nothing says that there are some.
- For a card whose data they may not see, only that it exists. It shows "No access", without its title.
- The filters of a dashboard with their labels and defaults, if they act on at least one card that the person may see. Do not make a secret the default of a filter. An editor can also find out that a filter which they cannot see has a certain name, because they get an error when they use the same one.

Editors and administrators also see the names and the email addresses of everybody who has an active account, to choose who gets an [alert](daily-use.md#alerts) or a [report](daily-use.md#reports). Viewers see only their own address there. Without [email](configuration.md#email), nobody sees any, and people whose domain Plotgres may not write to are left out.

With the level View on a connection, a person also sees its name, and its saved questions with their results, and can export them. The SQL stays hidden, but the names of parameters and columns do not.

Every editor can change and delete every dashboard that is not private. With the level Explore, an editor can read everything in the tables that the role of the connection can read, except system tables, and change and delete the questions that were built. With the level SQL, they can do so with every question, and run any SQL.

[The access levels](getting-started.md#roles-and-access-levels) are explained in Getting started.

## What is recorded

Plotgres records each query: who ran it, when, the SQL and the outcome, but not the result or the values of parameters. Queries of schedules are there too, with the owner of the schedule. A stored result that is shown is not, because no query runs. Neither is the short look at one column with which the SQL editor [suggests values](daily-use.md#values-while-you-write). People who write SQL find their own queries in the editor. Administrators see those of everybody under **Activity**, and can cancel the ones that run. A query that an administrator ran while they saw Plotgres as somebody else is one of the administrator, with the name of that person beside it. A badge there marks the queries that read a [list of values](daily-use.md#lists-to-choose-from) for a filter or a parameter. People do not find those among their own.

The values of the filters of a dashboard are in the address of the page. Plotgres does not log addresses with their values, but browsers keep them, and your reverse proxy probably logs them. See [Daily use](daily-use.md#filters-of-a-dashboard).

The audit log, also under **Activity**, says who signed in or failed to, who set up or lost a second factor, who asked for a new password, who saw Plotgres [as someone else](#see-plotgres-as-somebody-else), who changed users, connections, access, groups and who is in them, schedules, alerts, reports, public links, dashboards in other sites and their keys, access tokens, addresses for events, the settings for Slack, the API and the AI SQL assistant, and the addresses for Microsoft Teams and webhooks, who started an export or deleted something, and who shared a private question or dashboard, made one private or gave it to another owner, with the time and the address. Of a changed connection it names the fields that changed, with the old and the new value only for the default access, and for whether public links, suggested values, the AI SQL assistant and a user that can control the server are allowed. It never has a password. An administrator of PostgreSQL can change it, so copy it elsewhere if you need proof against them.

These are not in the audit log: a new or changed question or dashboard, unless the dashboard is public or in another site, or the question gives a card or the list of a filter on one, a new event, or a changed one that no visitor can see, and a query that someone cancelled. The history shows that a query was cancelled, and the server log says by whom.

Old entries of both are deleted. [How long they are kept](configuration.md#history-and-audit-log) is a setting.

## What Plotgres does

- **Passwords** of users are stored as Argon2id hashes. They need at least 12 characters.
- **Sessions** end after 7 days without use, and 30 days after signing in. The database holds only a hash of each session token, and of each link to choose a password.
- **Providers** have to sign who someone is, for this browser and this sign-in. An email connects someone to an account only if the provider verified it and you listed its domain, and only once for each account.
- **SAML** answers are accepted only for a request that Plotgres made in the same browser, once and for 10 minutes. The signature must cover what is read, and unusual documents are refused. [ADR 20](adr/0020-saml.md) has the list.
- **Guessing passwords** gets slower after several failed attempts, for each address and for each account. No account is ever locked. An attacker with very many addresses can still keep sign-in busy. The limits are in [Development](development.md#users-and-sessions).
- **The first administrator** needs a one-time token from the log.
- **Requests from other sites** are refused, and the browser may load only files from the host of Plotgres.
- **Answers are compressed**, except those that can have a new secret, such as an access token or a link: their size would tell something about it. If your reverse proxy compresses too, turn that off for `/api/`. [ADR 31](adr/0031-many-questions-and-small-servers.md) has the reasons.
- **HTTPS** stays on. If [`PLOTGRES_PUBLIC_URL`](configuration.md#the-public-address) starts with `https://`, browsers are told to open this host only with HTTPS for a year. That includes [other applications on it](#other-applications-on-the-same-host).
- **Messages to Slack** go only to Slack's own hosts, over TLS with a checked certificate and without following redirects. Values in them cannot mention anyone or make links. Whoever is in the channel can read them, also without an account in Plotgres.
- **Messages to Microsoft Teams and webhooks** go only to the addresses that administrators enter, over TLS with a checked certificate and without following redirects. They follow the same [rules for addresses](configuration.md#allowed-hosts) as connections, checked at each request against what the name leads to then. An error never says what a receiver answered, only its status, so an address cannot be used to read something inside your network. Messages to webhooks are [signed](webhooks.md#check-the-signature).
- **The [AI SQL assistant](#what-the-ai-sql-assistant-sends)** goes only to the address that whoever runs Plotgres or an administrator chose, without following redirects. An address that an administrator enters needs HTTPS and follows the allowed hosts. If it fails, people see the status and the kind of error, such as `not_found_error`, and nothing else of the answer.
- **An import** from [Metabase or Redash](import.md) is only for administrators. It follows the [allowed hosts](configuration.md#allowed-hosts) and no redirects, reads and changes nothing there, and never stores the key. What it brings is private at first, and a new connection has no password and is only for administrators.
- **The container** runs as an unprivileged user, has no shell, and works with a read-only file system.

## Update from version 0.1.0

No new setting is required. **[Make a backup](installation.md#back-up) first.** The update changes the tables of Plotgres, and version 0.1.0 does not start with them any more. To go back, [restore the backup](installation.md#restore-a-backup). What people made after the update is then gone.

Some connections can stop working. Before you update, look for these:

| Connection | What happens | What to do |
|---|---|---|
| TLS mode `require` or `disable`, and the server or the connection pooler asks for the password in clear text, as with LDAP, PAM or `auth_type = plain` of PgBouncer | It fails | Use `verify-full`, or `verify-ca` with the certificate of your own authority. [Why](#the-password-on-its-way) |
| On the server that has the data of Plotgres, or one that does not let the role see which server it is (`pg_control_system()`), with a role that may run `lo_export`, or that has `CREATEROLE` on PostgreSQL 14 or 15 | It is refused, and no setting allows it | [Create a role that can only read](#a-read-only-role-for-your-data) |

Look at these before you update too, because more people can see or send data afterwards:

- **The level Explore now lets editors read data.** Before, they saw only the names of tables and columns. Now they can [build questions without SQL](daily-use.md#visual-query-builder), and so read every table that the role of the connection can read. If that is too much for some of them, choose the level View instead, also where Explore is the default access level.
- **Results can be stored.** Editors can put the questions that they may change on a [schedule](daily-use.md#schedules). The results are then in the database of Plotgres, encrypted. To forbid this, choose [**Do not store results**](#stored-results) in the connection after the update.
- **Everyone who may open a question can make an [alert](#alerts-leave-plotgres) on it**, also viewers. Nothing is sent until you set up email, Slack, Microsoft Teams or a webhook.

After the update:

- Reload the tabs in which Plotgres is open, also on a screen that always shows a dashboard. Until then they keep the old app. It goes on showing results, but whoever saves a question there loses the settings of its chart that are new.
- **Allow a user that can control the database server** is on for every connection that you had before, so that it keeps working, apart from those in the table. Everyone with the level SQL on it can then do [what its role can do on that server](#roles-that-control-the-server), such as running programs. Turn it off in each connection, and press **Test connection**. If Plotgres then refuses the role, create a better one. For new connections it is off.
- A query or an export stops when the person loses the access or [their session ends](#when-access-ends). Before, it went on until its end.
- One person can run about half as many queries at once as the connection allows. Further queries of theirs wait, for up to 5 minutes, and appear in the history once they run. If someone needs more, for example a script, raise the maximum number of connections.
- The oldest queries in the history can be deleted earlier, because their SQL has [a limit for its size](configuration.md#history-and-audit-log) now.
- With an `https://` address, browsers use [only HTTPS](configuration.md#the-public-address) for that host name from then on.
- For scripts that use the [HTTP API](api.md): a card of a dashboard now takes the values of [filters](api.md#filters), and refuses `values`. Saving connections to more than 20 new hosts in a minute is refused too.

While the instances of Plotgres are replaced one by one, the old ones do not know these rules yet. A connection that is created on an old one gets the setting above turned off.

## Check what you install

Every version after 0.1.0 is signed on GitHub by the workflow that built it. With the [GitHub CLI](https://cli.github.com), you can check that an image comes from the code of its version in this repository. Replace `1.2.3`, twice:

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
