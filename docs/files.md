# Git sync (Dashboards as code)

<!--
title: Dashboards as code: keep Plotgres in git
description: Keep Plotgres questions, dashboards, connections and access as YAML files in git, review changes in pull requests and apply them from a pipeline.
-->

You can keep questions, dashboards, folders, events, connections, groups and people as YAML files in a git repository, review changes there, and let a pipeline apply them to Plotgres.

- `plotgres export` writes what is in Plotgres to a directory.
- `plotgres apply` updates Plotgres to match the files. It shows you the changes first.

Plotgres doesn't watch the repository, so you run these commands yourself or in a pipeline. They are part of the `plotgres` program, which is also the server, but you can run them on any computer. They connect to your server with an [access token](public-api.md).

You don't have to keep everything in files. Items without a file are left alone, and if you remove a file, its item stays in Plotgres by default.

## Start with what you have

1. As an administrator, open **Settings**, go to **API and MCP server** and turn on **Allow access tokens**.
2. Create a token in your account, under **Access tokens**. [What the token may do](#what-the-token-may-do) lists the scopes you need.
3. Run the export. With the Docker image, there is nothing to install:

```sh
export PLOTGRES_URL=https://plotgres.example.com # Or with a path: https://example.com/analytics
export PLOTGRES_TOKEN=plotgres_pat_...
mkdir -p plotgres
docker run --rm --user "$(id -u)" --env PLOTGRES_URL --env PLOTGRES_TOKEN \
  --volume "$PWD/plotgres:/files" ghcr.io/sealos/plotgres:latest export /files
```

If you run Plotgres [without Docker](installation.md#without-docker), the command is `plotgres export plotgres`.

Commit the directory. Later exports keep the names and places of your files, and only write those whose content has changed. Files that don't belong to Plotgres are never overwritten.

Options for the export:

- `--source analytics` gives this set of files a name. The default is the `source` in the directory's `plotgres.yaml`, or `plotgres` if that file doesn't exist.
- `--only-managed` exports only what this source already manages. A dashboard that someone has just created in Plotgres is left out, for example.

To read the token from a file, set `PLOTGRES_TOKEN_FILE` to its path instead of setting `PLOTGRES_TOKEN`.

If the server runs on your computer or in a Docker network, give the container access to the same network, for example with `--network host` on Linux.

## An example

These files describe one dashboard and everything it needs. You can write them by hand or start from an export. `plotgres.yaml` is required and names the source that all files in the directory belong to:

```yaml
# plotgres.yaml
kind: plotgres
format: 1
source: analytics
repository: https://github.com/example/analytics
```

The connection gives the group Sales the access level `view` and Ana `sql`. It doesn't contain the password, only [where the server finds it](#secrets):

```yaml
# connections/shop.yaml
kind: connection
id: shop
name: Shop
host: db.example.com
port: 5432
database: shop
username: plotgres_reader
tls_mode: verify-full
password:
  env: PLOTGRES_SECRET_SHOP
default_access: none
groups:
  sales: view
people:
  ana@example.com: sql
```

A group and two people:

```yaml
# groups/sales.yaml
kind: group
id: sales
name: Sales
members:
  - ben@example.com
```

```yaml
# people/ana.yaml
kind: user
email: ana@example.com
name: Ana
role: editor
```

```yaml
# people/ben.yaml
kind: user
email: ben@example.com
name: Ben
role: viewer
```

A folder, a question and the dashboard:

```yaml
# folders/sales.yaml
kind: folder
id: sales
name: Sales
```

```yaml
# questions/revenue.yaml
kind: question
id: revenue
name: Revenue by month
folder: sales
tags:
  - money
connection: shop
sql: |
  SELECT date_trunc('month', paid_at) AS month, sum(total) AS revenue
  FROM orders
  WHERE paid_at >= {{period.start}} AND paid_at < {{period.end}}
    [[AND country = {{country}}]]
  GROUP BY month
  ORDER BY month
parameters:
  - name: period
    type: period
    default_value: last-12-months
  - name: country
    type: text
visualization:
  type: bar
  x_column: month
  number_suffix: " EUR"
  series:
    - column: revenue
      label: Revenue
```

```yaml
# dashboards/sales.yaml
kind: dashboard
id: sales
name: Sales
folder: sales
filters:
  - name: country
    label: Country
    type: text
cards:
  - id: about
    text: |
      # Sales
      Orders count on the day that they are paid.
    x: 0
    y: 0
    width: 12
    height: 2
  - id: revenue
    question: revenue
    x: 0
    y: 2
    width: 12
    height: 5
    parameters:
      country: country
```

Check what would change, then apply it:

```sh
plotgres apply --dry-run plotgres
plotgres apply plotgres
```

The second command shows the changes again and asks you to confirm:

```
+ user "Ana" (people/ana.yaml)
    The person cannot sign in with a password until an administrator invites them in Plotgres, or gives them a password link.
+ connection "Shop" (connections/shop.yaml)
    The group Sales gets the access level view.
    ana@example.com gets the access level sql.
+ question "Revenue by month" (questions/revenue.yaml)
+ dashboard "Sales" (dashboards/sales.yaml)
```

### In a pipeline

For GitHub Actions, save this as `.github/workflows/plotgres.yml`. It shows the changes for each pull request and applies them when you merge into `main`. Other CI systems work the same way.

```yml
name: Plotgres
on:
  pull_request:
  push:
    branches: [main]
concurrency: plotgres-${{ github.ref }}
permissions:
  contents: read
jobs:
  look:
    if: github.event_name == 'pull_request'
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: |
          docker run --rm --env PLOTGRES_URL --env PLOTGRES_TOKEN \
            --volume "$PWD/plotgres:/files:ro" ghcr.io/sealos/plotgres:latest apply --dry-run /files
        env:
          PLOTGRES_URL: ${{ vars.PLOTGRES_URL }}
          PLOTGRES_TOKEN: ${{ secrets.PLOTGRES_TOKEN_READ }}
  apply:
    if: github.event_name == 'push'
    runs-on: ubuntu-latest
    environment: production
    steps:
      - uses: actions/checkout@v4
      - run: |
          docker run --rm --env PLOTGRES_URL --env PLOTGRES_TOKEN \
            --volume "$PWD/plotgres:/files:ro" ghcr.io/sealos/plotgres:latest apply --yes /files
        env:
          PLOTGRES_URL: ${{ vars.PLOTGRES_URL }}
          PLOTGRES_TOKEN: ${{ secrets.PLOTGRES_TOKEN_APPLY }}
```

Before you use it:

- Create an account in Plotgres for the pipeline, and create its tokens there. Service tokens can't apply files, because everything they create needs a person as its owner. If you use someone's own account, the pipeline stops working when they leave.
- Use two tokens. Anyone who can open a pull request can change what the first job runs, so give that job a token that can only read. Keep the other token in an environment that only the main branch can use.
- Make sure that the pipeline can reach your server. If the server is only reachable from your own network, you need a self-hosted runner inside it.
- Replace `latest` with the version that your server runs.
- Note when the tokens expire. An administrator sets [the maximum lifetime](public-api.md#allow-it).

`--yes` skips the confirmation, because nobody can answer it in a pipeline. The log shows what was changed. If anything is wrong, the command exits with an error and applies nothing.

## What the token may do

| | Questions, dashboards, folders and events | Connections, groups and people |
|---|---|---|
| Export, and `--dry-run` | `library:read` | `admin:read` |
| Apply | `files:write` | `admin:write` |

Choose only the scopes you need. If the token lacks the scope for some of the files, nothing is applied. To apply only one part of a directory, use `--part library` for questions, dashboards, folders and events, or `--part administration` for connections, groups and people. `--part` works for the export too.

**`files:write` can change what people outside Plotgres see**, on dashboards with a public link and on dashboards embedded in other sites. Other tokens can't do that. The dry run shows these changes.

**Anyone who has a token with `admin:write` decides who can see which data**, so protect it like an administrator's password. Only administrators can create tokens with `admin:read` or `admin:write`. These scopes work only for files, and only while the token's owner is an administrator.

For questions and dashboards, the token can do what its owner can, but never more than an editor. Exports leave out personal folders. Private items of other people are treated as if they didn't exist.

## What is in a file

The easiest way to learn the fields is to create something in Plotgres and export it.

- `kind` says what the file describes. You can name and arrange the files as you like. Plotgres reads all `.yaml` and `.yml` files, and skips files and directories whose names begin with a dot.
- `id` identifies an item and must never change. It lets you rename the item, or move it to another file or folder. An `id` can have letters, digits, hyphens, dots and underscores. Exported items use their identifier from Plotgres. People have no `id`, because their email identifies them.
- Files refer to each other by `id`. A card names its question this way, and a question names its folder and connection. You can also refer to a connection by its name, so the same files work on a test server and in production, each with its own connection.
- Cards need an `id` that is unique on their dashboard. Public links to a single card depend on it. A filter can have an `id` too, which lets you rename the filter.
- You can leave out fields that have their default value. Unknown fields are an error, so typing errors don't go unnoticed.
- `repository` in `plotgres.yaml` is the address that Plotgres links to from items that come from files. If you change it, Plotgres keeps the old address until you apply the files with a token that can write everything the source manages.

These are never in files:

- results, the values of [lookup tables](daily-use.md#lookup-tables-csv), and secrets
- anything in a personal folder
- events that [programs send](daily-use.md#event-markers), and the addresses they are sent to
- schedules, alerts, reports, public links and dashboards embedded in other sites
- questions whose rows are used as events
- groups at a sign-in provider
- the settings of Plotgres, such as the model and the key for the AI SQL assistant

## What happens when

| | What `plotgres apply` does |
|---|---|
| Someone changed an item in Plotgres | Changes it back to match the file. For a question or a dashboard, the report says that someone changed it, and their version stays in the [version history](daily-use.md#version-history) |
| It was deleted in Plotgres, or is now in someone else's personal folder | Creates it again. The one in the personal folder stays there too |
| It is in the archive, or in the personal folder of the token's owner | Leaves it there and says so in the report |
| The file is gone | Keeps the item, but no longer manages it. With `--archive-missing`, questions and dashboards move to the archive. Nothing else is ever removed |
| Another source has the same item | Applies nothing and names the other source. With `--take-over`, the item belongs to these files from then on |
| One file has a mistake | Applies nothing. The report lists the mistakes in all files |
| Something changes after the command has listed the changes, for example because two pipelines run at once | Applies nothing. Run it again |

When you open a question, dashboard, connection or group that comes from files, Plotgres shows the name of its file. You can still change it in Plotgres, for example for an urgent fix. Make the same change in the file, or the next run overwrites yours.

Public links, embedded dashboards, reports and alerts stay with their dashboard or question. In the report, lines that begin with `Ends` tell you what stops working, and lines that begin with `Outside` tell you what changes for people who see a public link or an embedded dashboard. Changes to connections, groups and people can have such effects too. If a connection is no longer allowed in public links, or the person who created a link now has less access, the report names each dashboard on which visitors see fewer cards.

`plotgres apply` doesn't check your SQL against the database. If a question uses a column that doesn't exist, you see the error when the question runs.

## Connections, groups and people

Files never delete or deactivate anyone, and people without a file keep their account. Files can't create or change administrators either, so do that in Plotgres. A new person whose file has the role administrator becomes an editor.

A new person from a file can't sign in with a password until an administrator sends them an invitation or a password link under **Users**. They can't request a password on the sign-in page. Otherwise, anyone with the token could let people in. With a [sign-in provider](sign-in.md), new people can sign in at once.

`members`, `groups` and `people` are complete lists. **Anyone missing from a list loses the access that it gives**, and the report names them. If you leave out the whole field, nothing changes, so you can keep a connection in a file and still manage its access in Plotgres.

Deactivated accounts are ignored in these lists. They keep their memberships and access, which work again when you reactivate the account.

One run can apply up to 5,000 files with a total of 20 MB. For more, use several directories, each with its own `source`. A run can also add connections to about 20 new database servers. If you have more, wait a minute before you apply the rest.

### Secrets

Plotgres refuses files that contain a password. Give the name of an environment variable instead:

```yaml
password:
  env: PLOTGRES_SECRET_SHOP
```

This variable is read by the **server**, not by the command. Its name has to begin with `PLOTGRES_SECRET_`. You can also name a file:

```yaml
password:
  file: shop-password
```

The file has to be in the directory set in [`PLOTGRES_SECRETS_DIRECTORY`](configuration.md#all-settings), for example one with mounted Docker or Kubernetes secrets. `client_key`, `ssh_key`, `ssh_key_passphrase` and `identity_key` work the same way.

Set the secret before you apply the file. If you add or change an environment variable, restart the server.

Plotgres stores the secret with the connection when you apply the files. If you change the secret later, run `plotgres apply` again to store the new one.

For a connection that you created in Plotgres, the export suggests a variable name for each secret. Until you set that variable on the server, Plotgres keeps using the stored secret.

## Move everything to another server

1. Export with a token that has `library:read` and `admin:read`.
2. On the new server, set the secrets that the connections name, and create a token with `files:write` and `admin:write`.
3. Set `PLOTGRES_URL` and `PLOTGRES_TOKEN` to the new server and its token.
4. If questions read [lookup tables](daily-use.md#lookup-tables-csv), run `plotgres apply --part administration plotgres` first, then paste the tables into the new server. Their values aren't in the files.
5. Run `plotgres apply plotgres`.

This doesn't replace a [backup](installation.md#back-up): the history, results, schedules, alerts and links aren't in the files.
