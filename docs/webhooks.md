# Webhooks

<!--
title: Webhooks: send alerts and reports to your program
description: The JSON that Plotgres sends to your program for alerts and reports, how to check its signature, and what happens after a failed attempt.
-->

Plotgres can send [alerts](daily-use.md#alerts) and [reports](daily-use.md#reports) to any program that takes a POST request with HTTPS. This page is for whoever writes that program. [Configuration](configuration.md#webhooks) says how an administrator adds its address.

## The request

Each message is one POST request with a JSON body and these headers:

| Header | Contents |
|---|---|
| `Content-Type` | `application/json; charset=utf-8` |
| `Webhook-Id` | Identifier of the message, the same at every attempt |
| `Webhook-Timestamp` | When this attempt was made, in seconds since 1970 |
| `Webhook-Signature` | `v1,` and the signature |

The names and the signature follow [Standard Webhooks](https://www.standardwebhooks.com), for which there are libraries in many languages.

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

- `version` is 1. New fields can appear without another version, so ignore those that you do not know. If a field goes away or changes its meaning, the version changes.
- `type` is `alert`, `report` or `test`. A test comes from **Send a test** in the settings.
- `alert` is there only for an alert. `state` is `triggered`, `normal` or `failed`, which means that Plotgres could not check it. `value` is a text, so that no digit of a large number is lost. It is null if there is none, or if the owner of the alert does not send it.
- `report` is there only for a report, with `id`, `name` and `ran_at`.
- `title`, `heading`, `paragraphs`, `fields`, `link` and `note` are the message as people read it in an email. Their words can change, so do not build on them.
- `sections` has the cards of a report, in the order of the dashboard. Each has a `title`, and what the card has of `text` (as plain text, also if it is formatted on the dashboard), `figures` (`name`, `value`, sometimes `detail`, and `row` if the number is from one of several rows, such as “Jul 2024, the oldest of 24 months”), `trend`, `table` and `note`. A `table` has `columns`, up to 20 `rows` of texts, and `omitted`, which says in words what is not there. For whole results, use the [API](public-api.md). If the dashboard has tabs, the first card of each has the name of the tab in `group`.

All texts are plain text from people and databases. Escape them before you put them into HTML or a chat.

## Check the signature

Do this for every request, before you use the body. Otherwise anybody who finds the address can send you messages.

1. Take the signing secret, remove `whsec_` and decode the rest as base64. That is the key.
2. Join `Webhook-Id`, `Webhook-Timestamp` and the body with a dot between them. Use the body as it arrived, byte for byte.
3. Calculate HMAC-SHA256 of that with the key, and encode it as base64. It has to be what follows `v1,`. Compare in constant time.
4. Refuse the request if the time is more than 5 minutes away from now. The time is signed, so nobody can send you an old message again later.
5. Remember each `Webhook-Id`, and ignore a message that you have already.

In Python, without a library:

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

To try yours, this must be true: with the secret `whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw`, the identifier `msg_p5jXN8AQM9LWM0D4loKWxJek`, the time `1614265330` and the body `{"test": 2432232314}`, the signature is `v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=`.

## Answers and attempts

Answer within 15 seconds, and do longer work afterwards. Plotgres looks only at the status:

| Status | What Plotgres does |
|---|---|
| 200 to 299 | The message has arrived |
| 408, 425, 429, from 500 on, or no answer | Tries again after 1, 5 and 15 minutes, then after 1 hour and every 3 hours. With 429 or 503, `Retry-After` in seconds can make this later, by up to an hour, also for the other messages to the same address |
| Anything else, also a redirect | Makes no other attempt |

- Attempts end after a day. Before each one, Plotgres checks again whether the message is still wanted. So one about an old check does not arrive after a newer one, and nothing arrives if the owner of the alert lost the access.
- **A message can arrive twice**, if your answer got lost. `Webhook-Id` is then the same.
- Messages can arrive in another order. `checked_at` and `ran_at` say what is newer.
