# Embed a dashboard for each customer in your web application

<!--
title: Embed PostgreSQL dashboards for customers in a web app
description: Show customers a dashboard with only their own rows inside your web app. Compares three approaches, with a complete Python example and how to test it.
-->

Show your customers their own invoices, orders or usage inside your application, where they are already signed in. This page compares three approaches, then walks through signed embedding with an example in Python.

## Choose an approach

- Build the charts yourself, with queries in your backend and a chart library. This works well for a few charts that rarely change, but every new chart needs a release.
- Put a public link in an iframe if everyone may see all the numbers. A filter doesn't keep customers apart, because anyone with the link can change it to see another customer's data.
- Use signed embedding if each customer should see only their own data, and you want to change dashboards without a release. Your server signs a short-lived token that says which customer it is for.

A filter in the URL of the iframe, such as `?customer=42`, protects nothing, because anyone can change it to 43. A signed token stops working if someone changes it:

1. Your server reads the customer ID from the session, 42 for example, and signs a token for that customer and one dashboard. The token is valid for 5 minutes.
2. Your page loads the dashboard in an iframe, with the token after a `#` in the URL. Browsers don't send that part to the server, so the token doesn't end up in access logs.
3. The dashboard tool checks the signature and uses 42 as the customer in every query.

Keep the signing secret on your server. Anyone who has it can sign tokens for every customer.

The example uses [Plotgres](../who-it-is-for.md), a small analytics tool for PostgreSQL that you host yourself. Embedded dashboards have no Plotgres branding, and your customers don't need a Plotgres account.

## Create the example data

Run this in a test database. It creates invoices for three customers, with the IDs 42, 43 and 44:

```sql
CREATE TABLE invoices (id int PRIMARY KEY, customer_id int NOT NULL, issued_on date NOT NULL, total numeric(10, 2) NOT NULL);
INSERT INTO invoices
SELECT n, 42 + n % 3, date '2026-01-01' + n, 100 + n * 7 % 400
FROM generate_series(1, 360) AS n;

-- Every query asks for one customer, so the index begins with that column.
CREATE INDEX ON invoices (customer_id, issued_on);
```

Then [connect the database](../getting-started.md#connect-it) to Plotgres, using a role that can only read the tables you want to show.

## Create the dashboard

Create two questions with the SQL below. In each one, set the type of the parameter `customer` to **Whole number** and turn on **Required**.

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

Put both on a dashboard in a team folder. Add a filter, keep `customer` as its **Name in the address**, and connect it to the parameter on both cards. The token in the example uses this name.

Now allow your application to show the dashboard:

1. Ask an administrator to [allow signed embedding](../embedding.md#allow-it). They add the address of your application, `http://localhost:3000` in this example, to **Sites that may show dashboards in a frame**, turn on signed embedding and create a key. You need the identifier and the secret of the key. The secret is shown only once.
2. Open the dashboard and press **Share**. Under **People who sign in at another site**, choose **Signed by the other site for each visitor** for the filter.
3. Press **Allow other sites to show it** and copy the **Identifier for the token**.

## Add it to your application

This small web server stands in for your application. It needs Python 3.9 or later and uses only the standard library. Save it as `portal.py`:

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

Replace the values below with the URL of your Plotgres and the identifiers and secret you copied. Start the server, then open http://localhost:3000:

```sh
PLOTGRES_URL=http://localhost:8080 \
EMBED_KEY_ID=6f1c2d9e-3b7a-4c58-9e0f-a1b2c3d4e5f6 \
EMBED_SECRET=plotgres_embed_replace-this-with-the-secret \
EMBED_ID=0b9d8c7a-6e5f-4d3c-8b2a-190807060504 \
python3 portal.py
```

`EMBED_KEY_ID` is the identifier of the key, and `EMBED_ID` is the one from the **Share** dialog.

The token is a standard JWT signed with HS256, so your real application can use a JWT library. Pass the secret as a plain string and don't decode it.

The example never renews the token. After 5 minutes, the dashboard stays on the screen until it next requests data, and then disappears. The [Node.js example](../embedding.md#build-the-page) shows how to fetch new tokens from your server and fit the iframe to the height of the dashboard.

## Test it with two customers

Do this before you go live, and again whenever someone changes the dashboard or its questions:

- Sign in as two different customers and compare every card with the numbers in the database. With only one customer, you may not notice that a query is missing its `WHERE`. In the example, change the 42 in `signed_in_customer` to 43 and restart the server.
- Look for numbers that are calculated over all customers, such as a company-wide average. They tell each customer something about the others.
- Change a character in the middle of the token in the iframe URL. The dashboard must refuse to load.
- Search your pages and your repository for the secret. It must not be in either.
- Sign in as a customer without any data, such as 45 in the example. They should see an empty dashboard without errors.

Leave confidential columns out of the SQL, because visitors can read the columns of a table, sometimes even hidden ones. [What to look out for](../embedding.md#what-to-look-out-for) has more on this and other risks.

For colleagues who have a Plotgres account, use [row-level security](row-level-security.md) instead.
