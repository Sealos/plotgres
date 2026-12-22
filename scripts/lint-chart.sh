#!/usr/bin/env bash
# Checks the Helm chart without a cluster: lint, templates and error messages.
# usage: scripts/lint-chart.sh
set -euo pipefail

chart=$(cd "$(dirname "$0")/../charts/plotgres" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/plotgres-chart.XXXXXX")
trap 'rm -rf "$work"' EXIT
# Nothing here needs a cluster. This file does not exist, so none can be reached.
export KUBECONFIG="$work/none"
failures=0

fail() {
  printf 'FAIL  %s\n' "$1"
  failures=$((failures + 1))
}

render() { helm template release "$chart" --namespace plotgres "$@"; }

for values in "$chart"/ci/*-values.yaml; do
  name=$(basename "$values" -values.yaml)
  helm lint --quiet --strict "$chart" --values "$values"
  render --values "$values" >"$work/$name.yaml"
  printf 'ok    renders %s\n' "$name"
done

# Every variable that the chart knows must come out of at least one value set.
template="$chart/templates/_env.tpl"
sed -n '/define "plotgres.settingNames"/,/end }}/s/^\([A-Z_]*\): .*/\1/p' "$template" | sort >"$work/known"
sed -nE 's/^ *- name: (DATABASE_URL|PGPASSWORD|PLOTGRES_[A-Z_]*)$/\1/p' "$work"/*.yaml | sort -u >"$work/rendered"
if [[ -s "$work/known" ]] && diff "$work/known" "$work/rendered"; then
  printf 'ok    renders each of %s settings\n' "$(wc -l <"$work/known" | tr -d ' ')"
else
  fail 'settings that no file in ci/ renders (<), or that settingNames lacks (>)'
fi

minimal=(--values "$chart/ci/minimal-values.yaml")
full=(--values "$chart/ci/full-values.yaml")
printf -v key '%043d=' 0

# contains NAME TEXT HELM_OPTIONS...
contains() {
  local name=$1 text=$2
  shift 2
  render "$@" >"$work/output" 2>&1 || true
  if grep --quiet --fixed-strings -- "$text" "$work/output"; then printf 'ok    %s\n' "$name"; else fail "$name: no \"$text\""; fi
}

# refuses NAME MESSAGE HELM_OPTIONS...
refuses() {
  local name=$1 message=$2
  shift 2
  if render "$@" >"$work/output" 2>&1; then
    fail "accepts $name"
  elif ! grep --quiet --fixed-strings -- "$message" "$work/output"; then
    fail "refuses $name with another message:"
    cat "$work/output"
  elif grep --quiet 'hunter2' "$work/output"; then
    fail "prints a secret when it refuses $name"
  else
    printf 'ok    refuses %s\n' "$name"
  fi
}

refuses 'no database' 'needs a PostgreSQL database' --set encryptionKey.value="$key"
refuses 'two databases' 'only one of database.url' "${minimal[@]}" --set database.host=postgres
refuses 'an address of another kind' 'must start with postgres://' "${minimal[@]}" --set database.url=mysql://user:hunter2@host
refuses 'a password without a host' 'used only with database.host' "${minimal[@]}" --set database.password=hunter2
refuses 'no encryption key' 'openssl rand -base64 32' --set database.host=postgres
refuses 'an invalid encryption key' 'must be 32 bytes' "${minimal[@]}" --set encryptionKey.value=hunter2
refuses 'an invalid previous key' 'must be 32 bytes' "${minimal[@]}" --set 'previousEncryptionKeys.values={hunter2}'
refuses 'an address as the host' 'only a host name' "${minimal[@]}" --set database.url=,database.host=postgres://user:hunter2@host/db
refuses 'a host with a port' 'database.port' "${minimal[@]}" --set database.url=,database.host=postgres:5433
refuses 'a key as the file' 'not the key itself' "${minimal[@]}" --set encryptionKey.value=,encryptionKey.file=hunter2
refuses 'a password in the public URL' 'without a path or password' "${minimal[@]}" --set settings.publicUrl=https://user:hunter2@host
refuses 'a port that does not exist' 'from 1 to 65535' "${minimal[@]}" --set settings.listenAddress=:99999
refuses 'the Secret of the chart as an existing one' 'belongs to the chart' "${minimal[@]}" --set encryptionKey.value=,encryptionKey.existingSecret.name=release-plotgres-values
refuses 'a misspelled setting' 'publicURL' "${minimal[@]}" --set settings.publicURL=https://plotgres.example.com
refuses 'an unknown value' 'autoscaling' "${minimal[@]}" --set autoscaling.enabled=true
refuses 'an unknown log level' 'logLevel' "${minimal[@]}" --set settings.logLevel=verbose
refuses 'a setting in extraEnv' 'Use the value settings.logLevel instead' "${minimal[@]}" --set 'extraEnv[0].name=PLOTGRES_LOG_LEVEL,extraEnv[0].value=debug'
refuses 'a variable twice in extraEnv' 'contains A twice' "${minimal[@]}" --set 'extraEnv[0].name=A,extraEnv[1].name=A'
refuses 'a short grace period' 'at least 10 seconds longer' "${minimal[@]}" --set preStopSleepSeconds=25
refuses 'an ingress without a host' 'ingress.hosts' "${minimal[@]}" --set ingress.enabled=true
refuses 'a route without a gateway' 'httpRoute.parentRefs' "${minimal[@]}" --set httpRoute.enabled=true

contains 'encodes the database user and name' \
  'postgres://plot%20gres%40example@postgres.example.com:5433/plot%2Fgres?sslmode=verify-full&sslrootcert=%2Fetc%2Fplotgres%2Fdatabase-ca%2Fca.crt' "${full[@]}"
contains 'puts brackets around IPv6 addresses' '@[fd00::1]:5432/' "${minimal[@]}" --set database.url=,database.host=fd00::1
contains 'quotes the names of Secrets' 'key: "1"' "${minimal[@]}" --set database.url=,database.existingSecret.name=a --set-string database.existingSecret.key=1
contains 'writes large numbers in full' '"2000000"' "${full[@]}"
contains 'the port follows the listen address' 'containerPort: 9000' "${full[@]}"
contains 'pins the image by digest' 'plotgres:1.2.3@sha256:0123' "${full[@]}"

# Kubernetes refuses the limits of a rolling update with another strategy.
render "${minimal[@]}" --set strategy.type=Recreate,enabled=true >"$work/output"
if grep --quiet rollingUpdate "$work/output"; then fail 'Recreate has rollingUpdate'; else echo 'ok    renders Recreate'; fi

# As written by openssl, with a line break at the end.
echo "$key" >"$work/key"
contains 'reads the key from a file' "$(printf %s "$key" | base64)" --set database.host=postgres --set-file "encryptionKey.value=$work/key"

# Encoded in the Secret, and nowhere as they are.
render --set encryptionKey.value="$key" --set database.host=postgres,database.password=hunter2 >"$work/output"
if grep --quiet --fixed-strings -e "$key" -e hunter2 "$work/output"; then
  fail 'a secret value is readable outside of the Secret'
elif [[ $(grep --count --fixed-strings -e "$(printf hunter2 | base64)" -e "$(printf %s "$key" | base64)" "$work/output") != 2 ]]; then
  fail 'the Secret does not have both values'
else
  echo 'ok    secret values are only in the Secret'
fi

if ((failures > 0)); then
  echo "$failures checks failed"
  exit 1
fi
echo "All checks passed."
