# Embed a dashboard for each customer in your web application

<!--
title: Embed PostgreSQL dashboards for customers in a web app
description: Show each customer a dashboard with only their own rows inside your web application: three ways compared, a complete example in Python, and how to test it.
-->

Your customers sign in to your application and want to see their own numbers there, such as invoices, orders or usage. This page compares three ways to do that, and shows one of them step by step with an example in Python.

## Three ways

1. **Build it yourself**, with queries in your backend and a library for charts. That is good for a few charts that rarely change. Every new chart is a release.
2. **Put a public link in a frame.** That is good for numbers that everyone may see. Whoever has the link can enter any customer into a filter.
3. **Use a signed embed.** Your server signs a short token that says which customer it is for. That is good for many customers, and for dashboards that change often. Keep the signing key as safe as the data itself.

A filter in the address, such as `?customer=42`, does not protect anything. Anyone can change it to 43.

With a signed embed, the browser gets a token that it can read but not change:

1. Your server knows from the session who the customer is. It signs: this dashboard, for customer 42, for the next 5 minutes.
2. Your page shows a frame with the token in its address, behind a `#`. Browsers do not send that part to a server, so it is not in the logs.
3. The dashboard tool checks the signature, and puts the 42 into every query itself.

The rest of this page does that with [Plotgres](../who-it-is-for.md), a small analytics tool for PostgreSQL that you run yourself. Embedded dashboards have no Plotgres branding, and your customers do not need an account.

## The data

An example to try, with three customers. Run it in a database for tests:

```sql
CREATE TABLE invoices (id int PRIMARY KEY, customer_id int NOT NULL, issued_on date NOT NULL, total numeric(10, 2) NOT NULL);
INSERT INTO invoices
SELECT n, 42 + n % 3, date '2026-01-01' + n, 100 + n * 7 % 400
FROM generate_series(1, 360) AS n;

-- Every query asks for one customer, so the index begins with that column.
CREATE INDEX ON invoices (customer_id, issued_on);
```

[Connect the database](../getting-started.md#connect-it) with a role that can only read these tables.

## The dashboard

Write two questions. Each has a parameter `customer`, of the type **Whole number**, that is required:

```sql
SELECT date_trunc('month', issued_on)::date AS month, sum(total) AS total
FROM invoices
WHERE customer_id = {{customer}}
GROUP BY month
ORDER BY month
```

```sql
SELECT id, issued_on, total
FROM invoices
WHERE customer_id = {{customer}}
ORDER BY issued_on DESC
LIMIT 20
```

Put both on a dashboard in a folder of the team, and add one filter that gives its value to both parameters. Then:

1. An administrator [allows signed embedding](../embedding.md#allow-it) in the settings, adds the address of your application to the list of sites, and makes a key. For this example the address is `http://localhost:3000`.
2. Open **Share** on the dashboard. Under **People who sign in at another site**, choose **Signed by the other site for each visitor** for the filter, and copy the identifier.

## The page

This is a complete server for Python 3.9 or later, without packages. Save it as `portal.py`:

```python
import base64, hashlib, hmac, json, os, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PLOTGRES_URL = os.environ["PLOTGRES_URL"]
KEY_ID, SECRET, EMBED_ID = os.environ["EMBED_KEY_ID"], os.environ["EMBED_SECRET"], os.environ["EMBED_ID"]


def encode(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


def token_for(customer):
    now = int(time.time())
    header = {"alg": "HS256", "typ": "JWT", "kid": KEY_ID}
    claims = {"embed": EMBED_ID, "filters": {"customer": customer}, "iat": now, "exp": now + 300}
    content = encode(json.dumps(header).encode()) + "." + encode(json.dumps(claims).encode())
    return content + "." + encode(hmac.new(SECRET.encode(), content.encode(), hashlib.sha256).digest())


def signed_in_customer(request):
    # Replace this with the session of your application. Never read the customer from the address or a form.
    return 42


class Portal(BaseHTTPRequestHandler):
    def do_GET(self):
        token = token_for(signed_in_customer(self))
        page = f"""<!doctype html>
<title>Your invoices</title>
<h1>Your invoices</h1>
<iframe title="Your invoices" src="{PLOTGRES_URL}/embed/signed#{token}" width="100%" height="700" style="border: 0"></iframe>"""
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(page.encode())


ThreadingHTTPServer(("127.0.0.1", 3000), Portal).serve_forever()
```

Start it with the values that you copied, and open http://localhost:3000:

```sh
PLOTGRES_URL=http://localhost:8080 \
EMBED_KEY_ID=6f1c2d9e-3b7a-4c58-9e0f-a1b2c3d4e5f6 \
EMBED_SECRET=plotgres_embed_replace-this-with-the-secret \
EMBED_ID=0b9d8c7a-6e5f-4d3c-8b2a-190807060504 \
python3 portal.py
```

The token is an ordinary JSON Web Token, so in a real application a library for your language can make it. This page never sends a second token. So after 5 minutes the dashboard loads nothing more, but what is on the screen stays there until it tries to load something again. [The guide for signed embedding](../embedding.md#build-the-page) has the same in Node.js, with a page that asks your server for a new token and fits the height of the frame.

## Test it as two customers

Do this before the first customer sees it, and again when someone changes the dashboard:

- **Sign in as two customers** and compare every card with the numbers in the database. A query that forgets its `WHERE` looks right as long as you look at one customer.
- **Look for totals.** An average "of all customers" on a card tells each of them something about the others.
- **Change the token** in the address of the frame, by a letter in its middle. The dashboard must refuse it.
- **Search your pages and your repository for the secret.** It belongs only on the server.
- **Sign a customer without data.** They should see an empty dashboard, and not an error.

[What to look out for](../embedding.md#what-to-look-out-for) has the rest, such as columns that visitors can read in a table. For your own colleagues, who have accounts, [row-level security](row-level-security.md) is the better way.
