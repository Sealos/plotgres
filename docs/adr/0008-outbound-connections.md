# 8. Outbound connection policy

Status: accepted

## Context

Administrators enter hosts that the server then contacts, which is a server-side request forgery risk. Yet most self-hosted databases sit on private networks, so blocking private addresses would break the normal case.

## Decision

- Only administrators can create, edit or test connections.
- Host, port, database and user are separate fields. Connection strings, Unix sockets, service files and environment defaults are not accepted.
- Link-local, multicast, unspecified and known cloud metadata addresses are always refused, including their IPv6, IPv4-mapped and NAT64 forms. So are NAT64 forms of loopback addresses, which mean the gateway itself. In `64:ff9b:1::/48` only the gateway knows where the IPv4 address is, so an address is refused if any possible reading is link-local, loopback or a metadata service. This also refuses a few harmless ones, such as `10.127.0.5` behind a /48 prefix.
- Private and loopback addresses are allowed by default. `PLOTGRES_ALLOWED_HOSTS` restricts destinations to listed exact names and networks. Listing a name trusts whatever address it resolves to, apart from the addresses that are always refused.
- The name is resolved once, every address is checked, and the checked address is the one dialled. TLS still verifies the original name.
- Connection tests are rate limited and return a small set of error categories.

## Alternatives

- **Block private networks by default**: safer for a hosted service, unusable for most self-hosted ones.
- **Check the name only**: defeated by DNS that changes between check and connection.

## Consequences

- By default an administrator can probe internal ports for PostgreSQL. Operators who do not accept this set the allowlist.
- A database can itself reach other hosts through `dblink` or foreign tables. Only its role's privileges prevent that.
