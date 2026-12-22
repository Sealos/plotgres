# 7. Authentication and sessions

Status: accepted

## Context

The MVP needs local accounts without an external identity provider, and must run on 1 GB of memory.

## Decision

- Passwords use Argon2id with 19 MiB of memory, 2 iterations and 1 lane. A small semaphore limits parallel hashing, which bounds memory.
- Sessions are random 256-bit tokens in an `HttpOnly`, `SameSite=Lax` cookie, named with the `__Host-` prefix and marked `Secure`. Plain HTTP is accepted only when the operator configures an `http://` public address, and then without the prefix and the mark. Only their SHA-256 hash is stored. They end after inactivity, after a maximum age, on logout, on password change and on deactivation.
- State-changing requests must be JSON and pass an origin check.
- Sign-in is rate limited by address and by account. Unknown accounts cost the same time as wrong passwords.
- First-run setup needs a one-time token printed in the server log, so a stranger who finds a new instance first cannot claim it. Its hash is stored in the metadata database, shared by all instances, and is consumed in the transaction that creates the administrator.

## Alternatives

- **JWT sessions**: cannot be revoked without the state they are meant to avoid.
- **Open setup page**: the first visitor owns the instance.

## Consequences

- Password reset is done by an administrator, because the MVP sends no email.
- Single sign-on can be added later as another way to create a session.
- The client address is read from proxy headers only when trusted proxies are configured.
