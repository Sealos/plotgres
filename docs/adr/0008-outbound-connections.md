# 8. Outbound connection policy

Status: accepted

## Context

Administrators enter hosts that the server then contacts, which is a server-side request forgery risk. Yet most self-hosted databases sit on private networks, so blocking private addresses would break the normal case.

## Decision

- Only administrators can create, edit or test connections.
- Host, port, database and user are separate fields. Connection strings, Unix sockets, service files and environment defaults are not accepted.
- Link-local, multicast, unspecified (`0.0.0.0` and `::`) and known cloud metadata addresses are always refused, including their IPv6, IPv4-mapped and NAT64 forms. So are NAT64 forms of loopback addresses, which mean the gateway itself. In `64:ff9b:1::/48` only the gateway knows where the IPv4 address is, so an address is refused if any possible reading is link-local, loopback or a metadata service. This also refuses a few harmless ones, such as `10.127.0.5` behind a /48 prefix.
- Every other address in `0.0.0.0/8` is refused unless `PLOTGRES_ALLOWED_HOSTS` lists it, the name that leads to it, or a network within `0.0.0.0/8` that contains it. A wider network, such as `0.0.0.0/0`, does not count, because whoever writes it means ordinary addresses. The range is reserved, so no ordinary database is there, but OrbStack gives `0.250.250.254` to `host.docker.internal`, which is how a container reaches a database on the same computer. This is safe because only `0.0.0.0` itself means the machine that connects: since version 5.3, Linux sends packets for the rest of the range through its routes like any others. This was confirmed on Linux 7.2, where `0.0.0.1` does not reach a service of the machine itself and `0.0.0.0` does. IPv6 forms that a gateway translates to this range stay refused in every case. The IPv4-mapped form is the same address, so it follows the same rule.
- Private and loopback addresses are allowed by default. `PLOTGRES_ALLOWED_HOSTS` restricts destinations to listed exact names and networks. Listing a name trusts whatever address it resolves to, apart from the addresses that are always refused.
- The hosts in `PLOTGRES_DATABASE_URL` and `PLOTGRES_SMTP_HOST` come from whoever runs the server, who also writes the list, so they need not be on it. The SMTP host still cannot be an address that is always refused.
- Slack has two fixed hosts, `slack.com` and `hooks.slack.com`, so nobody can point Plotgres elsewhere with its settings. They need not be on the list. Requests follow no redirect and use no proxy.
- [Microsoft Teams](0012-messages.md) has hosts only below `api.powerplatform.com`, so they count as listed too.
- **Administrators enter webhooks, so their hosts have to follow the policy like connections.** Those that the environment sets count as listed. HTTPS with a valid certificate is required. Most services inside a network that trust everyone who reaches them, above all those with the credentials of cloud providers, have none, so a request does not get that far. Redirects are not followed, each message resolves and checks the name again, and an error has only the status of the answer. So nobody can read anything with a webhook. An administrator can still learn whether a port is open, as with a connection.
- **The address of the model for the [help with SQL](0054-help-with-sql.md) follows the rules for webhooks** if an administrator enters it. If the environment sets it, its host counts as listed, and it can do without TLS, because a model on one's own network usually has none. The addresses that are always refused stay refused.
- An address of a webhook is a secret, so its errors name neither the host nor where it leads. They name the setting that helps.
- The name is resolved once, every address is checked, and the checked address is the one dialled. TLS still verifies the original name.
- Connection tests are rate limited and return a small set of error categories.
- The hosts of a [sign-in provider](0013-sign-in-providers.md) that the operator configured count as listed. Addresses that are always refused stay refused.
- For a refused address, administrators also learn the address that the name led to, the rule and the setting that helps. Without this they cannot tell a mistake from a policy. Everyone else gets only the category, also when they run a question.

## Alternatives

- **Block private networks by default**: safer for a hosted service, unusable for most self-hosted ones.
- **Allow all of `0.0.0.0/8` except `0.0.0.0` by default**: nothing to configure with OrbStack, but it opens a range in which nobody expects a database, and in which the software of the computer has its own services.
- **Allow only `0.250.250.254`**: depends on a detail of one product, which can change.
- **Check the name only**: defeated by DNS that changes between check and connection.

## Consequences

- By default an administrator can probe internal ports for PostgreSQL. Operators who do not accept this set the allowlist.
- `PLOTGRES_ALLOWED_HOSTS` is a complete list. Someone who sets it for `host.docker.internal` has to list their other databases too, which the message says.
- An administrator can learn the address of an internal name if that address is refused.
- A database can itself reach other hosts through `dblink` or foreign tables. Only its role's privileges prevent that. [ADR 25](0025-combined-databases.md) is about foreign tables.
- Behind an SSH tunnel, the SSH server resolves the name of the database. [ADR 36](0036-safer-sign-in-and-connections.md) says what is checked then.
