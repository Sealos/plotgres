import type { Identity } from "../api/types";

/** With the issuer if there is no other name, or if several have the same one, as tenants of Microsoft do. */
export function identityName({ id, provider, issuer }: Identity, all: readonly Identity[]): string {
  if (provider === null) {
    return issuer;
  }
  return all.some((other) => other.id !== id && other.provider === provider) ? `${provider} (${issuer})` : provider;
}
