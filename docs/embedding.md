# Signed embedding

<!--
title: Signed embedding: a dashboard for each customer
description: Put a PostgreSQL dashboard into your own site and show each customer only their rows. Your server signs a token, and customers need no account.
-->

*Show each customer their own data in your site.* Your customers sign in at your site, and you want to show each of them a dashboard with only their own rows. They need no account in Plotgres.

1. Your server knows who is signed in. It signs a token that says: this dashboard, for customer 42, for the next 5 minutes.
2. Your page shows Plotgres in a frame, with this token.
3. Plotgres checks the signature, and puts the 42 into every query itself. The visitor cannot change it.

This is not a [public link](sharing.md). Everybody who has a public link can enter any value into a filter. Here, nobody sees anything without a token, and the token decides whose rows they see.

[Dashboards for each customer](guides/embed-customer-dashboards.md) compares the ways to do this, with an example in Python from the table to the page. [Read what to look out for](#what-to-look-out-for) before you show it to customers. If your database uses row-level security for your own people, embed from a [second connection](security.md#two-connections-for-row-level-security-and-automation).

## Prepare the dashboard

Every question on the dashboard needs a parameter for the customer, and the dashboard one filter that acts on all of them. For example:

```sql
SELECT id, placed_at, status FROM orders WHERE customer_id = {{customer}} ORDER BY placed_at DESC
```

- **Plotgres never shows a card on which the filter does not act.** If you add one later, visitors do not get it, and the dialog says so.
- Do not put the condition into an [optional part](daily-use.md#optional-parts) together with another parameter. `[[ AND customer_id = {{customer}} AND status = {{status}} ]]` disappears when the status is empty. Plotgres refuses such a card.
- In a question without SQL, the filter for the customer must not be joined with another one by **or**. Rows of others would match too, so Plotgres refuses such a card. It also refuses filters that match a part of a value, such as **contains**, because `Ann` is in `Joanna`, and those that leave a value out, such as **is not**. Use **is** or **is any of**.
- **If a question starts from another one**, put the filter for the customer into the one on the dashboard. It then narrows what the source returns. What the source calculates over all rows, such as a rank or a percentage of the total, is still about all customers.
- **Plotgres cannot check what your SQL does with the value.** `SELECT {{customer}}, * FROM orders` uses it and shows everything. Look at the dashboard with two different customers.

The dashboard has to be in a folder of the team, and not in a personal one.

## Allow it

An administrator does this once, under **Settings**:

1. Under **Public links**, add your site to **Sites that may show dashboards in a frame**, for example `https://portal.example.com`. The list is for both. Public links themselves can stay off. All other pages of Plotgres still refuse to be shown in a frame.
2. Under **Embedded dashboards**, turn on **Allow other sites to show dashboards with signed tokens**. [`PLOTGRES_SIGNED_EMBEDDING`](configuration.md#all-settings) does the same outside of the app.
3. Press **New key**, and enter your password, and a code if you have a [second factor](security.md#two-factor-authentication-2fa). You get a secret and an identifier. **The secret is shown only once.** Give both to the server of your site, for example as environment variables. Never put the secret into a page or an app: whoever has it can see the data of all customers.

## Choose what is signed

An editor who has access to all cards opens the dashboard, presses **Share**, and chooses for each filter under **People who sign in at another site**:

| Choice | For |
|---|---|
| **Signed by the other site for each visitor** | What decides whose rows somebody sees. At least one filter |
| **Visitors can change it** | A period or a status, for example |
| **Keep its default, and do not show it** | Everything else. A filter that somebody adds later begins like this |

A [click on a card](daily-use.md#choose-what-a-click-does) can change only the filters that visitors can change. If it also sets a signed or a hidden one, it does nothing for them.

Then copy the **Identifier for the token**.

Visitors see no [events](daily-use.md#event-markers) on the charts, unless you turn on **Visitors may see events**. The dialog lists those that they will see. All customers see the same ones, so read whether a name says something about one of them. What someone writes later is not added, even if you save the embed for another reason: press **Change**, read the new events, which are listed apart, and turn on **Show … more**. Events that visitors see already stay.

The embed runs with your access from now on, and stops when you lose it. If you leave the company, somebody else has to save it again. It goes on with their access then, and your site has to change nothing.

## Build the page

This is a complete site in one file, for [Node.js](https://nodejs.org) 20 or later and without packages. Save it as `portal.mjs`:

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

Start it with the address of your Plotgres and what you copied before, and open http://localhost:3000/sign-in?as=ada. For this test, the list of sites needs `http://localhost:3000`.

```sh
PLOTGRES_URL=https://plotgres.example.com \
EMBED_KEY_ID=6f1c2d9e-3b7a-4c58-9e0f-a1b2c3d4e5f6 \
EMBED_SECRET=plotgres_embed_replace-this-with-the-secret \
EMBED_ID=0b9d8c7a-6e5f-4d3c-8b2a-190807060504 \
node portal.mjs
```

`PLOTGRES_URL` has no slash at the end. If your Plotgres is [below a path](reverse-proxy.md#below-a-path), it has that path, but the messages between the two pages name only the origin, which has none.

Choose the colours with `/embed/signed?theme=light#…` or `?theme=dark`, before the `#`. Without it, they are those of the device. If your site has a content security policy, it needs `frame-src` with the address of your Plotgres, without a path.

## The token

It is a [JSON Web Token](https://jwt.io/introduction), so a library in your language can make it. Use the secret as it is, as a text. Do not decode it.

| Where | Name | Value |
|---|---|---|
| Header | `alg` | `HS256`. Nothing else is accepted |
| Header | `kid` | The identifier of the key |
| Claims | `embed` | The identifier from the dialog of the dashboard |
| Claims | `filters` | A value for each signed filter, by the name that the dialog shows: a text, a number, true or false. If the filter takes several values, a list of them |
| Claims | `iat` | When it was made, in seconds since 1970 |
| Claims | `exp` | When it ends, at most 600 seconds after `iat` |

- `filters` needs every signed filter, and nothing else. A value that is empty or `null`, or an empty list, is refused: it would show everything. If a customer may see nothing, do not show the frame.
- `nbf`, `iss`, `sub` and `jti` can be there. Any other claim is refused, so that you notice a mistake. So is a name that is there twice or in capital letters.
- The whole token can have at most 8,192 characters. A filter with a list of hundreds of values can reach that. Give the customer a group in your database then, and sign the group.
- **Visitors can read their token**, but not change it. Do not put a secret into it.
- If somebody renames a filter in Plotgres, the name in the token stays the same. If somebody deletes a signed filter, the dashboard is not shown until an editor chooses again. The same is so if an [import](import.md#import-again) changes what the filter acts on, or could do so.

## Keep the page open

A token ends after a few minutes, and a page can be open for hours. So the page in the frame asks yours for a new one, after half of the time:

| Message | From | Meaning |
|---|---|---|
| `{ "type": "plotgres:token-needed" }` | Plotgres | Send a new token |
| `{ "type": "plotgres:token", "token": "…" }` | Your page | The new token |
| `{ "type": "plotgres:height", "height": 812 }` | Plotgres | How high the content is, in pixels |

**Ask your server each time**, as the example does, so that somebody who signed out gets no new token. Without an answer, the data disappears once the token has ended and the page loads something again. If the new token is for another customer, everything on the screen goes away first.

## Stop it

| To stop | Do this |
|---|---|
| Everything | Turn it off in the settings |
| One site | Delete its key in the settings |
| One dashboard | Press **Stop showing it** under **Share**. That is for whoever saved it last, the owner of the dashboard, and administrators |
| One customer | Do not sign tokens for them any more. Their last one ends after 10 minutes at most |

The first three act within a second, also on what is running. What is on a screen already stays there until the page loads something again.

**To replace a key without a break**, make a second one and give it to your site. When the settings show that the old one is not used any more, delete it.

## If it does not work

The page in the frame never says why, because a customer reads it. **The log of Plotgres does**: look for `an embed was refused`, with the `reason`. For example, `the token has no value for the signed filters ["customer"]`.

| You see | Reason |
|---|---|
| Nothing, and the console of the browser names `frame-ancestors` | Your site is not in the list, or embedding is off. With several frames inside each other, all of the sites have to be in the list |
| **This dashboard is not available** | Something is wrong with the token, the key or the embed. The log has the reason |
| **This dashboard is not available**, but only for customers with many values | The token has more than 8,192 characters. The log says how many |
| **This has been open for too long** | The token ended and your page sent no other. Or the clock of your server is wrong |
| A card with **This card cannot be shown now** | The question fails, or the signed value does not fit the type of the filter |
| A card is missing | A signed filter does not act on it. The dialog under **Share** says which cards these are |

A proxy before Plotgres must pass on the header `Plotgres-Embed`, and must [not change the headers](reverse-proxy.md) of `/embed/signed`.

## What to look out for

- **Whoever has the key can sign for every customer, and for every dashboard that other sites can show.** Treat it like the password of the database.
- **Take the customer from the session of your site.** If your server takes it from the address or from a form, visitors choose it themselves.
- A token can be copied. Whoever has it sees the same until it ends, so keep the time short.
- Of a table, visitors can read all columns that are not [hidden](daily-use.md#tables), and a hidden one too if a visible link has its value in the address. A column that gets another name in the query is not hidden any more, so leave out of the question what customers must never see. Of a chart, they get only the columns that it draws. The titles, texts, tabs, goals with a fixed number and names of the open filters are the same for all customers.
- Everybody who can edit the dashboard or its questions changes what customers see. The dashboard has the mark **In another site**, and changes are in the audit log.
- Connections that [tell the database who runs a query](security.md#tell-the-database-who-runs-a-query) are never shown, because a visitor is nobody there.
- **For a second line of defence**, use a connection with a role of its own that can read only what customers may see, such as views without internal columns.

Visitors have the same [limits](sharing.md#limits) as those of public links. What one link gets there, all visitors with the same signed values get here together, so one customer does not slow down the others. Lists of values are shown only if they [depend on](daily-use.md#lists-to-choose-from) every signed filter. All others would have the names of other customers. Then visitors type a value. An open filter takes every value here, also if it accepts only those of its list elsewhere: a refusal would tell what is in the list.

[ADR 40](adr/0040-signed-embedding.md) has the reasons.
