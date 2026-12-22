# 9. Project licence

Status: accepted

## Context

The maintainer wants Plotgres to be free to copy, but not to be resold as a business.

## Decision

Apache License 2.0 with the Commons Clause condition 1.0. Use, copying, modification and redistribution are allowed, including internal use by companies. Selling the software, or a hosted or supported service based substantially on it, is not.

## Alternatives

- **AGPL-3.0 or Apache-2.0 alone**: both allow resale.
- **Functional Source License**: bars competing commercial use, but each version becomes freely resellable after two years.
- **Elastic License 2.0**: bars offering a managed service, but not selling copies.
- **PolyForm Noncommercial**: also bars ordinary use inside companies.

## Consequences

- Plotgres is source-available. It must not be described as open source.
- Paid hosting, consulting and support for Plotgres by others need separate permission from the licensor.
- Some companies and Linux distributions do not accept this licence.
- Dependencies must have permissive licences. Copyleft code such as GPL or AGPL cannot be included.
