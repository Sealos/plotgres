# 13. Sign-in through identity providers

Status: accepted

## Context

Organizations want to sign in with the accounts that they have at Google, at Microsoft or at a provider of their own. SAML followed later, see [ADR 20](0020-saml.md). Such a sign-in is a common way to take over accounts: through an email that the provider did not verify, an answer that belongs to another browser, or a token of another tenant.

## Decision

**Two parts.** `internal/openid` finds out who someone is. `internal/auth` decides which account they get: identities, connecting, new people and the default role. SAML is another package beside `openid`, which hands over the same `auth.Person`. Google and Microsoft are presets of `openid`: some addresses, and a function that applies their rules to a verified token.

**Libraries.** `github.com/coreos/go-oidc/v3` reads the metadata of a provider, keeps its keys and verifies tokens. It uses `github.com/go-jose/go-jose/v4` for signatures and `golang.org/x/oauth2` for the flow. Signatures are not a place for code of our own. With all the code of this decision, the binary grows by 0.5 MB, from 13.0 to 13.5 MB without the web app. go-oidc leaves the nonce, the authorized party and the limits of requests to us.

**An identity is an issuer and a subject**, never an email. A user has at most one for each issuer.

**Connecting to an existing account** happens in two ways:

- By email, if the provider verified it and the operator listed its domain. The list is the explicit statement that the provider may vouch for these addresses. This works once for each account, and for all providers together: the first connection, a disconnection and a deactivation end it. An address can be given to someone else later, and nobody can tell from outside. An administrator can allow it once more, for the email that they see. The same holds for everyone who was deactivated before this was added, as far as the audit log knows.
- By the person, who is signed in and enters their password again. Without the password, a stolen session could add a way in that stays.

An address with other letters than ASCII never connects or creates an account. In lower case, some letters become those of another address.

**New people** get an account with the default role if the provider verified their email. For Google and other providers, that needs the list of domains. For Microsoft, the tenant is enough.

**Resetting a password** also disconnects the providers, unless whoever does it decides otherwise. This holds for an administrator and for a link that the person asked for. Whoever knew the old password can have connected a provider of their own, which would outlast the reset.

**What counts as verified:**

- Any provider: `email_verified`, and a domain in the list. If the token does not say whether the email is verified, UserInfo is asked.
- Google: also `hd`, the organization of the account, and the domain of the email, which can be another one of the organization. Someone who is connected already needs only `hd`. Anyone can make a private account with the address of a company. Google does not document whether `hd` is the primary domain or that of the person when an organization has several, so the guide says to list all.
- Microsoft: only `xms_edov`. `email` can be any text. [Microsoft documents](https://learn.microsoft.com/en-us/entra/identity-platform/optional-claims-reference) that `xms_edov` is true for a domain that the tenant verified, and also for personal accounts, accounts of Google and one-time codes, which is how guests sign in. So it proves the address, but not that the person belongs to the organization. That is what the list of domains is for. Without one, a tenant only brings new people. Accounts of the tenant for personal accounts never count.

**Who can still sign in** is asked in one place, with the current settings: a password if passwords are on, or an identity whose issuer is configured and whose domain is in its list. The domain of the last sign-in is stored for this. If it is not known and there is a list, the person does not count.

**The secret of the client** is sent with `client_secret_basic`, the default of the standard, and with `client_secret_post` only if the provider supports only that. The metadata says what a provider supports, and not what this client is registered for. Trying both would send the code twice.

**A sign-in needs a click on a page of Plotgres.** Another site can open that page. If it started at once, that site could end the present session and sign someone in with the account that they use at the provider.

**Each tenant of Microsoft is an issuer of its own**, with its own keys. With several tenants, people start at the shared address, whose metadata has only a template as its issuer. The issuer in the token selects which tenant verifies it, and the token has to pass there. So neither a key nor a name of another tenant is ever accepted.

**The browser keeps the state.** State, nonce, PKCE verifier, provider and the page to return to are in a cookie, encrypted with the encryption key, for 10 minutes. The server stores nothing for people who never come back, and any instance can finish what another one started. The cookie is removed with the first answer that fits it. An answer is worth nothing in another browser. Each provider has its own address for answers, and `iss` in the answer is checked if it is there or was promised.

**A page receives the answer** and sends it to the API with `POST`. So `GET` still changes nothing, the check of the origin and the strict cookie apply, and the content security policy stays as it is. The page goes to the provider with a script, because `form-action 'self'` would stop a form.

**Requests to the provider** follow [ADR 8](0008-outbound-connections.md), with one addition: the hosts of a configured provider count as listed. The operator named the provider in the same place as the list. Hosts that only the metadata names do not count. Requests need TLS, take at most 10 seconds and 1 MiB, follow no redirects and use no proxy. The metadata is read at the first sign-in, so a provider that is down does not stop the start. It is kept for an hour, which is also how long a withdrawn key can still work. An unknown key is looked up at once.

**Groups** at a provider can give roles and access, see [ADR 24](0024-groups-of-providers.md).

**Settings** are environment variables only. The page for administrators shows them without the secrets.

**The way back in** when passwords are turned off is in the hands of whoever can change the settings: turn them on again, and if nobody has a password, `plotgres password-link`. The last administrator who can sign in with the current settings cannot be removed.

## Alternatives

- **Code of our own on top of `crypto/rsa`**: a few hundred lines less in the binary, and every mistake is a way in.
- **`zitadel/oidc`**: also has a server, and more dependencies.
- **Trusting the token because it came over TLS from the provider**: allowed by the standard, but then nothing protects against a mistake in the addresses.
- **State in the database**: strangers could fill the table, and it needs cleaning up.
- **Connecting by any verified email**: whoever controls an address at any provider would get the account.
- **`email` or `preferred_username` of Microsoft for tenants in the list**: simpler to set up, but an administrator of one tenant could take over the accounts of another, and guests bring addresses that nobody checked.
- **A button that asks administrators to approve each connection**: safe too, but everyone would wait. It exists only for accounts that the email cannot connect any more.
- **Refusing only a second identity of the same issuer**: then the email opens the account again after a disconnection, which is what an administrator does when the address has a new owner.
- **A setting for the authentication method of the client**: every provider with a choice also has the default. It can be added.

## Consequences

- Someone who administers a listed provider can sign in as anyone of that domain. The guide says so.
- A session goes on when a person is removed at the provider, for as long as any other session. They have to be deactivated in Plotgres.
- Removing `PLOTGRES_ENCRYPTION_KEY` from use without keeping it as a previous one ends the sign-ins that are in progress, and nothing else.
- Providers that verify no email, or do not say so, need people to connect themselves.
- The button of Google should use the font Google Sans, which Plotgres does not contain. It uses its own.
