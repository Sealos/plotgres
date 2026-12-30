# Signed embedding

<!--
title: Signed embedding: a dashboard for each customer
description: Embed a PostgreSQL dashboard in your own site and show each customer only their rows. Your server signs a token, and customers need no account.
-->

Embed a dashboard in your own site and show each customer only their own rows. Customers sign in to your site as usual and don't need a Plotgres account.

1. Your server knows who is signed in. It signs a token for one dashboard and one customer, say customer 42. The token is valid for a few minutes.
2. Your page loads Plotgres in an iframe with this token.
3. Plotgres checks the signature and sets the customer filter to 42 in every query. The visitor can't change it.

A [public link](sharing.md) doesn't separate customers, because anyone who has it can enter any value into a filter. Signed embedding shows nothing without a valid token.

If you are still choosing an approach, [Embed a dashboard for each customer](guides/embed-customer-dashboards.md) compares the options and has a complete example in Python. Before you go live, read [what to look out for](#what-to-look-out-for). If your database uses row-level security for your own team, embed from a [second connection](security.md#two-connections-for-row-level-security-and-automation).

## Prepare the dashboard

Every question on the dashboard needs a parameter for the customer:

```sql
SELECT id, placed_at, status FROM orders WHERE customer_id = {{customer}} ORDER BY placed_at DESC
```

Then add one filter to the dashboard and connect it to that parameter on every card. The dashboard has to be in a team folder, because dashboards in a personal folder can't be embedded.

You can't embed a dashboard while it has a card that the signed filter isn't connected to. If someone adds such a card later, visitors don't see it, and the **Share** dialog lists it. The same goes for cards where the filter might let other customers' rows through:

- In SQL, the customer condition can't share an [optional part](daily-use.md#optional-parts) with another parameter. `[[ AND customer_id = {{customer}} AND status = {{status}} ]]` disappears when the status is empty.
- In the query builder, the customer filter has to use **is** or **is any of**. Partial matches such as **contains** are refused, because `Ann` is also in `Joanna`. So are exclusions such as **is not**, and customer filters joined to another filter with **or**.

If a question is based on another question, add the customer filter to the question on the dashboard. The filter only narrows the rows that the source question returns. Anything the source calculates over all rows, such as a rank or a percentage of the total, still covers all customers.

**Plotgres can't check what your SQL does with the value.** `SELECT {{customer}}, * FROM orders` uses the parameter and still returns every row, so always check the dashboard with two different customers.

<a id="allow-it"></a>

## Allow signed embedding

An administrator does this once, under **Settings**:

1. Under **Public links**, add your site to **Sites that may show dashboards in a frame**, for example `https://portal.example.com`. Public links and signed embedding share this list, but you can leave public links turned off. All other pages of Plotgres still refuse to load in a frame.
2. Under **Embedded dashboards**, turn on **Allow other sites to show dashboards with signed tokens** and save. You can also set this with the env variable [`PLOTGRES_SIGNED_EMBEDDING`](configuration.md#all-settings).
3. Press **New key**, give it a name, and confirm with your password, plus a code if you use [two-factor authentication](security.md#two-factor-authentication-2fa).
4. Copy the secret and the identifier to your server, for example as env variables. The secret is shown only once. Never put it into a web page or a mobile app, because anyone who has it can see every customer's data.

<a id="choose-what-is-signed"></a>

## Choose the signed filters

You need to be an editor or administrator with access to every card. Open the dashboard and press **Share**. Under **People who sign in at another site**, choose what happens with each filter:

| Choice | Use it for |
|---|---|
| **Signed by the other site for each visitor** | The filter that decides whose rows a visitor sees. You need at least one |
| **Visitors can change it** | Filters such as a period or a status |
| **Keep its default, and do not show it** | Everything else. This is the default, also for filters that someone adds later |

Press **Allow other sites to show it**, then copy the **Identifier for the token**.

The embed runs with your access and stops working if you lose it. If you leave the company, another editor has to save the embed again in this dialog. It then runs with their access, and your site doesn't need any changes.

A [click on a card](daily-use.md#choose-what-a-click-does) can only set filters that visitors can change. If it also sets a signed or hidden filter, it does nothing for visitors.

### Event markers

Visitors see no [events](daily-use.md#event-markers) on charts unless you turn on **Visitors may see events**. All customers see the same events, so check the list in the dialog for anything that reveals something about a particular customer.

Events added later aren't included automatically, even if you save the embed again for another reason. To include them, press **Change**, read the new events, which are listed separately, and turn on **Show … more**. Visitors keep the events they already see.

## Build the page

This is a complete example site in one file, for [Node.js](https://nodejs.org) 20 or later and without packages. Save it as `portal.mjs`:

```js
import { createHmac, randomUUID } from "node:crypto";
import { createServer } from "node:http";

const { PLOTGRES_URL, EMBED_KEY_ID, EMBED_SECRET, EMBED_ID, PORT = "3000" } = process.env;

const encode = (value) => Buffer.from(JSON.stringify(value)).toString("base64url");

/** Says which customer may see their rows for the next 5 minutes. */
function tokenFor(customer) {
  const now = Math.floor(Date.now() / 1000);
  const header = { alg: "HS256", typ: "JWT", kid: EMBED_KEY_ID };
  const claims = { embed: EMBED_ID, filters: { customer }, iat: now, exp: now + 300 };
  const content = `${encode(header)}.${encode(claims)}`;
  return `${content}.${createHmac("sha256", EMBED_SECRET).update(content).digest("base64url")}`;
}

// Replace this with the sign-in of your site. The customer must come from the session, and never from the address.
const customers = { ada: 42, bo: 43 };
const sessions = new Map();
const customerOf = (request) => sessions.get(/(?:^|; )session=([^;]+)/.exec(request.headers.cookie ?? "")?.[1]);

const page = (customer) => `<!doctype html>
<meta name="viewport" content="width=device-width">
<title>Your orders</title>
<iframe id="orders" title="Your orders" src="${PLOTGRES_URL}/embed/signed#${tokenFor(customer)}" width="100%" height="600" style="border: 0"></iframe>
<script>
  const plotgres = ${JSON.stringify(new URL(PLOTGRES_URL).origin)};
  const frame = document.getElementById("orders");
  addEventListener("message", async ({ origin, source, data }) => {
    if (origin !== plotgres || source !== frame.contentWindow) return;
    if (data.type === "plotgres:height") frame.style.height = data.height + "px";
    if (data.type === "plotgres:token-needed") {
      const response = await fetch("/token");
      if (response.ok) source.postMessage({ type: "plotgres:token", token: await response.text() }, plotgres);
    }
  });
</script>`;

createServer((request, response) => {
  const [pathname, query] = request.url.split("?");
  const name = new URLSearchParams(query).get("as");
  if (pathname === "/sign-in" && Object.hasOwn(customers, name)) {
    const session = randomUUID();
    sessions.set(session, customers[name]);
    response.writeHead(303, { Location: "/", "Set-Cookie": `session=${session}; HttpOnly; SameSite=Lax; Path=/` }).end();
    return;
  }
  const customer = customerOf(request);
  if (customer === undefined) {
    response.writeHead(401, { "Content-Type": "text/plain" }).end("Sign in at /sign-in?as=ada or /sign-in?as=bo");
  } else if (pathname === "/token") {
    response.writeHead(200, { "Content-Type": "text/plain", "Cache-Control": "no-store" }).end(tokenFor(customer));
  } else {
    response.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" }).end(page(customer));
  }
}).listen(Number(PORT));
```

Start it with the URL of your Plotgres and the values that you copied:

```sh
PLOTGRES_URL=https://plotgres.example.com \
EMBED_KEY_ID=6f1c2d9e-3b7a-4c58-9e0f-a1b2c3d4e5f6 \
EMBED_SECRET=plotgres_embed_replace-this-with-the-secret \
EMBED_ID=0b9d8c7a-6e5f-4d3c-8b2a-190807060504 \
node portal.mjs
```

Add `http://localhost:3000` to the list of sites for this test, and open http://localhost:3000/sign-in?as=ada.

`PLOTGRES_URL` has no slash at the end. If Plotgres runs [below a path](reverse-proxy.md#below-a-path), include the path here. The origin of a `postMessage` event never has a path, which the example takes into account.

The colours follow the visitor's device. To always use the same ones, add `?theme=light` or `?theme=dark` before the `#`, as in `/embed/signed?theme=light#…`. If your site has a content security policy, allow the origin of your Plotgres in `frame-src`, without a path.

## The token

The token is a [JSON Web Token](https://jwt.io/introduction), so you can use any JWT library. Pass the secret as a plain string and don't decode it.

| Where | Name | Value |
|---|---|---|
| Header | `alg` | `HS256`. Nothing else is accepted |
| Header | `kid` | The identifier of the key |
| Claims | `embed` | The identifier from the **Share** dialog of the dashboard |
| Claims | `filters` | A value for each signed filter, by the name that the dialog shows: a string, a number, `true` or `false`. If the filter takes several values, a list of them |
| Claims | `iat` | When the token was issued, in seconds since 1970 |
| Claims | `exp` | When it expires, at most 600 seconds after `iat` |

- `filters` must contain every signed filter and nothing else. Empty strings, `null` and empty lists are refused, because an empty filter would show everything. If a customer shouldn't see any data, leave out the iframe.
- `nbf`, `iss`, `sub` and `jti` are optional. Plotgres checks `nbf` and ignores the other three. Any other claim is refused, and so are duplicate names. Claim names are case-sensitive.
- A token can have at most 8,192 characters. A list with hundreds of values can exceed that. In that case, assign the customer to a group in your database and sign the group instead.
- Visitors can read their token, although they can't change it, so don't put anything secret into it.

If someone renames a filter in Plotgres, its name in the token stays the same. If someone deletes a signed filter, visitors see nothing until an editor chooses the filters again. The same happens if an [import](import.md#import-again) changes, or might have changed, what the filter applies to.

<a id="keep-the-page-open"></a>

## Renew the token

A page can stay open for hours, but a token expires after a few minutes. Plotgres asks your page for a new one when half of its lifetime has passed. It uses `postMessage` for this, and also to tell your page how high the iframe should be:

| Message | From | Meaning |
|---|---|---|
| `{ "type": "plotgres:token-needed" }` | Plotgres | Send a new token |
| `{ "type": "plotgres:token", "token": "…" }` | Your page | The new token |
| `{ "type": "plotgres:height", "height": 812 }` | Plotgres | The height of the content, in pixels |

Get each new token from your server, as the example does, so that someone who has signed out doesn't receive one. If your page doesn't answer, the dashboard disappears the next time it requests data after the token has expired. If the new token is for another customer, Plotgres clears the screen first.

<a id="stop-it"></a>

## Stop embedding

| To stop | Do this |
|---|---|
| Everything | Turn off signed embedding in the settings |
| One site | Delete its key in the settings |
| One dashboard | Press **Stop showing it** under **Share**. Only the person who last saved the embed, the owner of the dashboard and administrators can do this |
| One customer | Stop signing tokens for them. Their last one expires after 10 minutes at most |

The first three take effect within a second and also cancel queries that are already running. Data on a visitor's screen stays there until the page requests data again.

To replace a key without downtime, create a second one and switch your server to it. Delete the old key once the settings show that it is no longer used.

<a id="if-it-does-not-work"></a>

## Troubleshooting

Your customers see the error in the iframe, so it doesn't give the reason. Search the Plotgres log for `an embed was refused`, which is logged at level `info`, and read its `reason`, for example `the token has no value for the signed filters ["customer"]`.

| You see | Reason |
|---|---|
| Nothing, and the browser console mentions `frame-ancestors` | Your site is not in the list, or embedding is off. With nested iframes, every site in the chain has to be in the list |
| **This dashboard is not available** | Something is wrong with the token, the key or the embed. The log has the reason |
| **This dashboard is not available**, but only for customers with many values | The token has more than 8,192 characters. The log says how many |
| **This has been open for too long** | The token expired and your page didn't send a new one, or your server's clock is behind. This isn't logged |
| A card with **This card cannot be shown now** | The question fails, or the signed value doesn't fit the type of the filter |
| A card is missing | A signed filter doesn't apply to it, or visitors can't see its question. The **Share** dialog lists these cards |

A reverse proxy in front of Plotgres must pass on the `Plotgres-Embed` header and must [leave the response headers](reverse-proxy.md) of `/embed/signed` unchanged.

## What to look out for

- Protect the key like your database password. Anyone who has it can sign tokens for every customer and every embedded dashboard.
- Take the customer from the session on your server. If it comes from the URL or a form, visitors can choose it themselves.
- A token can be copied and works for anyone until it expires, so keep its lifetime short.
- Leave columns that customers must never see out of the query. Visitors can read every column of a table unless it is [hidden](daily-use.md#tables), and even a hidden one if a visible link has its value in the URL. A hidden column also shows up again if someone renames it in the SQL. For charts, visitors only receive the columns that the chart draws.
- Titles, text cards, tabs, goals with a fixed number and the names of filters that visitors can change are the same for all customers, so keep customer names out of them.
- Anyone who can edit the dashboard or its questions can change what customers see. The dashboard has the label **In another site**, and changes are in the audit log.
- Visitors never see the data of a connection that [tells the database who runs a query](security.md#tell-the-database-who-runs-a-query), because they have no Plotgres account.
- As a second safeguard, use a connection whose database role can only read what customers are allowed to see, such as views without internal columns.

### Lists of values

Visitors get a list of values for a filter only if the list [depends on](daily-use.md#lists-to-choose-from) every signed filter, because it could otherwise contain the names of other customers. Without a list, they type the value. In an embed, a filter that visitors can change accepts any value, even with **Only values of this list** turned on, because refusing one would reveal what is in the list.

### Limits

The [limits of public links](sharing.md#limits) apply here too. Visitors with the same signed values together get as much as the visitors of one public link, so one customer doesn't slow down the others.

[ADR 40](adr/0040-signed-embedding.md) explains the design.
