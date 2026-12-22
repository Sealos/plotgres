# 11. Sign-in through identity providers

Status: accepted

## Context

Organizations want to sign in with the accounts that they have at Google, at Microsoft or at a provider of their own. SAML will follow. Such a sign-in is a common way to take over accounts: through an email that the provider did not verify, an answer that belongs to another browser, or a token of another tenant.

## Decision

**Two parts.** `internal/openid` finds out who someone is. `internal/auth` decides which account they get: identities, connecting, new people and the default role. SAML will be another package beside `openid` that hands over the same `auth.Person`. Google and Microsoft are presets of `openid`: some addresses, and a function that applies their rules to a verified token.

**Libraries.** `github.com/coreos/go-oidc/v3` reads the metadata of a provider, keeps its keys and verifies tokens. It uses `github.com/go-jose/go-jose/v4` for signatures and `golang.org/x/oauth2` for the flow. Signatures are not a place for code of our own. With all the code of this decision, the binary grows by 0.5 MB, from 13.0 to 13.5 MB without the web app. go-oidc leaves the nonce, the authorized party and the limits of requests to us.

**An identity is an issuer and a subject**, never an email. A user has at most one for each issuer.

**Connecting to an existing account** happens in two ways:

- By email, if the provider verified it and the operator listed the domain or the tenant. The list is the explicit statement that the provider may vouch for these addresses. If the account already has an identity of this issuer, it is refused, because the address was probably given to someone else.
- By the person, who is signed in and enters their password again. Without the password, a stolen session could add a way in that stays.

**What counts as verified:**

- Any provider: `email_verified`, and a domain in the list.
- Google: also `hd`, the organization of the account. Anyone can make a private account with the address of a company.
- Microsoft: only `xms_edov`, which says that the owner of the domain confirmed the address. `email` can be any text. Personal accounts never count.

**Each tenant of Microsoft is an issuer of its own**, with its own keys. With several tenants, people start at the shared address, whose metadata has only a template as its issuer. The issuer in the token selects which tenant verifies it, and the token has to pass there. So neither a key nor a name of another tenant is ever accepted.

**The browser keeps the state.** State, nonce, PKCE verifier, provider and the page to return to are in a cookie, encrypted with the encryption key, for 10 minutes. The server stores nothing for people who never come back, and any instance can finish what another one started. The cookie is removed with the first answer that fits it. An answer is worth nothing in another browser. Each provider has its own address for answers, and `iss` in the answer is checked if it is there or was promised.

**A page receives the answer** and sends it to the API with `POST`. So `GET` still changes nothing, the check of the origin and the strict cookie apply, and the content security policy stays as it is. The page goes to the provider with a script, because `form-action 'self'` would stop a form.

**Requests to the provider** follow [ADR 8](0008-outbound-connections.md), with one addition: the hosts of a configured provider count as listed. The operator named the provider in the same place as the list. Hosts that only the metadata names do not count. Requests need TLS, take at most 10 seconds and 1 MiB, follow no redirects and use no proxy. The metadata is read at the first sign-in, so a provider that is down does not stop the start. It is kept for an hour, which is also how long a withdrawn key can still work. An unknown key is looked up at once.

**Settings** are environment variables only. The page for administrators shows them without the secrets.

**The way back in** when passwords are turned off is in the hands of whoever can change the settings: turn them on again, and if nobody has a password, `plotgres password-link`. The last administrator who can sign in with the current settings cannot be removed.

## Alternatives

- **Code of our own on top of `crypto/rsa`**: a few hundred lines less in the binary, and every mistake is a way in.
- **`zitadel/oidc`**: also has a server, and more dependencies.
- **Trusting the token because it came over TLS from the provider**: allowed by the standard, but then nothing protects against a mistake in the addresses.
- **State in the database**: strangers could fill the table, and it needs cleaning up.
- **Connecting by any verified email**: whoever controls an address at any provider would get the account.
- **`email` or `preferred_username` of Microsoft for tenants in the list**: simpler to set up, but an administrator of one tenant could take over the accounts of another, and guests bring addresses that nobody checked.
- **A button that asks administrators to approve each connection**: safe too, but people would wait. It can be added.

## Consequences

- Someone who administers a listed provider can sign in as anyone of that domain. The guide says so.
- A session goes on when a person is removed at the provider, for as long as any other session. They have to be deactivated in Plotgres.
- Removing `PLOTGRES_ENCRYPTION_KEY` from use without keeping it as a previous one ends the sign-ins that are in progress, and nothing else.
- Providers that verify no email, or do not say so, need people to connect themselves.
- The button of Google should use the font Google Sans, which Plotgres does not contain. It uses its own.
