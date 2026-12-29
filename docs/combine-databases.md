# Combine databases

<!--
title: Query several PostgreSQL databases in one question
description: Use tables of several PostgreSQL databases in one query with postgres_fdw: the SQL for it, what it means for access, and how to keep it fast.
-->

One question can use tables of several PostgreSQL databases. PostgreSQL does the work with its extension [`postgres_fdw`](https://www.postgresql.org/docs/current/postgres-fdw.html): the tables of another database appear as foreign tables next to those of a connection. You write and build questions with them as with any other table. The [demo](https://sealos.github.io/plotgres/demo/) has a dashboard with such questions.

Plotgres only reads your databases, so it does not set this up itself. It writes the SQL, an administrator of each database runs it, and Plotgres then checks what works.

## What it means for access

Decide this first:

- **Whoever may use the connection can read the added tables too**, whatever access they have to the other database in Plotgres. Someone with no access to the connection "Payroll" reads its tables if you add them to "Shop" and they may use "Shop". This is also true for dashboards, reports and public links.
- **The other database sees one user for everyone.** If it has row-level security, that user counts, never the person who asks. The setting [`plotgres.user`](security.md#tell-the-database-who-runs-a-query) does not cross to the other server.
- **People with the level SQL can see the host, the port and the database** of the other server, because PostgreSQL shows the options of foreign servers to every role. They cannot see the password, unless their role has `USAGE` on the foreign server. The SQL of Plotgres does not grant it.

So add only the tables that everybody on the connection may see. If only some people may, make another connection with another role, and add the tables for that role.

## Set it up

You need to be an administrator of Plotgres, and somebody who can create a user on the other server, and an extension, a user, a server and a schema in the database of the connection.

1. Open the connection and choose **Other databases**.
2. Choose another connection, or **Another PostgreSQL server** and enter it. Of a connection, only the host, the port and the database go into the SQL.
3. Check the **Host**. The database server of this connection uses it, not Plotgres. `localhost` is then that server itself, and names inside Docker or Kubernetes may not work. It does not use the [SSH tunnel](security.md#ssh-tunnels) of a connection either: if Plotgres reaches the other database only through one, the two database servers need another way to each other. The SQL sets up no client certificate, so the other server has to accept the new user with a password.
4. Choose the tables and a name for the new schema. A table of which the other connection may read only some columns is not offered, because the SQL grants whole tables. Add a view with the other columns left out. Then press **Write the SQL**.
5. Part 1 runs on the other server. It makes a user that may read these tables. Put a new password in the place of `<password>`, in single quotes. PostgreSQL refuses the SQL as long as the placeholder is there.
6. Part 2 runs in the database of the connection, with the same password. If a statement fails, all of it is taken back.
7. Press **Check the new tables**. It reads one row of up to 50 of them, and says what is missing and what to do.

Both servers can have different versions, from PostgreSQL 14 on. Commands with a password can end up in the log of a server and in the history of `psql`.

Each setup has a code of its own, such as `k3f9x2ab`. It is part of the name of the user on the other server, unless you enter another name. So you can add more tables of the same database later, as a second setup with another schema and another foreign server.

### Undo it

**How to undo it** has SQL for both sides. **Keep it when you set this up.** The first part stops, and changes nothing, if a view still uses the tables, or if you have added a user mapping for somebody else since. Drop those yourself first, and do not use `CASCADE`: `DROP USER MAPPING FOR … SERVER …;`

Everything that a setup makes has a comment with its code, and the undo looks for that. If a name belongs to something else, because the setup failed or somebody else made it, the undo stops and changes nothing. If you have lost the SQL, enter the same names and tables again, with the code in **More names**. `\des+` in `psql` shows it for the foreign server, and `\du+` for the user on the other server, which is all there is if part 2 failed.

### What the new user can do

The user on the other server gets `SELECT` on the tables, and nothing else from the SQL of Plotgres. But whoever has its password also has what every user has there, which PostgreSQL calls `PUBLIC`. Up to PostgreSQL 14, that includes creating tables in the schema `public`. They can also turn off the read-only mode and the time limits, which are only defaults of the user. Queries through the foreign tables cannot do that. So treat the password like that of any other user. To close the schema: `REVOKE CREATE ON SCHEMA public FROM PUBLIC;`

### Who owns the tables

The new schema and its tables belong to a role of their own, as which nobody can sign in. Its name ends in `_owner`. PostgreSQL uses the user mapping of the owner, and not that of whoever is asking, for `ANALYZE` and for views. With this role, no administrator needs a user mapping, and nobody keeps the password for that. The administrator who ran part 2 becomes a member of it. Everybody who is a member, and every superuser, can read the password of the other database. Up to PostgreSQL 15, so can everybody with `CREATEROLE`, because they can make themselves a member.

So **never run part 2 as the user of the connection**. It would become a member, and everybody who may write SQL on the connection could read the password.

### Encryption

With `verify-full`, the server of the connection checks the certificate of the other one. It needs a file with the authorities that it trusts, in `sslrootcert`. This file is **on the database server of the connection**, and the system user that runs PostgreSQL has to be able to read it. The certificate that you entered for a connection in Plotgres is not used here. From PostgreSQL 16 on, `system` stands for the authorities of the operating system. Providers of managed databases say in their documentation which file to use.

### What the SQL sets

| Setting | Why |
|---|---|
| `default_transaction_read_only` for the user on the other server | Up to PostgreSQL 18, a read-only query here does not make its part on the other server read-only. Without it, a function in a view there could change something |
| `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` for that user | The other server ends a query by itself if nobody can tell it to stop, for example when the network breaks |
| `CONNECTION LIMIT` for that user | Twice as many as the connection may run queries at once |
| `connect_timeout` and `tcp_user_timeout` | A machine that cannot be reached is given up. PostgreSQL 14 and 15 use the first while connecting, and later versions the second. They do not help against [every server that does not answer](#servers-that-do-not-answer) |
| `keepalives_idle`, `keepalives_interval` and `keepalives_count` | A broken network is noticed |
| `keep_connections` off | Nothing stays open on the other server after a query. Connecting again takes a few milliseconds each time |
| `use_remote_estimate` | PostgreSQL asks the other server how many rows it will find, and so chooses better joins |
| `fetch_size` 1,000 | Fewer trips for many rows |
| `updatable` and `truncatable` off | Nobody can change the tables from here |

There are user mappings for the user of the connection and for [the owner of the tables](#who-owns-the-tables), never for `PUBLIC` or an administrator.

Each script sets its own `search_path`, because others can have put functions, operators or types with the names of those of PostgreSQL into the schema `public`. Do not leave that line out. The extension comes into the schema `pg_catalog`, where nobody else can change it. If your provider does not allow that, create it before: the SQL then uses it as it is. Do not set `password_required` to false: people could then connect as the system user of the database server.

### If the import fails

Part 1 has already made the user on the other server then, with its password. If you change anything in the form, the next SQL has another code and makes another user. So **run part 2 of the undo first**, before you write new SQL.

- **A type does not exist.** Create the same type, such as an enum, in the database of the connection first, or leave out the table.
- **A collation does not exist.** Write `OPTIONS (import_collate 'false')` at the end of `IMPORT FOREIGN SCHEMA`. Comparing and sorting texts can then differ between the two servers.
- **Permission denied for a schema.** A type of the tables is in a schema of this database that not everybody may use. The import runs as [the owner of the tables](#who-owns-the-tables), so add `GRANT USAGE ON SCHEMA … TO …_owner;` before `SET LOCAL ROLE`.
- **Permission denied for something else.** `CREATE EXTENSION` needs a superuser, or a role to which your provider allows it. For the rest, a role is enough that has `CREATEROLE`, `CREATE` on the database and `USAGE` on the foreign data wrapper `postgres_fdw`, and that inherits the rights of its roles, which is so unless it was made with `NOINHERIT`.

## Use it

- The schema browser shows for a foreign table which table of which server it is. Only administrators see the address.
- Foreign tables have no foreign keys. In a question without SQL, **Add a table** suggests tables that **could belong together**, by the names and types of their columns, such as `customer_id` and `id` of `customers`. Check the two columns: equal names do not always mean the same.
- PostgreSQL does not know which columns of a foreign table are unique. So Plotgres warns that rows can be repeated, also where they are not.

### Keep it fast

- Filters and joins with built-in types, operators and functions run on the other server. So do joins of two tables of the same foreign server. A filter with a function of your own runs here, after all rows have arrived. If both servers have the same version of an extension, such as `citext`, name it in the option `extensions` of the server.
- A join of a local with a foreign table runs here. It is fast if few rows are needed from the other side, and if the column there has an index.
- [**Explain**](daily-use.md#query-plans) shows the SQL for the other server as **Remote SQL**, and warns if a step reads all of a large table from there.
- `ANALYZE` counts the rows of the foreign tables, which nothing else does. The schema browser shows no numbers before. **Check** has the statement for your tables. An administrator runs it in the database of the connection, and again when the numbers have changed much. Before PostgreSQL 16 it reads each table as a whole. Without `use_remote_estimate`, PostgreSQL also needs it to choose good joins.
- For what is asked often, a [materialized view](#views) of the foreign table is faster than any setting.

### Views

A view reads foreign tables with the user mapping of **its own owner**, and so does a materialized view when it is refreshed. If an administrator makes one, it fails with `user mapping not found`. So make it as [the owner of the foreign tables](#who-owns-the-tables). Part 2 has its name, and `\dE support.*` in `psql` shows it:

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

- Do not leave out the line with `search_path`. The owner of the tables can read the password of the other database, and a function that somebody else put into the schema `public` could do so in its name. Write the schema before your own tables and functions.
- An administrator can refresh it with `REFRESH MATERIALIZED VIEW`. PostgreSQL then acts as the owner of the view.
- If the view also reads tables of this database, grant the owner `USAGE` on their schema and `SELECT` on them. The undo takes that back, if whoever runs it may: a superuser, or who granted it.
- Whoever may read the view needs no user mapping. From PostgreSQL 15 on, a view with `security_invoker = true` uses that of whoever is asking.
- Drop these views before you undo the setup. It stops as long as the owner has any.

### If the other table changes

The columns of a foreign table are a copy from the day of the import. A new column does not appear, and a column that was renamed or removed makes questions fail. Drop the foreign table, import it again and grant `SELECT` on it, as at the end of part 2: in one transaction, after `SET LOCAL search_path = pg_catalog, pg_temp` and `SET LOCAL ROLE` with [the owner of the tables](#who-owns-the-tables). Importing also needs a user mapping.

## If something fails

A failed question says what is wrong with the other database, and administrators also get the message of PostgreSQL. **Other databases** has a check for each foreign server, also for those that you set up without Plotgres.

- **Cancelling** a query and its time limit end it on both servers. On PostgreSQL 14 and 15 that has to wait while the server is still connecting, for at most `connect_timeout` for each address.
- If the network between the servers breaks in the middle of a query, this server may need up to about two minutes until it gives up. Plotgres itself waits at most about 20 seconds longer than the time limit. The other server ends its part at its own `statement_timeout`.

### Servers that do not answer

What ends a query depends on how the other server is gone:

- **The machine or the network is gone.** `connect_timeout` or `tcp_user_timeout` ends the query after 10 to 15 seconds, or up to about two minutes if it had begun.
- **The machine is there, but its PostgreSQL does not answer**, for example because it hangs or its disk does. The network still works then, so none of these settings notices it. On PostgreSQL 14 and 15, `connect_timeout` ends an attempt to connect. **From PostgreSQL 16 on, only the time limit of the connection in Plotgres ends the query.** If the server falls silent in the middle of a query, Plotgres gives up at most about 20 seconds after the time limit. The database server of the connection takes about 30 seconds, and PostgreSQL 14 keeps its part until the other server goes on or stops.

Until then, each query holds one of those that the connection may run at once. With `use_remote_estimate`, that begins when PostgreSQL plans the query. **Scheduled questions can hold up others in this way:**

- Schedules, alerts, reports and public links together have half of the queries of a connection. If scheduled questions wait for a silent server, the others of the connection wait too, also those that read only local tables. People who run a question themselves have the other half, unless the connection allows only one query at once.
- Each instance of Plotgres works on four schedules at the same time, for all connections together. Four that wait for a silent server hold up the schedules of every connection.

This ends when the time limit ends the queries, and begins again at their next time. To keep it small:

- Make a second connection to the same database only for questions with foreign tables, with a user of its own and a short time limit, such as 30 seconds. The SQL of Plotgres is then for that one.
- Give questions with foreign tables different times, and not every few minutes.
- While the other server is broken, pause their schedules under **Activity**.

## The data of Plotgres

A foreign table can lead to the database where Plotgres keeps its own data, with the hashes of passwords. Plotgres refuses a connection whose role can read such a table, if it recognises it:

- in a schema called `plotgres` on any server
- in the schema of this Plotgres, if the foreign server has the same host, port and database as `PLOTGRES_DATABASE_URL`, or if it leads back to its own database server, and that is also the one of Plotgres
- by columns that only a Plotgres has, whatever the schema is called

**Test connection** only warns where it can also be something else: another table in the database of Plotgres, a schema with the same name elsewhere, a server that may lead to this database, such as one with the option `service`, or a table with columns that other programs can have too, such as public links. Another name for the same host, or a view on the other server, cannot be recognised from here. So never give the user on the other server access to the data of a Plotgres.
