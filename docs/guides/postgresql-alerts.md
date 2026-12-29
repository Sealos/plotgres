# Alerts from a PostgreSQL query to Slack, email or Teams

<!--
title: Alerts from PostgreSQL to Slack, email or Teams
description: Send a message when a PostgreSQL query finds something: a script with psql and cron that you can use at once, queries worth an alert, and what to watch out for.
-->

Orders that wait too long, a job that did not run, a number that drops: often one query can tell. PostgreSQL does not send messages by itself, so something has to run the query regularly and tell people. This page has a script for that, queries to begin with, and the same without a script.

## With a script

It needs `bash`, `psql`, `curl` and cron. In Slack, make an [incoming webhook](https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/) for a channel. Save this as `alert.sh`, with your own name and query:

```bash
#!/usr/bin/env bash
# Tells a Slack channel when a query finds something,
# when it finds nothing any more, and when it fails.
name="Orders that wait for more than 1 hour"
sql="SELECT count(*) FROM orders
  WHERE status = 'paid' AND ordered_at < now() - interval '1 hour'"
state_file="$HOME/.alert-waiting-orders"

if ! number=$(psql "$DATABASE_URL" --no-psqlrc --tuples-only --no-align \
  --command "$sql"); then
  state="failed" text="$name: the query failed, so nobody knows."
elif [ "$number" -gt 0 ]; then
  state="found" text="$name: $number"
else
  state="normal" text="$name: none any more."
fi

# Says something only if the state is not the same as last time.
[ "$state" = "$(cat "$state_file" 2>/dev/null || echo normal)" ] && exit
curl --fail --silent --show-error --output /dev/null \
  --header "Content-Type: application/json" --data "{\"text\": \"$text\"}" \
  "$SLACK_WEBHOOK_URL" && echo "$state" >"$state_file"
```

Run it every 5 minutes. In `crontab -e`:

```text
DATABASE_URL=postgres://reader:change-me@localhost:5432/shop
SLACK_WEBHOOK_URL=https://hooks.slack.com/services/…
*/5 * * * * bash /opt/alerts/alert.sh
```

- **It tells people once**, and not every 5 minutes. An alert that repeats itself is soon ignored.
- **It tells them when the query fails.** A check that broke silently looks like good news.
- **If Slack does not answer**, the state is not saved, and the next run tries again.
- Use a database user that can only read. The address of the webhook is a secret too: whoever has it can write to the channel.

**For Microsoft Teams**, make a workflow with the template **Send webhook alerts to a channel**, and send a card in place of the text:

```sh
curl --fail --silent --show-error --header "Content-Type: application/json" --data '{
  "type": "message",
  "attachments": [{
    "contentType": "application/vnd.microsoft.card.adaptive",
    "content": {
      "type": "AdaptiveCard",
      "version": "1.4",
      "body": [{"type": "TextBlock", "text": "3 orders wait", "wrap": true}]
    }
  }]
}' "$TEAMS_WEBHOOK_URL"
```

**For email**, see [reports by email](sql-reports-by-email.md), which sends with `curl` too.

## Queries worth an alert

These return a number, and say from where on it is an alert. The script above alerts when the number is above 0, so do the comparison inside the query there: `SELECT (count(*) < 1)::int FROM orders WHERE …` gives 1 when nothing arrived.

**Nothing new arrives.** The import or the shop may be broken. It alerts when the number is below 1:

```sql
SELECT count(*) AS orders
FROM orders
WHERE ordered_at > now() - interval '1 hour';
```

**Less than usual.** Today until now, compared with the same time of the day a week ago. It alerts below 50 percent:

```sql
SELECT round(100.0 * count(*) FILTER (WHERE ordered_at >= date_trunc('day', now()))
  / nullif(count(*) FILTER (WHERE ordered_at < now() - interval '7 days'), 0)) AS percent
FROM orders
WHERE ordered_at >= date_trunc('day', now())
  OR (ordered_at >= date_trunc('day', now()) - interval '7 days' AND ordered_at < now() - interval '7 days');
```

It gives null if there was nothing a week ago, which is neither above nor below a limit. `coalesce(…, 100)` around it counts that as normal.

**A job did not finish.** For jobs that write a row when they end, the hours since the last one. It alerts above 26:

```sql
SELECT round(extract(epoch FROM now() - max(finished_at)) / 3600, 1) AS hours
FROM job_runs
WHERE job = 'nightly-import';
```

26 and not 24, so that a run that takes a little longer is no alert.

**Before you add one**, ask what someone will do when it arrives. If the answer is "nothing", it belongs on a dashboard.

## Without a script

A script is enough for one or two alerts. With more, you want to see which ones are on, who gets them and what they found last night.

[Plotgres](../who-it-is-for.md) is a small analytics tool for PostgreSQL that you run yourself. Each saved question can have alerts:

1. Write the query as a question, and save it.
2. Press the bell. Choose the condition: a number is above, below or outside a range, there are rows, there are none, or the query fails.
3. **Try it** shows what the alert would find now, and sends nothing.
4. Choose how often to check, and who gets the message: email addresses, channels of Slack or Microsoft Teams, or a [webhook](../webhooks.md). An administrator [sets these up](../configuration.md#email) once.

![The form for an alert in Plotgres. It alerts when the number of orders is below 1, checks every hour, and sends a message once until it is normal again.](../images/alert.webp)

People are told once, and again when all is normal. If the query cannot be checked, the alert says so and never counts it as normal. The history has each check with its value. [Everything about alerts](../daily-use.md#alerts).
