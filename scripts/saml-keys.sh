#!/usr/bin/env bash
# Prints a new key and its certificate for the SAML provider of the tests, as variables for
# the Compose files. Each start has its own, so that no key is in the repository.
#
# usage: eval "$(scripts/saml-keys.sh)"
set -euo pipefail

pem=$(openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=saml.localhost -keyout /dev/stdout 2>/dev/null) ||
  { echo "openssl could not create a certificate" >&2; exit 1; }
key=$(openssl pkey <<<"$pem" | openssl base64 -A)
certificate=$(openssl x509 <<<"$pem" | openssl base64 -A)
printf 'export SAML_PRIVATE_KEY=%s\nexport SAML_CERTIFICATE=%s\n' "$key" "$certificate"
