# 7. Authentication and sessions

Status: accepted

## Context

The MVP needs local accounts without an external identity provider, and must run on 1 GB of memory.

## Decision

- Passwords use Argon2id with 19 MiB of memory, 2 iterations and 1 lane. A small semaphore limits parallel hashing, which bounds memory.
- Sessions are random 256-bit tokens in an `HttpOnly`, `SameSite=Lax` cookie, named with the `__Host-` prefix and marked `Secure`. This is the default whatever scheme the request arrives with, because a proxy may terminate TLS. Only when the operator configures an `http://` public address are the prefix and the mark left out. Signing in over plain HTTP without that setting shows an error that explains it. Only their SHA-256 hash is stored. They end after inactivity, after a maximum age, on logout, on password change and on deactivation.
- State-changing requests must be JSON and pass an origin check.
- Sign-in is rate limited by address and by account, before any hashing. Repeated failures add a growing delay and never lock an account, so an attacker cannot lock out an administrator. Unknown accounts cost the same time as wrong passwords.
- First-run setup needs a random 256-bit one-time token printed in the server log, with attempts rate limited, so a stranger who finds a new instance first cannot claim it. Its hash is stored in the metadata database, shared by all instances, and is consumed in the transaction that creates the administrator. While there is no user, each start replaces it, so the newest log line holds the valid token.

## Alternatives

- **JWT sessions**: cannot be revoked without the state they are meant to avoid.
- **Open setup page**: the first visitor owns the instance.

## Consequences

- Without email, password reset is done by an administrator. [ADR 12](0012-messages.md) adds links by email. They get a one-time link, not a password, so only the person knows it. Scripts can still set a password through the API. The link is a random 256-bit token in the fragment of the address, stored as a SHA-256 hash, and a user who has one has no password.
- Single sign-on is another way to create a session, see [ADR 13](0013-sign-in-providers.md).
- The client address is read from proxy headers only when trusted proxies are configured.
- People with a password can have a second factor, see [ADR 36](0036-safer-sign-in-and-connections.md).
