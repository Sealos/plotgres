# 34. Applications connect to the MCP server by signing in

Status: accepted. It extends [23](0023-public-api.md), which left OAuth out, and [27](0027-building-with-tokens.md).

## Context

Most AI applications connect to an MCP server by its address alone, and send the person to a page to sign in. Until now, Plotgres only took an access token that somebody copied into the application, which the ones in a browser and on a phone do not offer.

The [MCP specification of 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) describes how this works, with OAuth 2.1 and a handful of other documents. Plotgres has two roles there: the MCP server is the *protected resource*, and Plotgres itself is the *authorization server*, because it is where people sign in.

## The flow

1. The application asks `/api/mcp` without a token. The answer is 401, and its header names the address of a description of the resource ([RFC 9728](https://www.rfc-editor.org/rfc/rfc9728)).
2. That description names Plotgres as the authorization server. A second description says where its addresses are and what it can do ([RFC 8414](https://www.rfc-editor.org/rfc/rfc8414)).
3. The application opens `/connect` in the browser of the person. It says who it is, where to send the answer, which scopes it wants, for which resource ([RFC 8707](https://www.rfc-editor.org/rfc/rfc8707)), and the hash of a secret that it just made ([PKCE](https://www.rfc-editor.org/rfc/rfc7636)).
4. The person signs in as always: with a password, OpenID Connect or SAML. Plotgres reads who the application is from the document at its [client identifier](https://datatracker.ietf.org/doc/html/draft-ietf-oauth-client-id-metadata-document-00). The page shows that, and the person chooses what it may do and for how long.
5. The browser goes back to the application with a code, and with the name of this server ([RFC 9207](https://www.rfc-editor.org/rfc/rfc9207)).
6. The application sends the code and its secret to `/api/oauth/token`, and gets an access token for an hour and a refresh token for the next one.

## Decision

**What was allowed is an access token of the person**

- It is a row of `api_tokens`, with the name and the host of the application in place of a hash. So everything that holds for a token holds for it, without a second set of rules: the present access of the person, the limits, the pause, the end when a password changes or somebody is deactivated, the history, the list in the account and that of administrators, and revoking.
- Agreeing needs the password, as making a token does, for people who have one, and a code if they have a [second factor](0036-safer-sign-in-and-connections.md). A session that somebody stole does not become something that lasts. It is asked for also right after signing in, because a rule about how long ago that was would be one more thing that can be wrong.
- The person chooses when it ends, up to the limit of the administrator. Refreshing does not move the end.
- It works only at `/api/mcp`, and not at `/api/v1`. That is the resource for which the application asked. A route has to say that it takes these tokens, so a new one does not by mistake.
- The secrets that change are in a table of their own, `api_token_applications`, all as hashes.

**An administrator names the hosts of the applications**

- There is one setting: the hosts whose applications can connect, such as `claude.ai`. Nobody can until there is one. There is no second switch, because an empty list says the same.
- An application is what its host says about it. Its identifier is an address with `https://`, and the document there has its name and where answers go. So nobody can call themselves Claude without having `claude.ai`, or without an administrator who lists another host.
- Removing a host stops what its applications have, within about a second, as turning off tokens does. A refresh meanwhile gets the status 403 and not `invalid_grant`, so an application can keep what it has and goes on if the host comes back.
- It needs access tokens and the MCP server to be on, and `PLOTGRES_PUBLIC_URL` with `https://`, or on `localhost`. The descriptions, the name of this server and the resource all come from there. A request could name any host, so nothing is taken from one.

**Rules for a request**

- Only the flow with a code. PKCE with S256 is required, and so are `resource` with exactly the address of the MCP server, and an identifier that is a plain address: no query, no fragment, no user, no `..`.
- Each parameter may be there once. The server reads the query itself, and the page only passes it on, so both cannot understand it differently.
- The address for the answer must be one of the document, letter by letter. For `localhost`, `127.0.0.1` and `[::1]` the port may differ, because a program on a computer takes a free one ([RFC 8252](https://www.rfc-editor.org/rfc/rfc8252)). The standard says this only for the two numbers, and Claude Code uses the name too.
- It must have `https://` and the same host as the identifier, or be on the computer itself. No other scheme works. The standard would allow another host. With this rule there is one name to look at, and it is the one that the administrator listed.
- A request with an unknown application or a wrong address for the answer never leads anywhere: the page says what is wrong. For other mistakes and for "no", it offers a button back to the application, with the error of the standard. Nothing goes there by itself.

**The code and the tokens**

- All are 260 random bits, stored as SHA-256. A code works for one minute.
- One attempt with a code is all there is. If the secret, the application or the address does not fit, what was agreed to is deleted. If a code comes a second time, so is what the first one gave, because one of the two was not the application.
- A refresh token works once, and is replaced each time, with the access token. The first part of it stays the same and tells which connection it belongs to. A refresh token with a known first part and a wrong rest is therefore an old one: somebody has a copy, and the connection is deleted. No list of old ones is needed for that.
- The last one still works for a minute after it was replaced, because an answer can get lost on its way. Whoever has it then gets new ones, and the others stop. It can be repeated within that minute, which does not start again. If two processes of an application refresh with the same token at the same moment, only what the later one got goes on. An application has to share its tokens between them.
- If a token is paused, refreshing fails with `invalid_grant`, which makes an application send the person to sign in. A sign-in ends the pause, but somebody whose session goes on is not asked for one. So the page then asks them to sign out and in again, and refuses their agreement before anything is stored. Otherwise the application would get a token that is paused too, and ask again without end.

**Scopes**

- The scopes are those of access tokens. The page offers what the application asks for, and what the person can have. Only reading is chosen at first, as for a new token.
- The 401 does not name scopes, although the specification recommends it. Applications ask for exactly what it names, and the person could then not choose more. Without it, they ask for all that the description of the resource lists.
- Unknown scopes are ignored. The answer with the tokens says what was allowed.

## What an attacker could try

| Attempt | What stops it |
|---|---|
| Send the code to an address of their own | The address must be in the document of the application, and on its host |
| Use Plotgres to send people to any site | Nothing leaves the page without a click, and only to a checked address |
| Call an application "Claude" | The page shows the host beside the name, and the host must be on the list |
| Take the code of somebody else: from the history, a log or another program on the computer | Without the secret of PKCE it is worth nothing, it works once and for a minute, and a second use ends the connection |
| Give a person the code of the attacker, so that they work in the wrong account | PKCE: the application has another secret. The application checks `state` |
| Send somebody a link with which they connect the application of the attacker | The application has to notice that another browser comes back, by `state`. Plotgres cannot see it. The page says to go on only if you just started this, and only applications of listed hosts are possible |
| Let the application send a code to the wrong server (mix-up) | The answer names this server in `iss`, and the description says that it does. The application compares |
| Let a person agree without knowing: in a frame, or with a request from another site | No other site can show the page in a frame. Agreeing is a request with JSON from the same origin, and needs the password if there is one, and the code of a second factor |
| A program on the computer of the person says that it is Claude Code | It cannot be told apart, because everybody can use the identifier and any port. The page says so, and asks whether the person just started this |
| Let Plotgres open addresses inside the network | It opens only `https://` addresses on hosts of the list, for people who are signed in. The name must lead to public addresses, which are checked before it connects. It follows no redirect, uses no proxy, waits five seconds, reads 5 KB, and shows nothing of an answer that is not a document |
| Make Plotgres store something without signing in | Nothing is stored before somebody agreed. There is no registration |
| Guess a token, or fill the server with attempts | 260 bits. What does not have the form of a secret is not looked up. How many requests without a session are read at once is limited, but wrong secrets are not counted: applications in the cloud share a few addresses, so one could lock out all others |
| Steal a token from the application | The access token ends after an hour. Using a stolen refresh token ends the connection as soon as the other one is used too |
| Use a token of one server at another | Tokens are looked up, and not signed. Those of others are unknown |

## What we leave out

- **Registration of clients** ([RFC 7591](https://www.rfc-editor.org/rfc/rfc7591)). The specification marks it as deprecated. Everybody could write into the database without signing in, and an application could have any name with nothing to check it by. Applications that know only this cannot connect by signing in, and still can with a token. If many need it, it can be added beside the rest.
- **Clients with a secret or a key**, and clients that an administrator registers by hand. PKCE and the checked address do the work for the applications that we know.
- **OpenID Connect**: Plotgres tells an application nothing about who the person is.
- **An address to revoke tokens** ([RFC 7009](https://www.rfc-editor.org/rfc/rfc7009)). It is optional, and the specification does not name it. An application that is disconnected on its own side stays in the account until it ends or is revoked there.
- **A cache for the documents.** They are read when the page opens and when somebody agrees, which is rare. So a change of an application counts at once.
- **Logos.** They would be one more address to open, and say nothing that the host does not.
- **CORS.** An application that runs as a page of another site cannot connect.

## Alternatives

- **A list of hosts only as a warning**, and every application can ask: nothing to set up for a second one. But then everybody on the internet can put a page of Plotgres with a name of their choice before our people, and let the server open addresses. An administrator who has to type `vscode.dev` once is a small price.
- **An OAuth server from a library**: brings flows that we would have to turn off, and storage with JSON. What is left here are a few hundred lines, of which most are checks that we would have to write anyway.
- **Leaving it to the identity provider of the company**: not everybody has one, few can do what the specification asks for, and the scopes would have to be set up there.
- **Signed tokens**: cannot be revoked at once.
- **A row only when the code is redeemed**: nothing would be left of an attempt that was given up. But then a password that changes in that minute would have to look at a second place. Such rows are hidden, do not count for the limit of 50 tokens, and are deleted with the next token that somebody makes, once they are two minutes old. The audit log says so. A person can have at most 10 of them, so nobody can fill the table. Fetching does not count again, because the person could not see why it fails. So somebody with 49 tokens who agrees 10 times at once can get 60, and no more.

## Consequences

- Plotgres has to reach the host of the application, for its document. Applications in the cloud, which are those of Claude on the web, on phones and for the desktop, must reach Plotgres. Inside a company network, only programs on a computer there can connect.
- The list trusts a host with all that it publishes. A host where everybody can put files does not belong there.
- The document is read again only when somebody agrees again. If an application changes hands, removing its host is what helps.
- Two connections of the same application look alike, apart from when they were made and used. A client can only be told by its identifier, and that is the same on every computer.
- A person who connects again gets a second row. The first stays until it ends.
- Whoever can see a code can end the connection with it, and nothing else.
