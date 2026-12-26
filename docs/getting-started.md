# Getting started

From a new installation to a dashboard that a colleague can open. You need a [running Plotgres](installation.md) and its administrator.

## A database to ask

Plotgres reads a PostgreSQL database that you already have. For this guide you can also use a small example: a shop with invented orders.

### The example

If you installed Plotgres [with Compose](installation.md#with-a-new-postgresql), run this in the same folder. It creates a database called `shop` beside that of Plotgres, and a role that can only read it:

```sh
docker compose exec -T postgres psql -U plotgres --quiet --set ON_ERROR_STOP=1 <<'END'
CREATE DATABASE shop;
\connect shop
CREATE TABLE products (
  id int PRIMARY KEY, name text NOT NULL, category text NOT NULL, price numeric(8, 2) NOT NULL
);
CREATE TABLE orders (
  id int PRIMARY KEY, product_id int NOT NULL REFERENCES products,
  country text NOT NULL, quantity int NOT NULL, ordered_at timestamptz NOT NULL
);
INSERT INTO products VALUES
  (1, 'House blend', 'Coffee', 9.50), (2, 'Green tea', 'Tea', 7.20), (3, 'Dark roast', 'Coffee', 11.00),
  (4, 'Two mugs', 'Accessories', 24.00), (5, 'Black tea', 'Tea', 6.80), (6, 'Hand grinder', 'Accessories', 48.00);
INSERT INTO orders
SELECT n, 1 + floor(6 * power(n * 7 % 101 / 101.0, 1.5 - n / 25000.0)), (ARRAY['Italy', 'France', 'Spain', 'Germany', 'Austria'])[1 + n * 5 % 13 % 8 % 5], 1 + n * 3 % 7 % 4,
  timestamptz '2025-01-01 08:00+00' + interval '540 days' * (power(n / 20000.0, 0.8) + 0.012 * sin(n / 800.0))
FROM generate_series(1, 20000) AS n;
ANALYZE;

CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
END
```

The password `change-me` is acceptable here only because nobody else can reach this PostgreSQL and its data is invented. [Remove the example](#remove-the-example) when you are done.

### Your own database

Create a role that can only read, as in [A read-only role](security.md#a-read-only-role-for-your-data). Do not use a superuser or the role of your application: what the role may do in PostgreSQL is the real limit.

If PostgreSQL runs on the same machine as Plotgres, `localhost` does not work, because it is the container itself. [A database on the same machine](configuration.md#a-database-on-the-same-machine) says what to do with Docker Desktop, with Docker on Linux and with OrbStack.

## Connect it

The start page lists the **First steps**: connect a database, ask a question, and put it on a dashboard. Each is ticked off once it is done, and the list goes away after the last one. Hide it if you do not need it.

Open **Connections**, then **New connection**. For the example, enter:

| Field | Value |
|---|---|
| Name | `Shop` |
| Host | `postgres` |
| Port | `5432` |
| Database | `shop` |
| User | `plotgres_reader` |
| Password | `change-me` |
| TLS mode | Not encrypted (disable) |

If you have the whole address of a database, such as `postgres://user:password@host:5432/database`, paste it into **Address**. It fills in the other fields. The password goes only into the field for the password, and Plotgres does not keep the address itself.

What few connections need is folded away: **SSH tunnel**, **CA certificate**, **Client certificate**, **More rules** and **Limits**.

For your own database, keep the TLS mode `verify-full` if you can. If your own authority or your cloud provider's signed the certificate of the server, paste the certificate of that authority into **CA certificate**. Use `disable` only on a network that you trust. The example is on the private network of Docker.

Leave **Default access level** at **None**. Then only administrators can use the connection, until you give access to someone.

Press **Test connection**. Plotgres signs in and looks at what the role may do.

![The form for a connection in Plotgres. The host, the database and the user are filled in, and a green box at the end says that the connection works.](images/connection.webp)

- **The connection does not work**: the message says why, and what usually helps. For `localhost`, see [a database on the same machine](configuration.md#a-database-on-the-same-machine).
- **The connection works**, and nothing else: go on with **Save connection**.
- **This database user can do more than read**: you can save it, but a role that can only read is safer. The test finds the usual dangers, not all of them. [This query](security.md#check-what-the-role-can-do) shows more.
- If Plotgres refuses the role because it can read the data of Plotgres itself or the files of that server, or because it can control the database server, use another role.

After you save it, the list of connections says what its default access means, and whether it was tested. **Ask a question** starts one on it, and **Give people access** opens its settings for that.

## Ask a first question

A question is a saved query, with a table or a chart. This one is written in SQL. **New question** beside the connection [builds one without SQL](daily-use.md#questions-without-sql). Press **Write SQL** beside the connection. On the left you see the tables. Enter:

```sql
SELECT date_trunc('month', ordered_at)::date AS month, count(*) AS orders
FROM orders
WHERE ordered_at >= {{since}}
GROUP BY month
ORDER BY month
```

`{{since}}` is a parameter: a value that people can change without changing the SQL. Say what it is:

1. Press **Parameters** below the editor.
2. Write `Since` as the label, choose the type **Date**, and set the default to 1 July 2025 (`2025-07-01`).
3. Press **Done**.

Now press **Run**, or Ctrl+Enter (⌘+Enter on a Mac). The table has 12 rows. Open **Chart**: Plotgres suggests a line, because the result has a column with dates. You can choose another type, another axis and other values.

![A question in Plotgres. The tables of the database are on the left, the SQL with the parameter is above, and a line chart of orders per month is below.](images/question-light.webp)

Press **Save** and name it `Orders per month`. **Show it as** decides what a dashboard shows. Choose the chart.

## Make a dashboard

1. On the page of the question, press **Add to dashboard**. Choose **New dashboard** and name it `Sales`.
2. **Open the dashboard**, and press **Edit**. **Add question** adds others, also several at once.
3. Drag the card by its title, and change its size at the corner. **Add text** adds a card with an explanation.
4. Press **Save**.

A dashboard runs its questions again each time somebody opens it, except those that have [a schedule](daily-use.md#schedules). **Edit**, then **Name and refresh**, lets it refresh by itself while somebody looks at it. To change the start for all cards at once, [add a filter](daily-use.md#filters-of-a-dashboard).

This is the same dashboard with three more questions:

![A dashboard in Plotgres with four cards: orders per month as a line, revenue by category as stacked bars, revenue by country on a map, and the latest orders as a table.](images/dashboard-light.webp)

## Invite a colleague

Each person gets a link to choose a password. Plotgres sends it if you set up [email](configuration.md#email). Otherwise you give it to them yourself. People can also [sign in through a provider](sign-in.md), such as Google.

1. Open **Users**, then **Add user**. Enter the name and the email, and choose a role.
2. With email, Plotgres sends the link. Without it, or if you do not want that, Plotgres shows the link once. Copy it, and send it in a way that only this person can read: whoever has it can use it.
3. With the link, the person chooses a password. It works once and for 24 hours. If it is lost, open the user and press **Make a new link**.

A link that you copy starts with the address in your browser. If that is `http://localhost:8080`, it works only on your own machine. Put Plotgres [behind a reverse proxy](reverse-proxy.md) before you invite others.

The person is signed in then, after their second factor if the server asks for one. An administrator can use every connection at once. Anyone else sees no data yet, because the default access level of the connection is **None**. Choose another level under **What they can use** when you add the user, or later on the page of the user under **Access**. **Share** on a dashboard also says who does not see its data, and lets you give them access there:

![The access of a user in Plotgres. For each connection, the page shows the level that applies and lets an administrator choose another one.](images/access.webp)

### Roles and access levels

The role says what someone may do in Plotgres. The access level says what they may do with one connection. The lower of the two decides.

| Role | Can |
|---|---|
| Viewer | open dashboards and questions, and make [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) |
| Editor | also create and change dashboards, and questions where the level allows it, and put these questions on a [schedule](daily-use.md#schedules) |
| Administrator | do everything, on every connection, and manage connections and users |

| Level | Allows |
|---|---|
| None | nothing. On a dashboard, a card of this connection says "No access" |
| View | open and run saved questions, enter values for their parameters, export the result, and make alerts and reports. The SQL stays hidden |
| Explore | for editors, also see the tables and columns, and build questions without SQL. They see the SQL of those questions |
| SQL | for editors, also write and run their own SQL, and save, change and delete questions |

- A viewer never gets more than View, whatever the level says.
- If several people need the same, [make a group](#groups).
- Whoever has the level SQL can read everything that the role of the connection can read. Give that role only what these people may see.
- Everyone who can sign in sees the names, descriptions and texts of all dashboards. See [what everyone may see](security.md#what-everyone-who-signs-in-can-see).

### Groups

A group gives everyone in it access to connections, so that you choose it once and not for each person.

1. Open **Users**, then **Groups**, and make a group.
2. Press **Add people**, and choose who is in it.
3. Under **Access to connections**, choose a connection and a level.

- **The highest level counts**: that of any group, or what the person has without one. A group never takes access away, and an exception for a person does not take away what a group gives, also not None. To take it from somebody, take them out of the group.
- **To give data only to a group**, set the default access of the connection to **None**.
- Everything applies at once. If you take somebody out, what they run with this access stops.
- A group gives no role. Viewers never get more than View from it.
- The page of a user, under **Access**, says for each connection which group gives the access. The page of a connection has all its groups and the people in them.

[Groups at a sign-in provider](sign-in.md#groups) are in the same list. There, the provider decides who is in them.

[Folders](daily-use.md#the-library) are for order and restrict nothing. For data that only some may see, make a connection of its own, with [a role](security.md#a-read-only-role-for-your-data) that can read only that, and give it to a group.

### See what somebody sees

Somebody says that a dashboard is empty? As an administrator, you can look at it as they do:

1. Open **Users**, then the user, and press **See as this user**.
2. Look at the library, the dashboards and the questions. You see what this person sees, with their access and, with [row-level security](security.md#tell-the-database-who-runs-a-query), their rows. The bar at the top says as whom you look.
3. Press **Stop looking** in the bar. It also ends by itself after 15 minutes.

You can only look, and what is private to the person is not shown. The audit log says that you did it. [What it does exactly](security.md#see-plotgres-as-somebody-else).

Then **create a second administrator**. If the only one forgets the password, [nobody can set a new one](security.md#users-and-passwords).

## Remove the example

First delete it in Plotgres: the dashboard and the questions, then the same in the **Archive** of the library with **Delete for good**, and then the connection. A connection that still has questions cannot be deleted. Then run this in the folder of `compose.yaml`. It deletes the example database:

```sh
docker compose exec -T postgres psql -U plotgres --set ON_ERROR_STOP=1 \
  --command 'DROP DATABASE shop WITH (FORCE)' --command 'DROP ROLE plotgres_reader'
```

## Next

- [Daily use](daily-use.md): shortcuts, questions without SQL, charts, filters, folders, schedules, alerts, reports and exports.
- [Move from Metabase or Redash](import.md): what is imported, and what is different here.
- [Combine databases](combine-databases.md): tables of several databases in one question.
- [Security](security.md): the role for your data, users and the encryption key.
- [Back up](installation.md#back-up) before you update.
