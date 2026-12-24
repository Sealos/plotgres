# 23. A public API with access tokens, and an MCP server

Status: accepted

## Context

Until now only the web app used the API of Plotgres, and both change together. People want to fetch results with scripts, and to let AI applications ask questions. A token for that is a new way in, which no browser protects and which lies in files. It must not open more than it has to.

## Decision

**A small part that stays**

- `/api/v1` has only what we mean to keep: finding, reading and running questions and dashboards, SQL, the schema and cancelling. The other routes stay internal.
- Its answers have types of their own in `internal/publicapi/types.go`. So a new field of a question does not become a promise by itself.
- Routes and their OpenAPI description come from the same list, and the schemas from the same types. `openapi.json` is in the repository, so a review shows what changes for programs, and a test compares real answers with it.
- A result is one JSON document, without the lines about the state of the query. An error before the first row has a status. After it, the connection is cut, as for an export: a script that forgets to look for an error in the last line would take a part for the whole.
- Every value is a text or null, as in the web app, because JSON numbers lose digits.
- Writing is only what does not need the web app: questions in SQL, and names, descriptions and tags. Charts, built questions and the cards of a dashboard have large definitions that still change.

**Tokens are for their own routes, and nothing else**

- A route has either `Scopes`, and then accepts only tokens, or none, and then knows no tokens. So a token cannot reach accounts, users, settings, connections or public links, also not by mistake in a new route. Two tables in the tests have every route, and fail if one is missing.
- Routes for tokens never look at cookies. No other site can use someone's browser there, so they need no exception for that. A request from a page of another site is refused all the same, and there are no CORS headers: a token does not belong into a page.

**Whose access a token has**

- **Personal tokens** belong to a person. Their access is computed at each request from what the person may do now, and the scopes only take away. Everything that watches a session, such as the check each second of what runs, watches the token in its place: `internal/access` is the only place that knows about it, as for [public links](0018-public-links.md).
- **Nobody administers Plotgres with a token.** An administrator has the role of an editor there, with their access to every connection. Every check for administrators then refuses tokens by itself. What is private to others does not exist for them.
- **Service tokens** belong to the instance. They are rows in a table of their own and not users, so no way of signing in can ever find them. They have a role, never administrator, and access levels. The default of a connection does not apply, because an administrator who opens a connection for everybody means people.
- A service token cannot own anything, so it cannot create questions. If it changes one, nobody is the last editor.
- `library:write` alone cannot change the SQL of a question. Whoever could write SQL there and run the question would not need `sql:run`.

**The token itself**

- 260 random bits after `plotgres_pat_` or `plotgres_svc_`, which programs that look for secrets can recognise. The database has only the SHA-256, which needs no salt, because nobody can guess a token.
- It always expires. An administrator chooses the longest time, for new tokens.
- Revoking deletes it. The history and the audit log keep its identifier and its name.
- Everything that ends all sessions of a person because someone else can know their password also deletes their tokens: a new password, a reset, a deactivation, and an administrator who disconnects a provider. Ending the sessions alone does not, because that is no sign of a known password. Otherwise a token would be a way to keep an account that was taken over.
- Making one, also a service token, needs the password, as connecting a provider does, so that a stolen session does not become something that lasts. People without a password have nothing that could be asked for.
- The answer to every token that does not work is the same, except for one that is paused.
- **A token pauses without sign-ins.** Whoever signs in only through a provider and leaves is removed there, and nothing tells Plotgres. So the token of a person without a password works only for some days after their last sign-in, 30 at first, which is also the longest time of a session: whoever uses Plotgres in a browser does not notice. It pauses and does not end, because a holiday is no reason to change every script. The answer says why, since only the token's owner can do something about it, and it tells nobody else anything. For somebody with a password, a sign-in proves nothing about the provider, so there it would only look like protection. It is different if they have something from [groups](0024-groups-of-providers.md): a sign-in with a password ends that, so the last one was through the provider. Their tokens pause too. Service tokens are for programs without a person.
- Tokens and what they run stop when an administrator turns them off, and work again after that.

**Limits**

- The queries of a personal token count as those of the person, for the places of a connection. The queries of a service token count by themselves.
- Requests are limited for each token, in memory, in each instance.
- A query of a token is never run together with an identical one of its person or of another token. Otherwise the history would name only one of them.

**The MCP server**

- It is off, with a switch of its own, because what a model reads goes to whoever runs it. That is another decision than to let a script in.
- We wrote it ourselves. The present revision, 2026-07-28, has no session and no stream that a server has to offer: each request is one POST, and the answer can be one JSON document. That is a few hundred lines with the standard library. The official library for Go would bring sessions, streams and OAuth, which we do not need, and more code to trust at this place.
- It also answers the revisions with a handshake, 2025-06-18 and 2025-11-25, because most applications still use them. It gives them no session, which they allow. In 2025-03-26, a server has to take several messages at once, so we leave it out.
- For the present revision, the headers that repeat the method and the tool must agree with the body. A proxy can then rely on them.
- **Authorization** is optional in the protocol. What it describes is OAuth 2.1, for which Plotgres would have to be an authorization server: with registration of clients, consent and refresh tokens. We use our tokens in the same header instead, with the same status codes and challenges. We do not offer metadata for OAuth, because that would promise something that is not there. Applications that can only do OAuth cannot connect. Since [34](0034-sign-in-for-applications.md), they can.
- Every tool only reads. Tools for which the token has no scope are not listed, and are refused.
- Every answer has at most 60,000 bytes. One place cuts all of them, after whole items, and says how to get the rest: with the name of the part and how much of it to skip. The answers hold no state for that.
- Results are cut to 100 rows and about 40 KB, and say so. The query ends once there is enough, and never replaces a stored result, because it is only a part.
- Texts from the database are data. The descriptions of the tools, every answer and every error say so, and the guide says that this is no protection. What protects is what the token can read.

## Alternatives

- **The internal API, with tokens**: nothing to write, and every change of the web app could break a script. Each new route would have to decide about tokens.
- **Scopes without a person, for all tokens**: simple, but a token would outlive the access of who made it.
- **Service accounts as users that cannot sign in**: less code for access, but every list of people, every way to sign in and the count of administrators would have to leave them out, for ever.
- **Signed tokens (JWT)**: cannot be revoked at once without a table, and then have no advantage.
- **A stream of lines for scripts**: shows progress, and every script would have to understand it.
- **Tokens in the address**: end up in logs.
- **Asking the provider whether somebody is still there**: OpenID Connect has no such question without keeping a refresh token of each person, and SAML has none at all.

## Consequences

- A token in the wrong hands opens what its owner can read until it is revoked or expires. The history shows what was read with SQL and questions.
- While the instances of Plotgres are replaced one by one, an old one answers `/api/v1` with 404. It also does not show queries of service tokens in the history.
- A new field in `internal/publicapi/types.go` is a promise. A new way to end the access of a person has to call `revokeSessions`, which also ends their tokens.
- A query of an MCP tool ends after one minute, with the time that it waits, whatever the connection allows.
- Someone without a password who only uses scripts has to sign in once a month, or ask for a service token.
