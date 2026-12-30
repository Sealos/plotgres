# Combine databases

<!--
title: Query several PostgreSQL databases in one question
description: Join tables from several PostgreSQL databases in one query with postgres_fdw: how to set it up, who can see the tables, and how to keep it fast.
-->

You can join tables from several PostgreSQL databases in one question. This uses the PostgreSQL extension [`postgres_fdw`](https://www.postgresql.org/docs/current/postgres-fdw.html), which shows the tables of another database as foreign tables in the database of your connection. You query them like any other table. The [demo](https://plotgres.com/demo/) has a dashboard with such questions.

Plotgres only reads your databases, so it can't create the foreign tables itself. It writes the SQL for an administrator of each database to run, and then checks that the tables can be read.

## What it means for access

Add only tables that everyone on the connection may see:

- If you add tables from "Payroll" to "Shop", anyone who can use "Shop" can read them, even without access to "Payroll" in Plotgres. The same goes for dashboards, reports and public links.
- Everyone's queries reach the other database as the same user. Row-level security there applies to that user, whoever runs the question. The setting [`plotgres.user`](security.md#tell-the-database-who-runs-a-query) isn't passed on to the other server.
- People with the access level SQL can see the host, port and database name of the other server, because PostgreSQL shows the options of foreign servers to every role. They can't see the password unless their role has `USAGE` on the foreign server, which the SQL from Plotgres doesn't grant.

If only some people may see the tables, create a separate connection with its own role, and add the tables for that role.

## Set it up

You need to be an administrator in Plotgres. You also need someone who can create a user on the other server, and someone who can create an extension, a role, a foreign server and a schema in the database of the connection.

1. Open the connection and go to **Other databases**.
2. Under **Other database**, choose one of your connections, or **Another PostgreSQL server** to enter the details yourself. Plotgres copies only the host, port and database name of a connection into the SQL, never its user or password.
3. Check the **Host**. It has to be reachable from the database server of this connection, which may see a different network than Plotgres does:
   - `localhost` means that database server itself, and names from Docker or Kubernetes may not resolve there.
   - [SSH tunnels](security.md#ssh-tunnels) of a connection aren't used. If Plotgres reaches the other database only through a tunnel, the two database servers need another route to each other.
   - The SQL doesn't set up a client certificate, so the other server has to accept the new user with a password.
4. Choose the tables and a name for the new schema, then press **Write the SQL**. Tables where the other connection can read only some of the columns aren't offered, because the SQL grants access to whole tables. Create a view with the permitted columns instead.
5. In part 1, replace `<password>` with a new password in single quotes, then run the script in the other database. It creates a user that can read the chosen tables. PostgreSQL rejects the script while the placeholder is still there.
6. In part 2, put the same password in both places, then run the script in the database of the connection. Don't run it [as the user of the connection](#who-owns-the-tables). If a statement fails, the whole script is rolled back.
7. Press **Check the new tables**. Plotgres reads one row from each table, up to 50 of them, and tells you what is missing and how to fix it.

You run both scripts with the password in them, so it can end up in the server logs and in your `psql` history.

The two servers can run different versions of PostgreSQL, as long as both are 14 or later.

Each setup gets its own code, such as `k3f9x2ab`, which becomes part of the user name on the other server unless you enter a name yourself. To add more tables from the same database later, do a second setup with a different schema and foreign server.

### Undo it

**How to undo it** contains two scripts that remove the setup. Save them when you set this up. Run **Undo 1** in the database of the connection, then **Undo 2** in the other database.

Undo 1 stops without changing anything if a view still uses the tables, or if you have since added a user mapping for someone else. Drop those yourself first, without `CASCADE`. For a user mapping, that is `DROP USER MAPPING FOR … SERVER …;`

Everything a setup creates has a comment with its code, and the undo scripts check it. If a name belongs to something else, for example because the setup failed or someone else had already used the name, they stop and change nothing.

If you've lost the SQL, enter the same names and tables again, and put the code into **Code of an earlier setup** under **More names**. In `psql`, `\des+` shows the code for the foreign server, and `\du+` for the user on the other server. If part 2 failed, that user is the only thing that exists.

### What the new user can do

The SQL gives the user on the other server `SELECT` on the chosen tables and nothing more. Like every user there, it also has the privileges granted to `PUBLIC`. Up to PostgreSQL 14, and in databases upgraded from there, these include creating tables in the schema `public`. To prevent that, run `REVOKE CREATE ON SCHEMA public FROM PUBLIC;`

Protect the password like any other database password. Someone who signs in with it directly can turn off the read-only mode and the time limits, because these are only defaults of the user. Queries through the foreign tables can't do that.

### Who owns the tables

**Never run part 2 as the user of the connection.** Anyone who can write SQL on the connection could then read the password of the other database.

The new schema and its tables belong to a separate role that can't sign in. Its name ends in `_owner`. PostgreSQL uses the owner's user mapping for `ANALYZE` and for views, whoever runs them, so your administrators don't need user mappings of their own.

The administrator who runs part 2 becomes a member of this role. All its members can read the password of the other database, and so can superusers. Up to PostgreSQL 15, so can any role with `CREATEROLE`, because it can make itself a member.

### Encryption

With `verify-full`, the database server of the connection checks the certificate of the other server. For that it needs a file with the certificate authorities it trusts, which you enter as **Certificate file** and which ends up in the option `sslrootcert`. The file has to be on the database server of the connection, readable by the system user that runs PostgreSQL. A certificate that you entered for a connection in Plotgres isn't used here.

From PostgreSQL 16 on, you can enter `system` to use the certificate authorities of the operating system. Providers of managed databases document which file to use.

### What the SQL sets

| Setting | Why |
|---|---|
| `default_transaction_read_only` for the user on the other server | Up to PostgreSQL 18, the part of a read-only query that runs on the other server isn't read-only. Without this setting, a function in a view on that server could change data |
| `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` for that user | The other server ends a query on its own if the request to cancel it doesn't arrive, for example when the network breaks |
| `CONNECTION LIMIT` for that user | Twice the number of queries that the connection may run at once |
| `connect_timeout` and `tcp_user_timeout` | Give up on a machine that can't be reached. While connecting, PostgreSQL 14 and 15 use `connect_timeout`, and later versions use `tcp_user_timeout`. They don't cover [every server that does not answer](#servers-that-do-not-answer) |
| `keepalives_idle`, `keepalives_interval` and `keepalives_count` | Detect a broken network |
| `keep_connections` off | No connections stay open on the other server after a query. Reconnecting takes a few milliseconds each time |
| `use_remote_estimate` | PostgreSQL asks the other server how many rows to expect, and so plans better joins |
| `fetch_size` 1,000 | Fewer round trips for large results |
| `updatable` and `truncatable` off | The tables can't be changed from here |

There are user mappings for the user of the connection and for [the owner of the tables](#who-owns-the-tables), never for `PUBLIC` or an administrator.

If you edit the SQL:

- Keep the line that sets `search_path`. Without it, functions, operators or types that someone else created in the schema `public` could be used in place of PostgreSQL's own.
- Don't set `password_required` to false. People could then connect as the system user of the database server.

The extension is installed into the schema `pg_catalog`, where other users can't tamper with it. If your provider doesn't allow that, create the extension yourself beforehand, and the SQL uses it as it is.

### If the import fails

If part 2 fails, the user from part 1 still exists on the other server. Changing anything in the form gives the next SQL a new code and another user, so run **Undo 2** in the other database before you press **Write the SQL** again.

| Error | What to do |
|---|---|
| A type does not exist | Create the same type, such as an enum, in the database of the connection first, or leave out the table |
| A collation does not exist | Add `OPTIONS (import_collate 'false')` at the end of `IMPORT FOREIGN SCHEMA`. Text may then compare and sort differently on the two servers |
| Permission denied for a schema | The tables use a type from a schema of this database that isn't open to everyone. The import runs as [the owner of the tables](#who-owns-the-tables), so add `GRANT USAGE ON SCHEMA … TO …_owner;` before `SET LOCAL ROLE` |
| Permission denied for something else | Run part 2 as a role with the privileges below |

`CREATE EXTENSION` needs a superuser, or a role that your provider allows to run it. For the rest of part 2, a role needs `CREATEROLE`, `CREATE` on the database and `USAGE` on the foreign data wrapper `postgres_fdw`. It also has to inherit the privileges of its roles, which is the default unless it was created with `NOINHERIT`.

## Use it

The schema browser shows which server and table a foreign table comes from. Only administrators see the address of the server.

Foreign tables have no foreign keys. In the visual query builder, **Add a table** suggests tables under **Could belong together** instead, based on the names and types of their columns, such as `customer_id` and `customers.id`. Check the suggested columns, because matching names don't always mean the same thing.

PostgreSQL also doesn't know which columns of a foreign table are unique, so Plotgres warns about repeated rows in a join even where there are none.

### Keep it fast

- Filters that use built-in types, operators and functions run on the other server. So do joins with such conditions between two tables of the same foreign server. A filter with your own function runs in the database of the connection, after all rows have been transferred. If both servers have the same version of an extension such as `citext`, name it in the option `extensions` of the foreign server.
- A join between a local and a foreign table runs in the database of the connection. It is fast if it needs few rows from the other side and the column there has an index.
- [**Explain**](daily-use.md#query-plans) shows the query that is sent to the other server as **Remote SQL**, and warns if a step reads all of a large table from there.
- Have an administrator run `ANALYZE` on the foreign tables in the database of the connection, and again when the number of rows has changed a lot. PostgreSQL doesn't do this by itself, and the schema browser shows no row counts until then. The check under **Other databases** gives you the statement. Before PostgreSQL 16, `ANALYZE` reads each table in full. If you turn off `use_remote_estimate`, PostgreSQL also needs these statistics to plan good joins.
- For data that you query often, a [materialized view](#views) of the foreign table is faster than any setting.

### Views

A view reads foreign tables with the user mapping of its owner, and so does a materialized view when it is refreshed. If it belongs to an administrator, you get `user mapping not found` when you query the view, or when you create or refresh the materialized view. Create it as [the owner of the foreign tables](#who-owns-the-tables) instead. The name of that role is in part 2, or you can look it up with `\dE support.*` in `psql`:

```sql
BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
SET LOCAL ROLE plotgres_support_server_k3f9x2ab_owner;
CREATE MATERIALIZED VIEW support.tickets_by_day AS
  SELECT date_trunc('day', created_at) AS day, count(*) AS tickets
  FROM support.tickets GROUP BY 1;
GRANT SELECT ON support.tickets_by_day TO reporting;
COMMIT;
```

- Keep the line with `search_path`, and schema-qualify your own tables and functions. Otherwise, a function that someone else put into `public` could run with the privileges of the owner, which can read the password of the other database.
- An administrator can refresh the view with `REFRESH MATERIALIZED VIEW`. PostgreSQL does this as the owner of the view.
- If the view also reads tables of this database, grant the owner `USAGE` on their schema and `SELECT` on the tables. The undo revokes these grants if it is run by a superuser or by whoever granted them.
- People who read the view don't need a user mapping. The exception, from PostgreSQL 15 on, is a view with `security_invoker = true`, which uses the mapping of whoever runs the query.
- Drop these views before you undo the setup. The undo stops while the owner still has any.

### If the other table changes

The import copies the column definitions of a table once. New columns don't appear by themselves, and questions fail if a column they use was renamed or removed.

To update a table, drop the foreign table, import it again and grant `SELECT` on it, as at the end of part 2. Do this in one transaction that starts with `SET LOCAL search_path = pg_catalog, pg_temp` and `SET LOCAL ROLE`, followed by the name of [the owner of the tables](#who-owns-the-tables), because importing needs a user mapping.

## If something fails

A failed question says what is wrong with the other database, and administrators also see the original message from PostgreSQL. Under **Other databases**, you can check each foreign server, including those you set up without Plotgres.

Cancelling a query or reaching its time limit ends it on both servers. On PostgreSQL 14 and 15, this has to wait while the server is still connecting, for at most `connect_timeout` per address.

If the network between the servers breaks during a query, the database server of the connection can take up to about two minutes to give up. Plotgres itself waits at most about 20 seconds longer than the time limit. The other server ends its part at its own `statement_timeout`.

### Servers that do not answer

If the machine or the network is gone, `connect_timeout` or `tcp_user_timeout` ends the query after 10 to 15 seconds, or after up to about two minutes if it was already running.

If the machine is up but PostgreSQL doesn't answer, for example because the process or the disk hangs, these settings don't help, since the network connection is still alive. On PostgreSQL 14 and 15, `connect_timeout` still ends an attempt to connect. From PostgreSQL 16 on, only the time limit of the connection in Plotgres ends the query.

If the server stops answering in the middle of a query, Plotgres gives up at most about 20 seconds after the time limit. The database server of the connection can take about 30 seconds longer than the time limit to give up. If it runs PostgreSQL 14, it keeps its part of the query open until the other server responds again or shuts down.

Until then, each waiting query counts towards the limit of queries that the connection may run at once. With `use_remote_estimate`, a query can already get stuck while PostgreSQL plans it. Scheduled questions can hold up others this way:

- Schedules, alerts, reports and public links share half of the queries that a connection may run at once. If scheduled questions fill that half while they wait for a server that doesn't answer, everything else in it waits too, even questions that read only local tables. The other half stays free for people who run a question themselves, unless the connection allows only one query at once.
- Each instance of Plotgres runs up to four schedules at a time, across all connections. If all four wait for a server that doesn't answer, the schedules of every connection are held up.

The queue clears when the queries reach their time limit, and fills up again the next time they are due. To limit the effect:

- Use a second connection to the same database only for questions with foreign tables, with its own user and a short time limit, such as 30 seconds. Set up the foreign tables for that connection.
- Schedule questions with foreign tables at different times, and not every few minutes.
- While the other server is down, pause their schedules under **Activity**.

<a id="the-data-of-plotgres"></a>

## Protect Plotgres's own data

Never give the user on the other server access to the data of a Plotgres installation, which includes password hashes. Plotgres refuses a connection if its role can read a foreign table that Plotgres recognizes as its own data. That is the case if:

- the table is in a schema called `plotgres`, on any server
- the table is in the schema of this installation, and the foreign server has the same host, port and database as `PLOTGRES_DATABASE_URL`, or points back to its own database server and Plotgres stores its data there
- the table has columns that only Plotgres uses, whatever its schema is called

**Test connection** shows a warning instead of refusing if the table could also be something else, such as:

- another table in the database where Plotgres stores its data
- a schema with the same name on another server
- a foreign server that may lead to that database, such as one with the option `service`
- a table with columns that other programs can have too, such as one for public links

Plotgres can't recognize another host name for the same server, or a view on the other server that shows the data of Plotgres.
