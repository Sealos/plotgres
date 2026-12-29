#!/usr/bin/env bash
# Checks the Helm chart without a cluster: lint, templates and error messages.
# usage: scripts/lint-chart.sh
set -euo pipefail

chart=$(cd "$(dirname "$0")/../charts/plotgres" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/plotgres-chart.XXXXXX")
trap 'rm -rf "$work"' EXIT
# Nothing here needs a cluster. This file does not exist, so none can be reached.
# shellcheck disable=SC2046 # One argument for each name.
unset $(compgen -e | grep -E '^(HELM_KUBE|KUBE)') HELM_NAMESPACE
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
sed -nE 's/^ *- name: (PGPASSWORD|PLOTGRES_[A-Z_]*)$/\1/p' "$work"/*.yaml | sort -u >"$work/rendered"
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
refuses 'a password in the public URL' 'without a password' "${minimal[@]}" --set settings.publicUrl=https://user:hunter2@host
refuses 'a query in the public URL' 'without a password' "${minimal[@]}" --set settings.publicUrl=https://host/a?b
refuses 'a public URL that goes up' 'without a password' "${minimal[@]}" --set settings.publicUrl=https://host/a/../b
below=("${minimal[@]}" --set 'settings.publicUrl=https://host:8443/team/analytics/,ingress.enabled=true,ingress.hosts={host},httpRoute.enabled=true,httpRoute.parentRefs[0].name=gateway')
contains 'an ingress below a path' '- path: /team/analytics' "${below[@]}"
contains 'an ingress for the descriptions below a path' '- path: /.well-known/oauth-authorization-server/team/analytics' "${below[@]}"
contains 'a route below a path' 'value: /team/analytics }' "${below[@]}"
contains 'an ingress at the root' '- path: /' "${full[@]}"
refuses 'a port that does not exist' 'from 1 to 65535' "${minimal[@]}" --set settings.listenAddress=:99999
refuses 'the Secret of the chart as an existing one' 'belongs to the chart' "${minimal[@]}" --set encryptionKey.value=,encryptionKey.existingSecret.name=release-plotgres-values
refuses 'a certificate authority that is not checked' 'needs database.sslMode' "${minimal[@]}" --set database.url=,database.host=postgres,database.sslRootCert=/ca.crt
refuses 'a TLS mode next to an address' 'used only with database.host' "${minimal[@]}" --set database.sslMode=verify-full
refuses 'a user next to an address' 'used only with database.host' "${minimal[@]}" --set database.user=other
refuses 'a reserved schema' 'database.schema must be' "${minimal[@]}" --set database.schema=pg_plotgres
refuses 'a schema that others use' 'database.schema must be' "${minimal[@]}" --set database.schema=public
refuses 'a schema with a long name' 'at most 63 bytes' "${minimal[@]}" --set database.schema="$(printf 'ö%.0s' {1..32})"
contains 'accepts a schema of 63 bytes' 'kind: Deployment' "${minimal[@]}" --set database.schema="$(printf 'a%.0s' {1..63})"
refuses 'a schema with a space at the end' 'start or end with a space' "${minimal[@]}" --set database.schema='reports '
refuses 'a schema that is a space' 'start or end with a space' "${minimal[@]}" --set database.schema=' '
refuses 'a schema with a line break' 'control characters' "${minimal[@]}" --set-json 'database.schema="a\nb"'
refuses 'a schema with $$' 'or $$' "${minimal[@]}" --set database.schema='a$$b'
contains 'keeps a variable in the name of the schema' 'value: "a$$(PLOTGRES_DATABASE_URL)"' "${minimal[@]}" --set database.schema='a$(PLOTGRES_DATABASE_URL)'
contains 'quotes the name of the schema' 'value: "My \"BI\" data"' "${full[@]}"
refuses 'a key name without a Secret' 'previousEncryptionKeys.existingSecret.key is used only' "${minimal[@]}" --set previousEncryptionKeys.existingSecret.key=old
refuses 'a node port of a ClusterIP' 'used only with service.type' "${minimal[@]}" --set service.nodePort=30000
refuses 'network rules that are off' 'restrict nothing' "${minimal[@]}" --set 'networkPolicy.ingressFrom[0].podSelector.matchLabels.a=b'
refuses 'a key with a slash as the file' 'not the key itself' "${minimal[@]}" --set encryptionKey.value=,encryptionKey.file=/hunter2AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
refuses 'previous keys with a slash as the file' 'not the key itself' "${minimal[@]}" --set previousEncryptionKeys.file="/hunter2AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\,$key"
refuses 'a loopback address' 'could not reach' "${minimal[@]}" --set settings.listenAddress=127.0.0.1:8080
refuses 'an invalid proxy network' 'trustedProxies' "${minimal[@]}" --set 'settings.trustedProxies={10.0.0.0/33}'
refuses 'an invalid allowed host' 'allowedHosts' "${minimal[@]}" --set 'settings.allowedHosts={10.0.0.256}'
refuses 'a probe that Kubernetes refuses' 'successThreshold' "${minimal[@]}" --set livenessProbe.successThreshold=2
refuses 'an unknown field of a network rule' 'namespaceselector' "${minimal[@]}" --set 'networkPolicy.enabled=true,networkPolicy.ingressFrom[0].namespaceselector.a=b'
refuses 'a misspelled setting' 'publicURL' "${minimal[@]}" --set settings.publicURL=https://plotgres.example.com
refuses 'an unknown value' 'autoscaling' "${minimal[@]}" --set autoscaling.enabled=true
refuses 'a history of no days' 'historyDays' "${minimal[@]}" --set settings.historyDays=0
refuses 'an unknown log level' 'logLevel' "${minimal[@]}" --set settings.logLevel=verbose
refuses 'a setting in extraEnv' 'Use the value settings.logLevel instead' "${minimal[@]}" --set 'extraEnv[0].name=PLOTGRES_LOG_LEVEL,extraEnv[0].value=debug'
refuses 'a variable twice in extraEnv' 'contains A twice' "${minimal[@]}" --set 'extraEnv[0].name=A,extraEnv[1].name=A'
refuses 'a client secret as the file' 'not the secret itself' "${minimal[@]}" --set settings.publicUrl=https://host,signIn.google.clientId=a,signIn.google.clientSecretFile=hunter2
refuses 'two client secrets' 'only one of signIn.google.clientSecret' "${minimal[@]}" --set settings.publicUrl=https://host,signIn.google.clientId=a,signIn.google.clientSecret=hunter2,signIn.google.existingSecret.name=a
refuses 'a provider without a client' 'signIn.google also needs clientId' "${minimal[@]}" --set settings.publicUrl=https://host,signIn.google.clientSecret=hunter2
refuses 'a provider without a secret' 'signIn.google needs one of clientSecret' "${minimal[@]}" --set settings.publicUrl=https://host,signIn.google.clientId=a
refuses 'a provider without the public URL' 'signIn.google also needs settings.publicUrl' "${minimal[@]}" --set signIn.google.clientId=a,signIn.google.clientSecret=hunter2
refuses 'administrators by default' 'defaultRole' "${minimal[@]}" --set signIn.google.defaultRole=administrator
refuses 'metadata of SAML twice' 'only one of signIn.saml.metadataUrl' "${minimal[@]}" --set settings.publicUrl=https://host,signIn.saml.metadataUrl=https://hunter2,signIn.saml.metadataFile=/a
refuses 'SAML without metadata' 'signIn.saml do nothing' "${minimal[@]}" --set settings.publicUrl=https://host,signIn.saml.name=a
refuses 'SAML without the public URL' 'signIn.saml also needs settings.publicUrl' "${minimal[@]}" --set signIn.saml.metadataUrl=https://a
refuses 'two groups as one' 'viewerGroups' "${minimal[@]}" --set 'signIn.oidc.viewerGroups={a;b}'
contains 'keeps the commas of a group' 'value: "cn=readers,ou=groups;Data $$(TEAM)"' "${full[@]}"
refuses 'every tenant' 'tenants' "${minimal[@]}" --set 'signIn.microsoft.tenants={common}'
refuses 'a short grace period' 'at least 10 seconds longer' "${minimal[@]}" --set preStopSleepSeconds=25
refuses 'an ingress without a host' 'ingress.hosts' "${minimal[@]}" --set ingress.enabled=true
refuses 'a route without a gateway' 'httpRoute.parentRefs' "${minimal[@]}" --set httpRoute.enabled=true

mail=("${minimal[@]}" --set settings.publicUrl=https://plotgres.example.com,smtp.host=smtp.example.com,smtp.from=plotgres@example.com)
refuses 'settings of email without a host' 'without smtp.host' "${minimal[@]}" --set smtp.from=plotgres@example.com
refuses 'an address as the SMTP host' 'only a host name' "${mail[@]}" --set smtp.host=smtp://user:hunter2@host
refuses 'an SMTP host with a port' 'smtp.port' "${mail[@]}" --set smtp.host=smtp.example.com:587
contains 'works without the values of email' 'kind: Deployment' "${minimal[@]}" --set smtp=null
refuses 'email without a sender' 'needs smtp.from' "${mail[@]}" --set smtp.from=
refuses 'email without a public URL' 'needs settings.publicUrl' "${mail[@]}" --set settings.publicUrl=
refuses 'an SMTP password without a user' 'belong together' "${mail[@]}" --set smtp.password=hunter2
refuses 'an SMTP user without a password' 'belong together' "${mail[@]}" --set smtp.username=plotgres
refuses 'two SMTP passwords' 'only one of smtp.password' "${mail[@]}" --set smtp.username=plotgres,smtp.password=hunter2,smtp.passwordFile=/run/smtp
refuses 'an SMTP password as the file' 'absolute path' "${mail[@]}" --set smtp.username=plotgres,smtp.passwordFile=hunter2
refuses 'an SMTP password without encryption' 'without encryption' "${mail[@]}" --set smtp.username=plotgres,smtp.password=hunter2,smtp.tls=disable
refuses 'an unknown TLS mode of SMTP' 'smtp' "${mail[@]}" --set smtp.tls=prefer
contains 'puts the SMTP password into the Secret' "PLOTGRES_SMTP_PASSWORD: $(printf hunter2 | base64)" "${mail[@]}" --set smtp.username=plotgres,smtp.password=hunter2

slack=("${minimal[@]}" --set settings.publicUrl=https://plotgres.example.com,slack.botToken=xoxb-hunter2,slack.defaultChannel=alerts)
webhook=("${minimal[@]}" --set settings.publicUrl=https://plotgres.example.com,slack.webhookUrl=https://hooks.slack.com/services/T/B/hunter2)
contains 'works without the values of Slack' 'kind: Deployment' "${minimal[@]}" --set slack=null
contains 'puts the Slack token into the Secret' "PLOTGRES_SLACK_BOT_TOKEN: $(printf xoxb-hunter2 | base64)" "${slack[@]}"
contains 'puts the Slack webhook into the Secret' 'PLOTGRES_SLACK_WEBHOOK_URL: aHR0cHM6' "${webhook[@]}"
refuses 'a Slack token without a channel' 'needs slack.defaultChannel' "${slack[@]}" --set slack.defaultChannel=
refuses 'a Slack channel without a token' 'only work with a bot token' "${minimal[@]}" --set slack.defaultChannel=alerts
refuses 'Slack channels with a webhook' 'only work with a bot token' "${webhook[@]}" --set 'slack.channels={sales}'
refuses 'a Slack webhook next to a token' 'either a webhook or a bot token' "${slack[@]}" --set slack.webhookUrlFile=/run/slack
refuses 'two Slack tokens' 'only one of slack.botToken' "${slack[@]}" --set slack.botTokenFile=/run/slack
refuses 'two Slack webhooks' 'only one of slack.webhookUrl' "${webhook[@]}" --set slack.webhookUrlSecret.name=mine
refuses 'a Slack webhook at another host' 'hooks.slack.com' "${webhook[@]}" --set slack.webhookUrl=https://example.com/services/T/B/hunter2
refuses 'a Slack token of another kind' 'starts with xoxb-' "${slack[@]}" --set slack.botToken=xoxp-hunter2
refuses 'a Slack token as the file' 'absolute path' "${slack[@]}" --set slack.botToken=,slack.botTokenFile=xoxb-hunter2
refuses 'Slack without a public URL' 'needs settings.publicUrl' "${slack[@]}" --set settings.publicUrl=
help=("${minimal[@]}" --set sqlHelp.provider=anthropic,sqlHelp.model=made-up,sqlHelp.key=hunter2)
contains 'works without the values of the help with SQL' 'kind: Deployment' "${minimal[@]}" --set sqlHelp=null
contains 'puts the key for the model into the Secret' "PLOTGRES_SQL_HELP_KEY: $(printf hunter2 | base64)" "${help[@]}"
refuses 'a model without a provider' 'without sqlHelp.provider' "${help[@]}" --set sqlHelp.provider=
refuses 'an unknown provider of a model' 'sqlHelp' "${minimal[@]}" --set sqlHelp.provider=other
refuses 'a provider without a model' 'needs sqlHelp.model' "${help[@]}" --set sqlHelp.model=
refuses 'Anthropic without a key' 'needs one of sqlHelp.key' "${help[@]}" --set sqlHelp.key=
refuses 'chat completions without an address' 'needs sqlHelp.url' "${help[@]}" --set sqlHelp.provider=chat_completions
refuses 'an address of a model with a password' 'without a password' "${help[@]}" --set sqlHelp.url=https://me:hunter2@host
refuses 'two keys for a model' 'only one of sqlHelp.key' "${help[@]}" --set sqlHelp.keyFile=/run/key
refuses 'a key for a model as the file' 'absolute path' "${help[@]}" --set sqlHelp.key=,sqlHelp.keyFile=hunter2
due=("${minimal[@]}" --set dueWork.mode=route,dueWork.cronSecret=0123456789hunter2)
contains 'works without the values of due work' 'kind: Deployment' "${minimal[@]}" --set dueWork=null
contains 'puts the secret of the route into the Secret' "PLOTGRES_CRON_SECRET: $(printf 0123456789hunter2 | base64)" "${due[@]}"
refuses 'a route without a secret' 'needs one of dueWork.cronSecret' "${due[@]}" --set dueWork.cronSecret=
refuses 'a secret without a route' 'without dueWork.mode route' "${due[@]}" --set dueWork.mode=
refuses 'a short secret of the route' 'at least 16' "${due[@]}" --set dueWork.cronSecret=hunter2
refuses 'the secret of the route as the file' 'absolute path' "${due[@]}" --set dueWork.cronSecret=,dueWork.cronSecretFile=hunter2
list='Sales=https://example.com/hunter2'
hooks=("${minimal[@]}" --set settings.publicUrl=https://plotgres.example.com --set-string "teams.webhooks=$list,webhooks.addresses=$list,webhooks.signingSecrets=Sales=whsec_hunter2")
contains 'works without the values of Teams and webhooks' 'kind: Deployment' "${minimal[@]}" --set teams=null,webhooks=null
contains 'puts the addresses for Teams into the Secret' "PLOTGRES_TEAMS_WEBHOOKS: $(printf %s "$list" | base64)" "${hooks[@]}"
contains 'puts the signing secrets into the Secret' "PLOTGRES_WEBHOOK_SECRETS: $(printf Sales=whsec_hunter2 | base64)" "${hooks[@]}"
refuses 'webhooks without signing secrets' 'belong together' "${hooks[@]}" --set-string webhooks.signingSecrets=
refuses 'two lists for Teams' 'only one of teams.webhooks' "${hooks[@]}" --set teams.webhooksFile=/run/teams
refuses 'an address as the file' 'absolute path' "${hooks[@]}" --set-string "teams.webhooks=,teams.webhooksFile=$list"
refuses 'webhooks without a public URL' 'need settings.publicUrl' "${hooks[@]}" --set settings.publicUrl=
refuses 'two Slack channels as one' 'channels' "${slack[@]}" --set 'slack.channels={a b}'

# An upgrade with --reuse-values renders the new templates with the values of the old
# chart, so what is new is missing. A map that somebody then sets has only what they set.
old="$work/old"
cp -R "$chart" "$old"
cp "$(dirname "$0")/testdata/chart-0.1.0-values.yaml" "$old/values.yaml"
new=$chart
chart=$old
contains 'upgrades from 0.1.0 with --reuse-values' 'kind: Deployment' "${minimal[@]}"
contains 'then takes an SMTP server without a password' 'name: PLOTGRES_SMTP_FROM' "${mail[@]}"
contains 'then takes an SMTP password' "PLOTGRES_SMTP_PASSWORD: $(printf hunter2 | base64)" "${mail[@]}" --set smtp.username=plotgres,smtp.password=hunter2
contains 'then takes a Secret by its name' 'key: "PLOTGRES_SMTP_PASSWORD"' "${mail[@]}" --set smtp.username=plotgres,smtp.passwordSecret.name=mine
refuses 'then an SMTP user without a password' 'belong together' "${mail[@]}" --set smtp.username=plotgres
refuses 'then a sender without a host' 'without smtp.host' "${minimal[@]}" --set smtp.from=plotgres@example.com
contains 'then takes a Slack token' "PLOTGRES_SLACK_BOT_TOKEN: $(printf xoxb-hunter2 | base64)" "${slack[@]}"
contains 'then takes a Secret for Slack by its name' 'key: "PLOTGRES_SLACK_BOT_TOKEN"' "${slack[@]}" --set slack.botToken=,slack.botTokenSecret.name=mine
chart=$new

contains 'encodes the database user and name' \
  'postgres://plot%20gres%40example@postgres.example.com:5433/plot%2Fgres?sslmode=verify-full&sslrootcert=%2Fetc%2Fplotgres%2Fdatabase-ca%2Fca.crt' "${full[@]}"
contains 'puts brackets around IPv6 addresses' '@[fd00::1]:5432/' "${minimal[@]}" --set database.url=,database.host=fd00::1
contains 'quotes the names of Secrets' 'key: "1"' "${minimal[@]}" --set database.url=,database.existingSecret.name=a --set-string database.existingSecret.key=1
contains 'writes large numbers in full' '"2000000"' "${full[@]}"
contains 'writes a large history in full' '"3000000"' "${full[@]}"
contains 'sets the limits of stored results' '"5000"' "${full[@]}"
contains 'the port follows the listen address' 'containerPort: 9000' "${full[@]}"
contains 'pins the image by digest' 'plotgres:1.2.3@sha256:0123' "${full[@]}"

# helm upgrade --reuse-values takes the defaults of the old chart, and not the new ones.
for values in "$chart"/ci/reused/*.yaml; do
  version=$(basename "$values" .yaml)
  cp -R "$chart" "$work/reused"
  cp "$values" "$work/reused/values.yaml"
  current=$chart
  chart=$work/reused
  render "${minimal[@]}" >"$work/output"
  printf 'ok    renders with the values of %s\n' "$version"
  contains "sets a provider on top of the values of $version" 'name: PLOTGRES_GOOGLE_CLIENT_SECRET' "${minimal[@]}" \
    --set settings.publicUrl=https://host,signIn.google.clientId=a,signIn.google.clientSecret=b
  contains "names a Secret on top of the values of $version" 'key: "PLOTGRES_GOOGLE_CLIENT_SECRET"' "${minimal[@]}" \
    --set settings.publicUrl=https://host,signIn.google.clientId=a,signIn.google.existingSecret.name=b
  chart=$current
  rm -r "$work/reused"
done

# Kubernetes refuses the limits of a rolling update with another strategy.
render "${minimal[@]}" --set strategy.type=Recreate,enabled=true >"$work/output"
if grep --quiet rollingUpdate "$work/output"; then fail 'Recreate has rollingUpdate'; else echo 'ok    renders Recreate'; fi

# As written by openssl, with a line break at the end.
echo "$key" >"$work/key"
printf ' hunter2 \n' >"$work/password"
contains 'keeps the spaces of a password' "PGPASSWORD: $(printf ' hunter2 ' | base64)" "${minimal[@]}" --set database.url=,database.host=postgres --set-file "database.password=$work/password"
render "${minimal[@]}" --set-string podAnnotations.checksum/secret=mine --set commonLabels.team=data >"$work/output"
if grep --quiet 'checksum/secret: mine' "$work/output"; then fail 'podAnnotations replace the checksum'; else echo 'ok    keeps its own checksum'; fi
if [[ $(grep --count '^        team: data' "$work/output") == 1 ]]; then echo 'ok    labels the pods'; else fail 'commonLabels do not reach the pods'; fi
helm template 123 "$chart" --namespace 456 "${minimal[@]}" >"$work/output"
if grep --quiet --extended-regexp '(instance|namespace): [0-9]' "$work/output"; then fail 'a number as a name is not text'; else echo 'ok    quotes a release called 123'; fi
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
