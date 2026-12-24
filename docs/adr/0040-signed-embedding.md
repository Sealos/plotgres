# 40. Embedding of private data with signed tokens

Status: accepted

## Context

A company has a site where its customers sign in, and wants to show each of them a dashboard with only their own rows. The customers have no account in Plotgres. The site knows who they are, and Plotgres does not.

[A public link](0018-public-links.md) cannot do that: whoever has it can enter any value into a filter. Here, the value of the filter decides whose data somebody sees. So it is the most dangerous thing that Plotgres shows to strangers: one mistake shows one customer the data of another.

## Decision

The server of the other site signs a short-lived token. It says which dashboard to show, and which values some of its filters have. Plotgres checks the signature, and puts these values into the queries itself.

**An embed is not a public link.** It has its own switch, its own addresses, its own header and its own words in the interface. It uses the same code where the rules are the same: `server.Link` with `Signed` is a visitor like the one of a public link. Everything that already asks whether there is a link, such as the role of a viewer, the limits, the short list of errors and what is left out of answers, holds for both. A place that somebody forgets is then too strict, and not too open.

### The token

It is a JSON Web Token, signed with **HS256 and nothing else**. The header `alg` is compared with this one name and chooses nothing.

| Part | Meaning |
|---|---|
| `kid`, in the header | The key that signed it |
| `embed` | The identifier of the embed, from the dialog of the dashboard |
| `filters` | The values of the signed filters, by their names: a text, a number, true or false, or a list of these |
| `iat`, `exp` | When it was made and when it ends. Both are required, and at most 10 minutes apart |

- `nbf` is respected. `iss`, `sub` and `jti` can be there and mean nothing. Any other claim is refused, so that a mistake is noticed. So is a name that is there twice, or in another case: which one counts must not depend on who reads it. This includes `aud`: a token for somebody else is not for Plotgres.
- `iat` can be up to a minute ahead, because clocks differ.
- The names in `filters` have to be **exactly those that the embed says are signed**: none less, none more. A value that is empty, null or an empty list is refused, because an empty filter shows everything.
- The token is readable for the visitor. It must have no secret.

**Why a shared secret and not a pair of keys.** Every language can compute an HMAC without a library, so the guide needs none. With a pair of keys, a copy of the database would not even in theory be enough to sign. But the secret is encrypted with the key of the server, like the passwords of connections, and whoever has both can read the databases themselves.

### The keys

- Only administrators make them, with their password and a code of their second factor, as for an access token: a key goes on without a session, so a stolen one must not be enough. A key is shown once, with its identifier. It has 256 random bits and begins with `plotgres_embed_`, so that programs that look for secrets find it. The text as it stands is the key of the HMAC, with nothing to decode.
- The database has it encrypted, because the server has to compute with it. It is bound to its identifier, so it cannot be put into another row. No answer ever has it again.
- **Several keys work at the same time.** To replace one without a break: make a new one, give it to the site, wait until the list says that the old one is not used any more, and delete that.
- Deleting a key stops every page that uses it, within a second. Making and deleting one is in the audit log, without the secret.
- A key signs for all embeds of the instance. So whoever has it can see everything that all embeds can show, with any value.

### What an editor decides

One dashboard has at most one embed. For each filter, whoever makes it chooses one of these:

| | The value comes from | The visitor |
|---|---|---|
| Signed | The token. It is required | Does not see the filter |
| Open | The visitor | Sees it and can change it |
| Hidden, also for every filter that somebody adds later | The default of the filter | Does not see it, and cannot set it |

- At least one filter has to be signed. Without one, everybody would see the same, and a public link says that more honestly.
- The embed runs with the present access of whoever saved it last, as a public link does with that of its maker. It stops while that person is not active or no editor, and while the dashboard is private or in the archive. Any editor with access to all of its cards can save it again, and it goes on with their access.
- **It can be stopped by whoever saved it last, the owner of the dashboard, and administrators**, as a public link by its maker and administrators. The visitors of the other site see nothing then, and an editor without access to all cards could not make it again. The owner is there because the dashboard is theirs, and they could make it private. Other editors see that there is an embed.
- The dialog shows an editor only those filters that the dashboard shows them. Of any other it says that there is one. The name of a signed filter that was deleted is only for whoever saved the embed, and administrators.
- The embed remembers the filter by its identifier, and the name in the token by the name that it had when it was saved. So an editor can rename a filter, and the other site does not notice. **If a signed filter is deleted, the embed stops** until somebody saves it again. The row stays without a filter for that reason: if it went away, the token would need one value less.

### A card is shown only if every signed filter acts on it

This is checked on the server in each of these places. None of them trusts another.

1. **When the embed is saved.** It is refused if there is a card on which some signed filter does not act, with the names of the cards.
2. **When the page is opened.** Such a card is left out. It can be new, or somebody changed it or its question since. The dialog tells editors which cards that are.
3. **When a card runs.** `dashboards.CardQuery` ignores nothing silently: a value from the visitor for a filter that is not open is an error, and so is a signed value that reaches no parameter.
4. **When the SQL is made.** An optional part, `[[ AND customer = {{customer}} AND city = {{city}} ]]`, disappears if one of its parameters has no value. A visitor who leaves the city empty would remove the condition for the customer with it. So a query is refused if a part with a signed parameter was left out, in any place, also if the parameter is used elsewhere too. When the embed is saved, this is tried with as few values as a visitor can send.

**What Plotgres cannot know** is what the SQL does with the value. `SELECT {{customer}}, * FROM orders` uses it and filters nothing. Whoever writes the question is responsible for that, and the dialog and the guide say so. A query of the builder uses a parameter only in a filter.

**Filters of the builder can be joined with or** ([ADR 32](0032-calculations-and-questions-as-a-source.md)). `customer = 42 OR city = 'Oslo'` shows the rows of others. So a signed filter acts on a built question only if every row has to match it, whatever the other filters are and whether they have a value now. It also has to compare with the whole value: `customer contains 'Ann'` shows the rows of Joanna, and `is not` those of everybody else. Limits, such as at least or in a period, are allowed. This is checked when the embed is saved, when the page is opened and when a card runs. What SQL does with a value stays up to whoever wrote it.

**A question can start from another one.** The signed value narrows what the source returns. The parameters of the source keep their defaults, and no value reaches them. What the source calculates over all of its rows, such as a rank or a percentage of the total, is from the rows of all customers, and its row limit counts before the filter. The guide says so. If the source is private or in the archive, the card has no rows.

### What an attacker could try

| Attempt | What happens |
|---|---|
| Change a value in the token, or the embed | The signature does not fit |
| Another algorithm, `none`, a key in the header | Refused before anything is computed |
| Leave out a signed filter, or send it empty | The site has to do that itself, and the token is refused |
| Send a value for a signed filter in the address or in a request | The page does not send it. The server refuses the request, so nothing can win over the signed value |
| Send a value for a hidden filter | The same answer as for a filter that does not exist |
| Use the token of one embed for another | It names one, and the keys of the cards belong to one embed |
| Use a token again | It works until it ends, at most 10 minutes. A page needs many requests, so a token that works once would need a session, and browsers block cookies in frames of other sites. Whoever can copy it sees what its owner sees |
| Use a token for a public link, or the other way round | They have different addresses and headers |
| Open the page outside of the site | It works while the token does. The list of sites protects against pages that trick somebody, and not against the visitor |
| Export, or read SQL | There is no such address for visitors |
| Read a hidden column of a table | It is not sent, as with a public link. The only exception is a column whose value a visible link has in its address |
| Learn that a tab was left out | A tab that shows nothing is left out without a word, as a card is |
| Read the names of other customers in the list of a filter | A list is shown only if it depends on every signed filter, so that it is narrowed by their values, and if no other filter gives the same parameter of its question a value. There is no setting for more. A list that somebody wrote by hand cannot depend on anything, so it is not shown |
| Try whether another customer is in a list that accepts nothing else | Such a list is not asked for embeds. It helps to write, and protects nothing ([ADR 26](0026-filters-and-parameters.md)) |
| Learn from errors | There are two: the token ended, or it cannot be shown. The log of the server has the reason, for whoever builds the site |
| Get the cached answer of somebody else | The key of an answer has the embed, a hash of all signed values and all values in the query. The same holds for lists and for queries that are shared while they run |
| Get a stored result | A question with a schedule stores the rows for its default values. It is used only if the values of the visitor are exactly these |
| Keep the database busy | See the limits |

### Row-level security

**A signed value is not what the database sees as the user.** Connections that [tell the database who runs a query](../security.md#tell-the-database-who-runs-a-query) stay closed to embeds, as they are to public links.

- `plotgres.user` has the email of somebody whom Plotgres itself signed in. Policies trust that. If a site could choose it, its key would open the rows of every colleague, and not only what the embeds show.
- A setting of its own, such as `plotgres.embed_user`, would be right. But it only helps where somebody writes policies for it, and it changes which connections are closed to visitors, the most sensitive rule in `internal/access`. It can be added later without a change of the token, because `sub` has no meaning yet.
- Until then there is a way in the database: a connection with a role of its own that can read only views for customers. Then nothing else can be shown by a mistake.

### Where it can be shown

- `/embed/signed` is a second address that sites can show in a frame, with the same list of sites as `/embed`. It allows them only while embedding is on. All other pages still refuse to be framed.
- The token is behind the `#` of the address, and then in the header `Plotgres-Embed`. So it is in no log.
- **The page renews the token** by asking the page around it. After half of the time it sends `{ "type": "plotgres:token-needed" }`, which has nothing in it that somebody could use. The site asks its own server, which checks again who is signed in, and answers with `{ "type": "plotgres:token", "token": "…" }`. The page takes that only from the window around it and only from a listed site. If the token has the same content, nothing is loaded again. If it has other values, everything on the screen goes away first.
- Without an answer, the page goes on until the token has ended. Then it shows that it has to be loaded again, and no data.
- A request that began with a valid token may end, which takes at most as long as a query of a visitor.

### Limits

- An embed counts as a visitor in everything that [ADR 18](0018-public-links.md) limits: a quarter of the places for all visitors, 30 seconds, 10,000 rows, 5 MB, and behind everybody who is signed in.
- What one link gets there, the visitors with the same signed values get here. So one customer cannot take the places of the others.

### Who hears of it

- The history marks the queries of embeds, apart from those of public links.
- The audit log has the switch, the keys, each embed that was saved or removed, and every change of a dashboard or a question that an embed shows.
- [The marks for tables](0028-public-tables.md) say "in an embedded dashboard" and not "public": people without an account see something of the table, but only what a signed value allows. If both are true, the public link counts.
- An access token cannot change a dashboard with an embed, or a question on it, as with a public link.
- **Never show it in public links** at a connection holds for embeds too. The words there say so.

## Alternatives

- **Values in the address, with a signature for each.** The same, but not a standard.
- **A token from Plotgres that the site asks for with a key.** Then the page of the site waits for a request to Plotgres, and Plotgres has to keep them. A signature needs neither.
- **Naming the dashboard in the token, without an embed.** Then a key opens every dashboard, and the token would decide which filters are signed. A site that forgets one would show everything.
- **Letting the maker allow single cards without the filter.** Such a card would need to be allowed again after each change, or it could show more later without anybody noticing. A second dashboard with a public link does the same.
- **Showing a list with all values if the maker wants it**, as public links do. There it is a list that everybody may see. Here it is the names of the other customers.
- **An identity of its own for embeds, with grants.** More to understand. It would survive the person who decided it, which is good for a portal, and bad if that person was not allowed to any more.

## Consequences

- If the person who saved an embed leaves, the embed stops until somebody else saves it. The guide says so.
- Whoever gets a key can see the data of all customers in all embeds, until an administrator deletes it.
- An editor who changes the SQL of a question can remove the condition and keep the parameter. The audit log has the change.
- If an instance loses its encryption key, new keys for sites are needed. The list shows which keys cannot be read.
- One dashboard cannot have two embeds with different signed filters. A copy of the dashboard can have the second one. The embed itself is never copied.
