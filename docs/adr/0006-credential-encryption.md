# 6. Credential encryption

Status: accepted

## Context

Database passwords must be recoverable to open connections. A leaked metadata backup must not reveal them.

## Decision

Encrypt passwords with AES-256-GCM, a random nonce for each value, and the connection's identifier, host, port, user and TLS settings as associated data. Someone who can write to the metadata database therefore cannot move a password to another connection, or redirect it to their own server: decryption fails. The 32-byte key comes from `PLOTGRES_ENCRYPTION_KEY` or `PLOTGRES_ENCRYPTION_KEY_FILE`. The server refuses to start without a valid key; it never generates one silently or stores one in the database.

Each ciphertext records a key identifier. A list of previous keys can be supplied for decryption, which allows rotation.

The API never returns a password. Changing any of those bound fields, or testing a connection with different ones, requires entering it again.

## Alternatives

- **`pgcrypto`**: sends the key to the database, where logs can capture it.
- **Generated key stored beside the data**: easier start, no protection for backups.
- **External secret manager**: unsuitable as a requirement for a small deployment.

## Consequences

- Losing the key means entering every connection password again. Everything else survives.
- Installation has one required secret. The quick start includes the command that creates it.
- An attacker who controls the running process can still read credentials.
- Client keys, SSH keys and the secrets of second factors follow the same rules, see [ADR 36](0036-safer-sign-in-and-connections.md).
