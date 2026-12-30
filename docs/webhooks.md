# Webhooks

<!--
title: Webhooks: send alerts and reports to your program
description: The JSON that Plotgres sends to your program for alerts and reports, how to verify its signature, and when failed messages are retried.
-->

Plotgres can send [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) as JSON to any HTTPS endpoint. An administrator first [adds the address](configuration.md#webhooks) and gives you the signing secret, which you need to verify the requests.

## The request

Each message is a POST request with a JSON body and these headers:

| Header | Contents |
|---|---|
| `Content-Type` | `application/json; charset=utf-8` |
| `Webhook-Id` | ID of the message, the same for every attempt |
| `Webhook-Timestamp` | Time of this attempt, as a Unix timestamp in seconds |
| `Webhook-Signature` | `v1,` followed by the signature |

The headers and the signature follow [Standard Webhooks](https://www.standardwebhooks.com), which has libraries for many languages.

This is the body for an alert:

```json
{
  "version": 1,
  "id": "6f1d8a52-3f0e-4c53-9d0f-0a4f6d1f7b11",
  "type": "alert",
  "alert": {
    "id": "0c5c1f5e-90a5-4c0f-8a55-0f3f0b0b7a10",
    "name": "Stock is low",
    "state": "triggered",
    "checked_at": "2026-01-31T08:00:00Z",
    "value": "3"
  },
  "title": "Alert: Stock is low",
  "paragraphs": ["The condition of this alert is met.", "Checked on 31 January 2026 at 08:00 UTC."],
  "fields": [{"name": "items", "value": "3 on 2026-01-31"}],
  "sections": [],
  "link": {"label": "Open the question", "url": "https://plotgres.example.com/questions/2b0f"},
  "note": "This alert belongs to Ada, who decides where it is sent. You need a Plotgres account to open the link."
}
```

- `version` is currently 1. It only changes when a field is removed or gets a different meaning. New fields can appear at any time, so ignore any that you don't know.
- `id` is the same as `Webhook-Id`.
- `type` is `alert`, `report` or `test`. You get a `test` when an administrator presses **Send a test** under **Settings**. It has neither an `alert` nor a `report` field.
- `alert` is only present for alerts. Its `state` is `triggered` if the condition is met, `normal` if it isn't, and `failed` if Plotgres couldn't check it. `value` is a string, so large numbers keep all their digits. It is null if there is no value or the owner of the alert chose not to send it.
- `report` is only present for reports, with `id`, `name` and `ran_at`.
- `title`, `heading`, `paragraphs`, `fields`, `link` and `note` hold the text that people see in the email. The wording can change, so don't parse it.
- `sections` lists the cards of a report in the same order as on the dashboard. It is an empty array for alerts and tests.

All strings are plain text, and some come from users or from your database. Escape them before you put them into HTML or a chat message.

Each section of a report has a `title`. The other fields are optional and depend on the card:

| Field | Contents |
|---|---|
| `group` | Name of the dashboard tab, on the first card of each tab |
| `text` | Text of the card, without its formatting |
| `figures` | Single numbers, each with `name` and `value`. `detail` is optional. `row` is present if the number comes from one of several rows, for example “Jul 2024, the oldest of 24 months” |
| `trend` | How a number changed over time, in words |
| `table` | `columns` with the names, and up to 20 `rows`, each an array of strings. If rows or columns were left out, `omitted` describes them |
| `note` | Additional remarks, such as why a card is missing |

Figures and tables are formatted for reading. To get complete results, use the [API](public-api.md).

## Check the signature

Verify every request before you use its body. Otherwise anyone who finds the address can send you fake messages. A Standard Webhooks library can do steps 1 to 4 for you.

1. Remove `whsec_` from the signing secret and decode the rest as base64. The result is the key.
2. Join `Webhook-Id`, `Webhook-Timestamp` and the raw request body with dots. Use the exact bytes you received, before any JSON parsing.
3. Compute the HMAC-SHA256 of that string with the key and encode it as base64. Compare it in constant time with the part of `Webhook-Signature` after `v1,`.
4. Reject the request if the timestamp is more than 5 minutes from the current time.
5. Store the `Webhook-Id` of each message you process, and ignore the message if it arrives again.

This Python function does steps 1 to 4 with the standard library:

```python
import base64, hashlib, hmac, time

def is_from_plotgres(secret: str, headers, body: bytes) -> bool:
    key = base64.b64decode(secret.removeprefix("whsec_"))
    timestamp = headers["Webhook-Timestamp"]
    signed = f"{headers['Webhook-Id']}.{timestamp}.".encode() + body
    expected = "v1," + base64.b64encode(hmac.new(key, signed, hashlib.sha256).digest()).decode()
    is_new = abs(time.time() - int(timestamp)) < 300
    return is_new and hmac.compare_digest(expected, headers["Webhook-Signature"])
```

You can test your own implementation with these values:

- Secret: `whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw`
- ID: `msg_p5jXN8AQM9LWM0D4loKWxJek`
- Timestamp: `1614265330`
- Body: `{"test": 2432232314}`
- Expected signature: `v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=`

The timestamp is from 2021, so leave out the time check (`is_new` in the Python function) for this test.

<a id="answers-and-attempts"></a>

## Responses and retries

Respond within 15 seconds, and do any longer work afterwards. The status code decides what happens next. Plotgres ignores the response body.

| Status | What Plotgres does |
|---|---|
| 200 to 299 | Marks the message as sent |
| 408, 425, 429, 500 and above, or no response | Retries after 1, 5 and 15 minutes, then after 1 hour, then every 3 hours |
| Anything else, including redirects | Gives up on the message |

With a 429 or 503, you can send a `Retry-After` header with a number of seconds, up to an hour. Plotgres then waits at least that long before the next attempt, or for the usual delay if that is longer. Other messages to the same address wait too, including new ones. If an administrator changes the address under **Settings**, they no longer wait. An address in an environment variable keeps the pause after you change it, for up to an hour.

Plotgres retries alerts and reports for up to a day, and sends tests only once. It drops a waiting message if there is a newer one for the same alert or report to the same address, if the alert or report has been paused, or if its owner has lost access to the data.

If an administrator deletes a webhook, the messages waiting for it fail. A new webhook with the same name doesn't get them, but it gets the later messages of the alerts and reports that use this name. If the condition of an alert is still met, the new webhook gets a message at the next check, even if the old one already had one. If the condition is no longer met, it gets nothing, not even that everything is back to normal. The same applies to a webhook that you move from an environment variable to **Settings**.

The same message can arrive twice, for example if your response got lost, which is why you should check the `Webhook-Id`. Messages can also arrive out of order. Compare `checked_at` or `ran_at` to find the latest one.
