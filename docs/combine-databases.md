# Combine databases

One question can use tables of several PostgreSQL databases. PostgreSQL does the work with its extension [`postgres_fdw`](https://www.postgresql.org/docs/current/postgres-fdw.html): the tables of another database appear as foreign tables next to those of a connection. You write and build questions with them as with any other table.

Plotgres only reads your databases, so it does not set this up itself. It writes the SQL, an administrator of each database runs it, and Plotgres then checks what works.

## What it means for access

Decide this first:

- **Whoever may use the connection can read the added tables too**, whatever access they have to the other database in Plotgres. Someone with no access to the connection "Payroll" reads its tables if you add them to "Shop" and they may use "Shop". This is also true for dashboards, reports and public links.
- **The other database sees one user for everyone.** If it has row-level security, that user counts, never the person who asks. The setting [`plotgres.user`](security.md#tell-the-database-who-runs-a-query) does not cross to the other server.
- **People with the level SQL can see the host, the port and the database** of the other server, because PostgreSQL shows the options of foreign servers to every role. They cannot see the password, unless their role has `USAGE` on the foreign server. The SQL of Plotgres does not grant it.

So add only the tables that everybody on the connection may see. If only some people may, make another connection with another role, and add the tables for that role.

## Set it up

You need to be an administrator of Plotgres, and somebody who can create a user on the other server and an extension, a server and a schema in the database of the connection.

1. Open the connection and choose **Other databases**.
2. Choose another connection, or **Another PostgreSQL server** and enter it. Of a connection, only the host, the port and the database go into the SQL.
3. Check the **Host**. The database server of this connection uses it, not Plotgres. `localhost` is then that server itself, and names inside of Docker or Kubernetes may not work.
4. Choose the tables and a name for the new schema. A table of which the other connection may read only some columns is not offered, because the SQL grants whole tables. Add a view with the other columns left out. Then press **Write the SQL**.
5. Part 1 runs on the other server. It makes a user that can only read these tables. Put a new password in the place of `<password>`, in single quotes. PostgreSQL refuses the SQL as long as the placeholder is there.
6. Part 2 runs in the database of the connection, with the same password. If a statement fails, all of it is taken back.
7. Press **Check the new tables**. It reads one row of up to 50 of them, and says what is missing and what to do.

Both servers can have different versions, from PostgreSQL 14 on. Commands with a password can end up in the log of a server and in the history of `psql`.

**How to undo it** has SQL for both sides. The first part stops, and changes nothing, if a view still uses the tables. Copy it when you set this up, or fill in the same names again later.

### Encryption

With `verify-full`, the server of the connection checks the certificate of the other one. It needs a file with the authorities that it trusts, in `sslrootcert`. This file is **on the database server of the connection**, and the system user that runs PostgreSQL has to be able to read it. The certificate that you entered for a connection in Plotgres is not used here. From PostgreSQL 16 on, `system` stands for the authorities of the operating system. Providers of managed databases say in their documentation which file to use.

### What the SQL sets

| Setting | Why |
|---|---|
| `default_transaction_read_only` for the user on the other server | Up to PostgreSQL 18, a read-only query here does not make its part on the other server read-only. Without it, a function in a view there could change something |
| `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` for that user | The other server ends a query by itself if nobody can tell it to stop, for example when the network breaks |
| `CONNECTION LIMIT` for that user | Twice as many as the connection may run queries at once |
| `connect_timeout` and `tcp_user_timeout` | A server that does not answer is given up. PostgreSQL 14 and 15 use the first while connecting, and later versions the second |
| `keepalives_idle`, `keepalives_interval` and `keepalives_count` | A broken network is noticed |
| `keep_connections` off | Nothing stays open on the other server after a query. Connecting again takes a few milliseconds each time |
| `use_remote_estimate` | PostgreSQL asks the other server how many rows it will find, and so chooses better joins |
| `fetch_size` 1,000 | Fewer trips for many rows |
| `updatable` and `truncatable` off | Nobody can change the tables from here |

The user mapping is only for the user of the connection, never for `PUBLIC`. The administrator who imports the tables gets one too, which the SQL removes again. Do not set `password_required` to false: people could then connect as the system user of the database server.

### If the import fails

- **A type does not exist.** Create the same type, such as an enum, in the database of the connection first, or leave out the table.
- **A collation does not exist.** Write `OPTIONS (import_collate 'false')` at the end of `IMPORT FOREIGN SCHEMA`. Comparing and sorting texts can then differ between the two servers.
- **Permission denied.** `CREATE EXTENSION` needs a superuser, or a role to which your provider allows it. For the rest, a role is enough that has `CREATE` on the database and `USAGE` on the foreign data wrapper `postgres_fdw`.

## Use it

- The schema browser shows for a foreign table which table of which server it is. Only administrators see the address.
- Foreign tables have no foreign keys. In a question without SQL, **Add a table** suggests tables that **could belong together**, by the names and types of their columns, such as `customer_id` and `id` of `customers`. Check the two columns: equal names do not always mean the same.
- PostgreSQL does not know which columns of a foreign table are unique. So Plotgres warns that rows can be repeated, also where they are not.

### Keep it fast

- Filters and joins with built-in types, operators and functions run on the other server. So do joins of two tables of the same foreign server. A filter with a function of your own runs here, after all rows have arrived. If both servers have the same version of an extension, such as `citext`, name it in the option `extensions` of the server.
- A join of a local with a foreign table runs here. It is fast if few rows are needed from the other side, and if the column there has an index.
- [**Explain**](daily-use.md#query-plans) shows the SQL for the other server as **Remote SQL**, and warns if a step reads all of a large table from there.
- Without `use_remote_estimate`, run `ANALYZE` on the foreign tables regularly. The one who runs it needs a user mapping. Before PostgreSQL 16 it reads each table as a whole. It also gives the schema browser the numbers of rows.
- For what is asked often, a materialized view of the foreign table is faster than any setting.

### If the other table changes

The columns of a foreign table are a copy from the day of the import. A new column does not appear, and a column that was renamed or removed makes questions fail. Drop the foreign table, import it again and grant `SELECT` on it, as at the end of part 2.

## If something fails

A failed question says what is wrong with the other database, and administrators also get the message of PostgreSQL. **Other databases** has a check for each foreign server, also for those that you set up without Plotgres.

- **Cancelling** a query and its time limit end it on both servers. On PostgreSQL 14 and 15 that has to wait while the server is still connecting, for at most `connect_timeout` for each address.
- If the network between the servers breaks in the middle of a query, this server may need up to about two minutes until it gives up. Plotgres itself waits at most about 20 seconds longer than the time limit. The other server ends its part at its own `statement_timeout`.

## The data of Plotgres

A foreign table can lead to the database where Plotgres keeps its own data, with the hashes of passwords. Plotgres refuses a connection whose role can read such a table, if it recognises it:

- in a schema called `plotgres` on any server
- in the schema of this Plotgres, if the foreign server has the same host, port and database as `DATABASE_URL`
- by columns that only a Plotgres has, whatever the schema is called

If a foreign server leads to the same database in another way, or to a schema with the same name, **Test connection** only warns. Another name for the same host, or a view on the other server, cannot be recognised from here. So never give the user on the other server access to the data of a Plotgres.
