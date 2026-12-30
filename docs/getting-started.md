# Getting started

<!--
title: Getting started: a PostgreSQL dashboard from SQL
description: Connect a PostgreSQL database, write your first query, turn it into a chart, put it on a dashboard and invite a colleague, step by step.
-->

This guide takes you from a new installation to a dashboard that a colleague can open. You need a [running Plotgres](installation.md) and an administrator account.

## A database to ask

Plotgres reads a PostgreSQL database that you already have. If you'd rather try it with sample data first, use the example: a small shop with made-up orders.

### The example

If you installed Plotgres [with Compose](installation.md#with-a-new-postgresql), run this in the same folder. It downloads and runs [a short SQL file](https://github.com/Sealos/plotgres/blob/master/docs/examples/shop.sql), which creates a database called `shop` next to the one Plotgres uses, and a role that can only read it:

```sh
curl --fail --silent --show-error --location --output plotgres-example.sql \
  https://raw.githubusercontent.com/Sealos/plotgres/master/docs/examples/shop.sql &&
  docker compose exec -T postgres psql -U plotgres --quiet --set ON_ERROR_STOP=1 < plotgres-example.sql
```

If the command prints nothing, it worked, and you can [connect the database](#connect-it).

Without Compose, download the file and replace the password `change-me` in it. Then run it with `psql` on a test server, as a role that can create databases and roles.

The file stops without changing anything if a database `shop` or a role `plotgres_reader` already exists. If they are left over from an earlier try, [remove the example](#remove-the-example) and start again. If they are your own, use other names in the file.

Keep the password `change-me` only with Compose, where PostgreSQL can't be reached from outside Docker's private network and the data is made up. [Remove the example](#remove-the-example) when you're done.

### Your own database

Create [a read-only role](security.md#a-read-only-role-for-your-data) for Plotgres. Don't use a superuser or your application's own role: people who can write SQL in Plotgres can do whatever the role can do in PostgreSQL.

If PostgreSQL runs on the same machine as Plotgres, `localhost` won't work, because inside the container it means the container itself. See [A database on the same machine](configuration.md#a-database-on-the-same-machine) for Docker Desktop, Docker on Linux and OrbStack.

## Connect it

The start page has a checklist, **First steps**, that covers the same steps as this guide and ticks them off as you go. It disappears after the last one, or when you close it.

Open **Connections**, then **New connection**. For the example with Compose, enter the values below. If you ran the file on another server, use its host, port and TLS mode, and the password you chose.

| Field | Value |
|---|---|
| Name | `Shop` |
| Host | `postgres` |
| Port | `5432` |
| Database | `shop` |
| User | `plotgres_reader` |
| Password | `change-me` |
| TLS mode | Not encrypted (disable) |

If you have a connection string such as `postgres://user:password@host:5432/database`, paste it into **Address** to fill in the other fields. Plotgres doesn't store the string itself, and the password ends up only in the password field.

For your own database, keep the TLS mode `verify-full` if you can. If the server's certificate comes from a private CA, such as your company's or your cloud provider's, paste the CA's certificate into **CA certificate**. Use `disable` only on a network that you trust, such as the private Docker network of the example.

Leave **Default access level** at **None**, so that only administrators can use the connection until you give access to someone else. The other settings are in collapsed sections, and most connections don't need them: **SSH tunnel**, **CA certificate**, **Client certificate**, **More rules** and **Limits**.

Press **Test connection**. Plotgres signs in and checks what the role may do.

![The form for a connection in Plotgres. The host, the database and the user are filled in, and a green box at the end says that the connection works.](images/connection.webp)

- **The connection works**, without a warning below it: press **Save connection**.
- **The connection does not work**: the message gives the reason and what usually helps. If the host is `localhost`, see [A database on the same machine](configuration.md#a-database-on-the-same-machine).
- **This database user can do more than read**: you can still save the connection, but a read-only role is safer. The test finds the usual dangers, but not all of them. After you save the connection, its **Database user** tab shows more, and Plotgres [keeps checking](security.md#check-what-the-role-can-do).

Plotgres refuses a role that can control the database server or read Plotgres's own data. On the server that stores this data, it also refuses roles that can read the server's files. Use another role in these cases.

After you save, a box above the list of connections says who can use the new one by default. From there, **Ask a question** opens the visual query builder, and **Give people access** opens the access settings.

## Ask a first question

A question is a saved query, shown as a table or a chart. This guide uses SQL. If you'd rather not write any, **New question** opens the [visual query builder](daily-use.md#visual-query-builder).

In the list of connections, press **Write SQL** next to `Shop`. The tables are on the left. Enter:

```sql
SELECT date_trunc('month', ordered_at)::date AS month, count(*) AS orders
FROM orders
WHERE ordered_at >= {{since}}
GROUP BY month
ORDER BY month
```

`{{since}}` is a parameter, a value that people can change without touching the SQL. Set it up:

1. Press **Parameters** below the editor.
2. Enter `Since` as the label, choose the type **Date**, and set the default to 1 July 2025 (`2025-07-01`).
3. Press **Done**.

Press **Run**, or Ctrl+Enter (⌘+Enter on a Mac). The table has 12 rows. Open **Chart**: Plotgres suggests a line because the result has a date column. You can change the type, the axis and the values.

![A question in Plotgres. The tables of the database are on the left, the SQL with the parameter is above, and a line chart of orders per month is below.](images/question-light.webp)

Press **Save** and name the question `Orders per month`. Under **Show it as**, choose the chart, so that dashboards show it instead of the table.

## Make a dashboard

1. On the page of the question, press **Add to dashboard**. Choose **New dashboard**, name it `Sales` and press **Add**.
2. Press **Open the dashboard**, then **Edit**. With **Add question** you can add more questions, several at once if you like.
3. Drag a card by its title to move it, and by its corner to resize it. **Add text** adds a card for an explanation.
4. Press **Save**.

A dashboard runs its questions each time someone opens it, except for questions with [a schedule](daily-use.md#schedules). To refresh it automatically while it's open, press **Edit**, then **Name and refresh**. To change the start date of several cards at once, [add a filter](daily-use.md#filters-of-a-dashboard) that sets their date parameters.

This is the same dashboard with three more questions:

![A dashboard in Plotgres with four cards: orders per month as a line, revenue by category as stacked bars, revenue by country on a map, and the latest orders as a table.](images/dashboard-light.webp)

## Invite a colleague

If you set up [email](configuration.md#email), Plotgres can send new users a link to choose a password. Otherwise you pass the link on yourself. People can also [sign in through a provider](sign-in.md), such as Google.

If you copy links yourself, open Plotgres at the address that your colleagues will use, because a copied link starts with the address in your browser. A link with `http://localhost:8080` works only on your own machine, so put Plotgres [behind a reverse proxy](reverse-proxy.md) first.

1. Open **Users**, then **Add user**. Enter the name and email, and choose a role.
2. Under **What they can use**, choose an access level for each connection. For `Shop`, choose **View**. If you leave it at the default, **None**, your colleague sees no data. Administrators don't need this, because they can use every connection.
3. Press **Add user**. With email set up, Plotgres sends the link unless you untick **Send the link by email**. Otherwise it shows the link once. Copy it and send it privately, because anyone who has it can use it.

The link works once, within 24 hours. If it gets lost, open the user and press **Create a new link**. Once your colleague has chosen a password, and set up two-factor authentication if the server requires it, they are signed in.

Then press **Share** on the dashboard to get its address. Administrators also see who has no access to its data, and can grant it there. To change someone's access later, open the user, then **Access**:

![The access of a user in Plotgres. For each connection, the page shows the level that applies and lets an administrator choose another one.](images/access.webp)

The last item in **First steps** is ticked off when someone else has opened a dashboard in a team folder and seen a result. Until then, it tells you what is missing. [Previewing the dashboard as another user](#see-what-somebody-sees) doesn't count. Plotgres stores only when this first happened, not who it was or which dashboard they opened, and only administrators can see it. If nobody else will use Plotgres, press **I work alone**.

Create a second administrator too. If the only one forgets their password and email isn't set up, the way back in is [a command on the server](sign-in.md#if-no-administrator-can-sign-in).

### Roles and access levels

A role applies to the whole of Plotgres, and an access level to one connection. The more restrictive of the two decides what someone can do.

| Role | Can |
|---|---|
| Viewer | open dashboards and questions, and create [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) |
| Editor | also create and edit dashboards. Where the access level allows it, create, edit and [schedule](daily-use.md#schedules) questions |
| Administrator | do everything on every connection, and manage connections and users |

| Level | Allows |
|---|---|
| None | nothing. On a dashboard, cards of this connection say "No access" |
| View | open and run saved questions, enter values for their parameters, export results, and create alerts and reports. The SQL stays hidden |
| Explore | for editors, also see the tables and columns, and build questions in the visual query builder. They see the SQL of those questions |
| SQL | for editors, also write and run their own SQL, and save, change and delete questions |

Viewers never get more than View, even if their level is higher. Someone with the level SQL can read everything that the connection's role can read, so give that role only what these people may see.

Everyone who can sign in sees the names, descriptions and texts of all dashboards outside personal folders, even without access to their data. See [What everyone who signs in can see](security.md#what-everyone-who-signs-in-can-see).

### Groups

If several people need the same access, put them in a group:

1. Open **Users**, then **Groups**, and create a group.
2. Press **Add people**, and choose who is in it.
3. Under **Access to connections**, choose a connection and a level.

People get the highest level that applies to them, whether it comes from one of their groups or is the one they have without a group. Setting a person to **None** therefore doesn't remove what a group gives them. To do that, take them out of the group. These groups don't change anyone's role, so viewers stay limited to View.

To give data only to one group, set the connection's default access level to **None**, and check that no other group or person has access to it.

Changes apply immediately. If you take someone out of a group, queries that they are running with its access stop.

To see where someone's access comes from, open the user, then **Access**. The page of a connection lists all its groups and the people in them.

[Groups from a sign-in provider](sign-in.md#groups) are in the same list, but the provider decides who is in them.

[Folders](daily-use.md#the-library) don't restrict access to data. If only some people may see certain data, create a separate connection for it with [a role](security.md#a-read-only-role-for-your-data) that can read only that data, and give a group access to it.

<a id="see-what-somebody-sees"></a>

### See Plotgres as another user

If someone tells you that a dashboard is empty, you can look at it as that person. Only administrators can do this:

1. Open **Users**, then the user, and press **See as this user**. Confirm with **Start looking**.
2. Open the dashboard. You see it with their access and, if you use [row-level security](security.md#tell-the-database-who-runs-a-query), with their rows. The bar at the top names the user.
3. Press **Exit preview** in the bar. The preview also ends after 15 minutes.

The preview shows the library, dashboards and questions, and is read-only. The person's private items stay hidden, and the audit log records the preview. You can't preview as another administrator. [Security](security.md#see-plotgres-as-somebody-else) has the details.

## Remove the example

1. In Plotgres, delete the dashboard and the questions.
2. In the library, open **Archive**, select them and press **Delete permanently**.
3. Delete the connection. This works only once it has no questions left.
4. Run the command below in the folder of `compose.yaml`. It deletes the database `shop` and the role `plotgres_reader`. If you used other names, change them here too, or you may delete a database of your own.

```sh
docker compose exec -T postgres psql -U plotgres --set ON_ERROR_STOP=1 \
  --command 'DROP DATABASE IF EXISTS shop WITH (FORCE)' --command 'DROP ROLE IF EXISTS plotgres_reader'
```

Without Compose, run the two `DROP` commands with `psql` on the server where you created the example.

## Next

- [Daily use](daily-use.md): shortcuts, the visual query builder, charts, filters, folders, schedules, alerts, reports and exports.
- [Move from Metabase or Redash](import.md): what is imported, and what is different here.
- [Combine databases](combine-databases.md): use tables from several databases in one question.
- [Security](security.md): the role for your data, users and the encryption key.
- [Back up](installation.md#back-up) before you update.
