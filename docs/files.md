# Git sync (Dashboards as code)

<!--
title: Dashboards as code: keep Plotgres in git
description: Keep questions, dashboards, connections and access as YAML files in git, review changes there, and let a pipeline apply them to Plotgres.
-->

*Keep content in files, in your git repository.* Plotgres does not watch the repository by itself: a pipeline or a person starts `plotgres export` and `plotgres apply`.

Questions, dashboards, folders and events can be kept in files, and so can connections, groups and people. Then a change goes through your git repository: someone proposes it, others read it, and a pipeline applies it.

- `plotgres export` writes what is in Plotgres into a directory.
- `plotgres apply` makes Plotgres like the files. Before it does anything, it shows what it would do.

Both are commands of the same program as the server. They work from any computer, and talk to your server with an [access token](public-api.md).

You do not have to keep everything in files. What no file has stays as it is.

## Start with what you have

1. **Allow access tokens.** An administrator does that under **Settings**, **API and MCP server**.
2. **Make a token** in your account, under **Access tokens**. Choose [what it may do](#what-the-token-may-do).
3. **Export.** With the image of Plotgres, you need to install nothing:

```sh
export PLOTGRES_URL=https://plotgres.example.com # Or with a path: https://example.com/analytics
export PLOTGRES_TOKEN=plotgres_pat_...
mkdir -p plotgres
docker run --rm --user "$(id -u)" --env PLOTGRES_URL --env PLOTGRES_TOKEN \
  --volume "$PWD/plotgres:/files" ghcr.io/sealos/plotgres:latest export /files
```

With [the program without Docker](installation.md#without-docker), it is `plotgres export plotgres`.

Commit the directory. When you export again later, each item keeps its file, and only what changed is another one. Files that are not from Plotgres are never overwritten.

- **`--source analytics`** gives these files a name. Without it, an export takes the one in the `plotgres.yaml` of the directory, or `plotgres`.
- **`--only-managed`** leaves out what did not come from the files of this source, such as a dashboard that somebody has just made in Plotgres.
- **`PLOTGRES_TOKEN_FILE`**, in place of `PLOTGRES_TOKEN`, is the path of a file with the token.

If the server is in the same Docker network, or on your computer, give the container that network, for example with `--network host` on Linux.

## An example

This is a repository with one dashboard, and everything that it needs. You can write such files by hand. `plotgres.yaml` says that they belong together:

```yaml
# plotgres.yaml
kind: plotgres
format: 1
source: analytics
repository: https://github.com/example/analytics
```

A connection, with who may use it. The password is not in it, only [where the server finds it](#secrets):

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

A group and the two people:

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

Look at what it would do, and then do it:

```sh
plotgres apply --dry-run plotgres
plotgres apply plotgres
```

The second command shows the same, and asks before it begins.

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

For GitHub Actions, save this as `.github/workflows/plotgres.yml`. A pull request shows what would change, and a merge applies it. Other systems work in the same way.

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

- **The pipeline has to reach your server.** The runners of GitHub cannot, if only your own network can. Then use a runner of your own inside it.
- **Use two tokens.** Whoever can open a pull request can change what the first job runs, so its token should only read. Keep the second one in an environment that only the main branch can use.
- Use the version of the image that your server has, in place of `latest`.
- A pipeline has nobody who answers a question, so it needs `--yes`. What it did is in its log. The command ends with an error if anything is wrong, and then nothing was applied.
- **Make an account for the pipeline.** Files make things in the name of a person, so a service token cannot apply them. When a person leaves, their token ends.
- A token ends after [the time that an administrator allows](public-api.md#allow-it). Write down when to make the next one.

## What the token may do

| | Questions, dashboards, folders and events | Connections, groups and people |
|---|---|---|
| Export, and `--dry-run` | `library:read` | `admin:read` |
| Apply | `files:write` | `admin:write` |

- Choose only what you need. If the token has no scope for some of the files, nothing is applied. Then run the command with `--part library`, which leaves out connections, groups and people, or with `--part administration`, which has only these.
- **`files:write` also changes what people outside see**, on a dashboard with a public link or in another site. Other tokens cannot do that. The dry run says it before.
- Only administrators can make a token with `admin:read` or `admin:write`. It works only for files, and only while its person is an administrator. **Whoever has one with `admin:write` decides who can see which data.** Keep it as you keep a password of an administrator.
- For questions and dashboards, the token can do what its person can, with the rights of an editor. What is in a personal folder is not in an export, and what is private to others looks as if it did not exist.

## What is in a file

- **`kind`** says what it is. The directories and the names of the files are up to you. All files that end in `.yaml` or `.yml` count, except those whose name, or that of a directory, begins with a point.
- **`id`** never changes. With it, an item stays the same when it gets another name, another file or another folder. It has letters, digits, hyphens, points and underscores. Exported items have the identifier that they have in Plotgres. People have none, because their email says who they are.
- **Files name each other by `id`**: a card names its question, and a question its folder and its connection. A connection can also be named by its name. So the same files work for a test server and for the real one, each with a connection of its own.
- **Cards** need an `id` too, which counts only on their dashboard. Public links to a single card stay with it. A **filter** can have one, so that it can get another name.
- What has its usual value can be left out. A field that does not exist is an error, so that a typing error does not go unnoticed.

- **A new `repository` address** in `plotgres.yaml` counts only once a run may write everything that the source manages. Until then, Plotgres keeps the one that it has.

The easiest way to learn a field is to make something in Plotgres and export it.

**Never in files:** results, the values of [lookup tables](daily-use.md#lookup-tables-csv), secrets, what is in personal folders, events that [programs send](daily-use.md#event-markers) with the addresses for them, and what sends or publishes something: schedules, alerts, reports, public links and dashboards in other sites. Questions whose rows are events, groups at a sign-in provider, and the settings of Plotgres, such as the model and the key for the AI SQL assistant, are not in files either.

## What happens when

| | What `plotgres apply` does |
|---|---|
| Someone changed an item in Plotgres | It becomes like the file again. For a question or a dashboard, the report says that someone changed it, and the change is in the [history](daily-use.md#version-history) |
| It was deleted in Plotgres | It is made again |
| It is in the archive, or somebody moved it to their own personal folder | It stays there, and the report says so |
| The file is gone | The item stays, and the files do not manage it any more. With `--archive-missing`, a question or a dashboard goes to the archive. Nothing else is ever removed |
| Another source has the same item | It is refused. With `--take-over`, it belongs to these files from then on |
| One file has a mistake | Nothing is applied. The report has all mistakes |
| Something changed since the dry run, or two pipelines run at once | Nothing is applied by the second one. Run it again |

In Plotgres, a question, dashboard, connection or group from files says so, with the name of the file. It can still be changed there, for example when something is wrong and has to work again at once. Put the change into the file too, or the next run replaces it.

**Public links, dashboards in other sites, reports and alerts** stay with their dashboard or question. What a change ends for them, and what people outside see of it, is in the report, in lines that begin with `Ends` and `Outside`.

That is so for connections, groups and people too. If a connection may not be in public links any more, the report names each dashboard whose visitors see fewer cards. The same happens if the person who made the link has less access.

**The databases are not asked.** If a question names a column that does not exist, you see that when it runs.

## Connections, groups and people

- **People who are not in the files stay as they are.** Files never delete or deactivate anybody.
- **Files make no administrators, and do not change them.** Do that in Plotgres. A new person with the role administrator in a file becomes an editor.
- **A new person from a file cannot sign in with a password yet**, and gets none by asking for one at the sign-in. An administrator has to send them an invitation or a password link under **Users**. Otherwise whoever has the token could let anybody in. With a [provider](sign-in.md), they can sign in at once.
- **`members`, `groups` and `people` are complete lists.** Whoever is missing in one loses what it gives, and the report names them. If you leave the field out, nothing about it changes. So you can declare a connection, and still give access to it in Plotgres.
- **Deactivated accounts do not count in these lists.** What such a person had stays with the account, and works again if you activate it.
- One run takes up to 5,000 files with 20 MB together. For more, use several directories, each with another `source`.
- One run can add databases on about 20 new servers. For more, wait a minute and run it again with the others.

### Secrets

A file with a password in it is refused. It names a place where the server finds it:

```yaml
password:
  env: PLOTGRES_SECRET_SHOP
```

This is an environment variable of the **server**, not of the command. Its name has to begin with `PLOTGRES_SECRET_`. Or it is a file:

```yaml
password:
  file: shop-password
```

It has to be in the directory that [`PLOTGRES_SECRETS_DIRECTORY`](configuration.md#all-settings) names, such as one that Docker or Kubernetes fills from its own secrets. `client_key`, `ssh_key`, `ssh_key_passphrase` and `identity_key` work in the same way.

- Set the secret before you apply the file. A new variable needs a restart of the server.
- When the secret changes at its place, the next run stores the new one. The connection does not read it by itself.
- An export proposes a name for the secret of a connection that you made in Plotgres. Until the server has it, the stored one stays.

## Move everything to another server

1. Export with `library:read` and `admin:read`.
2. Set the secrets that the connections name at the other server.
3. If questions read [lookup tables](daily-use.md#lookup-tables-csv), run `plotgres apply --part administration` there first, and paste the lists. Their values are not in the files.
4. Run `plotgres apply`.

This is no [backup](installation.md#back-up): the history, results, schedules, alerts and links are not in the files.
