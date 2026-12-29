# Send SQL reports by email on a schedule

<!--
title: Send PostgreSQL query results by email on a schedule
description: Email the result of a PostgreSQL query every morning as a table and a CSV file, with psql, curl and cron. A script you can use, and its limits.
-->

Every Monday someone runs a query, copies the result into a spreadsheet and sends it around. A small script can do that. `psql` can write HTML and CSV itself, and `curl` can send email, so nothing has to be installed on most servers.

## The script

Save this as `report.sh`. Replace the query, the mail server and the addresses:

```bash
#!/usr/bin/env bash
# Sends the result of a query by email, as a table and as a CSV file.
set -euo pipefail
folder=$(mktemp -d)
trap 'rm -r "$folder"' EXIT

title="Orders by month"
sql="SELECT to_char(ordered_at, 'YYYY-MM') AS month, count(*) AS orders, sum(total) AS revenue
  FROM orders
  WHERE ordered_at >= date_trunc('month', now()) - interval '6 months'
    AND ordered_at < date_trunc('month', now())
  GROUP BY 1 ORDER BY 1"

# One transaction, so that the table and the file have the same numbers.
psql --no-psqlrc --quiet --set ON_ERROR_STOP=1 <<END
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
$sql
\g (format=html title='$title') $folder/report.html
\g (format=csv) $folder/report.csv
COMMIT;
END

curl --silent --show-error --max-time 60 --ssl-reqd --netrc "smtp://smtp.example.com:587" \
  --mail-from reports@example.com --mail-rcpt ada@example.com --mail-rcpt grace@example.com \
  --header "From: Reports <reports@example.com>" --header "To: ada@example.com, grace@example.com" \
  --header "Subject: $title" --header "Date: $(LC_ALL=C date '+%a, %d %b %Y %H:%M:%S %z')" \
  --form "=<$folder/report.html;type=text/html;encoder=quoted-printable" \
  --form "=@$folder/report.csv;type=text/csv;encoder=base64"
```

The passwords go into two files, so that they are neither in the script nor in the list of processes. Only you may read them (`chmod 600 ~/.netrc ~/.pgpass`). `curl` finds that of the mail server in `~/.netrc`:

```text
machine smtp.example.com login reports password change-me
```

And `psql` finds that of the database in `~/.pgpass`:

```text
localhost:5432:shop:reader:change-me
```

Run it every Monday at 7, with `crontab -e`:

```text
PGHOST=localhost
PGDATABASE=shop
PGUSER=reader
0 7 * * 1 bash /opt/reports/report.sh
```

- **If the query fails, nothing is sent.** `set -e` stops the script, and cron sends the error to the owner of the crontab, if the server can send mail. Try it once with a mistake in the query.
- **Cron has its own time zone**, usually that of the server. 7 o'clock can be another hour for the people who read it.
- `--ssl-reqd` refuses to send without encryption.
- **HTML from `psql` is safe to send**: it replaces characters such as `<` in your data, so a value cannot become part of the page. `\g` with a format needs `psql` 13 or later.

## What makes a report useful

- **Leave out the period that is not over.** The query above ends with the last complete month. Otherwise the newest number always looks like a drop.
- **Put the newest or the most important rows first**, and add a limit. Nobody reads row 400 in an email. The CSV file is for the rest.
- **Say what the numbers are:** which orders count, and in which time zone a day begins.
- **Think about where it goes.** An email is forwarded easily, and stays in mailboxes for years. Leave out names and addresses that the readers do not need.
- **If a report matters only when something is wrong**, make an [alert](postgresql-alerts.md) in its place.

## Without a script

Scripts become hard to follow when there are ten, each with its own recipients. A table is also all that they send.

[Plotgres](../who-it-is-for.md) is a small analytics tool for PostgreSQL that you run yourself. A report there is a dashboard that is sent on a schedule:

1. Make a dashboard with the questions that belong together, with or without SQL.
2. Press the envelope on its page. Choose the filters, such as the country of a team, and when it is sent, with a time zone.
3. Choose up to 10 recipients. They need no account. **Preview** shows the email, and **Send a test to me** sends it only to you.

The email has the key figures, pictures of the charts and up to 20 rows of each table, and can have CSV files. The pictures are inside the message, so nothing is loaded when someone opens it. A report can also go to Slack, Microsoft Teams or a [webhook](../webhooks.md). Plotgres needs [a mail server](../configuration.md#email) for this, as the script does. [Everything about reports](../daily-use.md#reports).
