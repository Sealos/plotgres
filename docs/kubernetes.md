# Kubernetes

<!--
title: Install Plotgres on Kubernetes with Helm
description: Install Plotgres on Kubernetes with its Helm chart: quick start, a production example, all settings, upgrades and replacing the encryption key.
-->

The Helm chart installs Plotgres as a Deployment and a Service. You need Kubernetes 1.30 or later, Helm 3 or 4, and a PostgreSQL database (14 or later) where Plotgres can keep its own data. The chart does not include a database.

If you manage your cluster with Terraform, use the [module](terraform.md) that installs this chart.

## Quick start

1. Create an encryption key and keep a copy outside the cluster. Plotgres encrypts database passwords and other stored credentials with it. If you lose the key, you have to enter them all again, and [some data cannot be recovered](security.md#if-the-old-key-is-removed-too-early).

   ```sh
   openssl rand -base64 32
   ```

2. Put the database URL and the key into a Secret. The URL looks like `postgres://plotgres:PASSWORD@postgres.example.com:5432/plotgres?sslmode=require`. [Encode special characters](configuration.md#the-database-address) in the password, for example `@` as `%40`. These commands prompt for both values, which keeps them out of your shell history:

   ```sh
   kubectl create namespace plotgres
   (printf 'Database address: ' >&2 && read -r url && printf 'Encryption key: ' >&2 && read -r key &&
     printf 'PLOTGRES_DATABASE_URL=%s\nPLOTGRES_ENCRYPTION_KEY=%s\n' "$url" "$key" |
     kubectl --namespace plotgres create secret generic plotgres --from-env-file /dev/stdin)
   ```

3. Install the chart. Setting the public URL to `http://localhost:8080` lets you sign in without TLS for this first test.

   ```sh
   helm install plotgres oci://ghcr.io/sealos/charts/plotgres --namespace plotgres --wait \
     --set database.existingSecret.name=plotgres \
     --set encryptionKey.existingSecret.name=plotgres \
     --set settings.publicUrl=http://localhost:8080
   ```

4. Follow the notes that Helm prints: read the setup token from the log, forward port 8080 to the Service, and create the administrator at http://localhost:8080. Then continue with [Getting started](getting-started.md). The example database mentioned there only comes with the Compose installation.

The database user must be able to create a schema, or to create tables in a schema that [you created for it](configuration.md#the-schema). Use a different user for the databases you analyse; [ADR 4](adr/0004-metadata-storage.md) explains why.

## Production example

This example runs two pods behind an ingress with TLS and verifies the certificate of the PostgreSQL server. It reads the Secret `plotgres`, which needs the database password under `password` and the encryption key under `PLOTGRES_ENCRYPTION_KEY`.

Save it as `values.yaml` and install the chart with `--values values.yaml` instead of the `--set` options from the quick start. Add `--version` as well, so that you decide when to upgrade.

```yaml
replicaCount: 2

# Fields need no encoding, and the password stays in its Secret.
database:
  host: postgres.example.com
  name: plotgres
  user: plotgres
  passwordSecret:
    name: plotgres
    key: password
  sslMode: verify-full
  sslRootCert: /etc/plotgres/database-ca/ca.crt
extraVolumes:
  - name: database-ca
    configMap:
      name: database-ca # kubectl create configmap database-ca --from-file ca.crt
extraVolumeMounts:
  - name: database-ca
    mountPath: /etc/plotgres/database-ca
    readOnly: true

encryptionKey:
  existingSecret:
    name: plotgres

settings:
  publicUrl: https://plotgres.example.com
  trustedProxies: [10.244.0.0/16] # The addresses of the ingress pods.

ingress:
  enabled: true
  className: nginx
  annotations:
    # Long queries and exports.
    nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"
  hosts: [plotgres.example.com]
  tls:
    - secretName: plotgres-tls
      hosts: [plotgres.example.com]

podDisruptionBudget:
  enabled: true
topologySpreadConstraints:
  - maxSkew: 1
    topologyKey: kubernetes.io/hostname
    whenUnsatisfiable: ScheduleAnyway

networkPolicy:
  enabled: true
  ingressFrom:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: ingress-nginx
```

If a public certificate authority signed your PostgreSQL certificate, leave out `sslRootCert`, `extraVolumes` and `extraVolumeMounts`.

## Behind an ingress or gateway

Use TLS, because the session cookie is only sent over HTTPS. Plain HTTP works only if `settings.publicUrl` is the `http://` address.

Set `settings.publicUrl` to the address that people open. If the proxy changes the `Host` header, this is required, because Plotgres otherwise rejects every change as a cross-site request.

Set `settings.trustedProxies` to the addresses from which the ingress connects to the pods. Plotgres limits failed sign-ins per client address, and without this setting everyone appears to have the address of the ingress, so one attacker can block sign-in for all users. The client address comes from `X-Forwarded-For`, which the ingress must set or extend.

List only your proxies, because anyone at a listed address can fake their client address. In most clusters you have to list the pod network, so add a network policy that only admits the ingress.

If you use `service.type: LoadBalancer` without a proxy, set `service.externalTrafficPolicy: Local` so that Plotgres sees the client addresses.

For the Gateway API, use `httpRoute` instead of `ingress`, and configure TLS in the Gateway.

Plotgres should have its own host name, because [other applications on the same host](security.md#other-applications-on-the-same-host) can act as the people who are signed in. If you have to share a host, include the path in the public URL, for example `settings.publicUrl: https://example.com/analytics`. The chart then forwards only that path and [two addresses under `/.well-known/`](reverse-proxy.md#below-a-path), which applications need to connect by signing in. Do not let the ingress strip the path. Health checks work without it.

## Settings

Every Plotgres setting has a value in the chart. The chart leaves out empty values, so the defaults of Plotgres apply.

| Value | Variable | Default | Meaning |
|---|---|---|---|
| `database.url`, `database.existingSecret` or `database.host` and the fields after it | `PLOTGRES_DATABASE_URL` | required | Database where Plotgres keeps its own data |
| `database.schema` | `PLOTGRES_DATABASE_SCHEMA` | `plotgres` | [Schema for the tables of Plotgres](configuration.md#the-schema). Works with all three ways to set the address |
| `encryptionKey.value` or `encryptionKey.existingSecret` | `PLOTGRES_ENCRYPTION_KEY` | required | 32 bytes in base64 |
| `encryptionKey.file` | `PLOTGRES_ENCRYPTION_KEY_FILE` | none | Path of a file with the key, instead of the two above |
| `previousEncryptionKeys.values` or `previousEncryptionKeys.existingSecret` | `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` | none | Older keys that can still decrypt. In a Secret, separate them with commas |
| `previousEncryptionKeys.file` | `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE` | none | Path of a file with those keys |
| `settings.publicUrl` | `PLOTGRES_PUBLIC_URL` | none | Address where people open Plotgres. It can include [a path](reverse-proxy.md#below-a-path) |
| `settings.trustedProxies` | `PLOTGRES_TRUSTED_PROXIES` | none | Addresses or networks whose `X-Forwarded-For` header is trusted |
| `settings.allowedHosts` | `PLOTGRES_ALLOWED_HOSTS` | every host | Host names, addresses and networks that connections may go to. [Some addresses](configuration.md#allowed-hosts) must be listed explicitly or are always refused |
| `settings.databaseConnections` | `PLOTGRES_DATABASE_CONNECTIONS` | 20 | Maximum number of [connections](configuration.md#connections-to-the-database-of-plotgres) from one pod to the database of Plotgres |
| `settings.exportMaxRows` | `PLOTGRES_EXPORT_MAX_ROWS` | 1000000 | Maximum rows in one CSV or Excel export |
| `settings.exportMaxMegabytes` | `PLOTGRES_EXPORT_MAX_MEGABYTES` | 1000 | Maximum size of the data in one export |
| `settings.historyDays` | `PLOTGRES_HISTORY_DAYS` | 90 | Days to keep the query history |
| `settings.historyMaxRows` | `PLOTGRES_HISTORY_MAX_ROWS` | 500000 | Maximum number of queries in the history |
| `settings.auditDays` | `PLOTGRES_AUDIT_DAYS` | 365 | Days to keep the audit log |
| `settings.resultMaxMegabytes` | `PLOTGRES_RESULT_MAX_MEGABYTES` | 10 | Maximum size of one [stored result](configuration.md#stored-results), compressed |
| `settings.resultTotalMegabytes` | `PLOTGRES_RESULT_TOTAL_MEGABYTES` | 1000 | Maximum size of all stored results together. The oldest are deleted first |
| `settings.resultDays` | `PLOTGRES_RESULT_DAYS` | 35 | Days to keep a stored result, unless a newer one replaces it |
| `settings.schedulesPerUser` | `PLOTGRES_SCHEDULES_PER_USER` | 50 | Maximum scheduled questions per person |
| `settings.alertsPerUser` | `PLOTGRES_ALERTS_PER_USER` | 20 | Maximum alerts per person |
| `settings.versionDays` | `PLOTGRES_VERSION_DAYS` | 365 | Days to keep an earlier version of a question or dashboard after it was replaced |
| `settings.versionMaxCount` | `PLOTGRES_VERSION_MAX_COUNT` | 100 | Maximum earlier versions kept for each question and dashboard |
| `settings.secretsDirectory` | `PLOTGRES_SECRETS_DIRECTORY` | none | Path in the container of a directory with secrets that [connection files](files.md#secrets) can refer to. Mount it with `extraVolumes` and `extraVolumeMounts` |
| `settings.reportsPerUser` | `PLOTGRES_REPORTS_PER_USER` | 20 | Maximum scheduled reports per person |
| `settings.mapTilesUrl` | `PLOTGRES_MAP_TILES_URL` | none | Tile server for the background of [maps](configuration.md#maps), for example `https://tiles.example.com/{z}/{x}/{y}.png` |
| `settings.mapAttribution` | `PLOTGRES_MAP_ATTRIBUTION` | none | Attribution for the map tiles. Required with `settings.mapTilesUrl` |
| `settings.publicLinks` | `PLOTGRES_PUBLIC_LINKS` | an administrator decides, off at first | `true` allows [public links](sharing.md) of dashboards, `false` forbids them |
| `settings.signedEmbedding` | `PLOTGRES_SIGNED_EMBEDDING` | an administrator decides, off at first | `true` allows other sites to embed dashboards [with signed tokens](embedding.md), `false` forbids it |
| `settings.embedOrigins` | `PLOTGRES_EMBED_ORIGINS` | an administrator decides, none at first | List of sites that may show dashboards in a frame, or `[none]` to forbid it |
| `settings.apiTokens` | `PLOTGRES_API_TOKENS` | an administrator decides, off at first | `true` allows access tokens for [the API](public-api.md), `false` forbids them |
| `settings.apiTokenMaxDays` | `PLOTGRES_API_TOKEN_MAX_DAYS` | an administrator decides, 90 at first | Maximum lifetime of a new token, in days |
| `settings.apiTokenSignInDays` | `PLOTGRES_API_TOKEN_SIGN_IN_DAYS` | an administrator decides, 30 at first | Days without a sign-in after which tokens pause, for people who have no password, or who get a role or access from a group. With 0, only the time limit that administrators set for groups applies |
| `settings.mcp` | `PLOTGRES_MCP` | an administrator decides, off at first | `true` allows the [MCP server](public-api.md#the-mcp-server), `false` forbids it |
| `settings.mcpApplicationHosts` | `PLOTGRES_MCP_APPLICATION_HOSTS` | an administrator decides, none at first | List of hosts whose applications people can [connect by signing in](public-api.md#connect-by-signing-in), such as `claude.ai`, or `[none]` to forbid it. Needs `settings.publicUrl` with `https://` |
| `settings.logLevel` | `PLOTGRES_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `settings.listenAddress` | `PLOTGRES_LISTEN_ADDRESS` | `:8080` | Port in the container, as `:8080`, `0.0.0.0:8080` or `[::]:8080`. Kubernetes has to reach it, so other addresses are refused |
| `signIn.passwords` | `PLOTGRES_PASSWORD_SIGN_IN` | true | `false` turns off sign-in with a password |
| `signIn.requireSecondFactor` | `PLOTGRES_REQUIRE_SECOND_FACTOR` | an administrator decides, off at first | `true` requires [two-factor authentication](security.md#two-factor-authentication-2fa) from everyone who signs in with a password |
| `signIn.oidc.issuer` | `PLOTGRES_OIDC_ISSUER` | none | Issuer URL of the provider |
| `signIn.oidc.clientId` | `PLOTGRES_OIDC_CLIENT_ID` | none | Client ID |
| `signIn.oidc.clientSecret` or `signIn.oidc.existingSecret` | `PLOTGRES_OIDC_CLIENT_SECRET` | none | Client secret |
| `signIn.oidc.clientSecretFile` | `PLOTGRES_OIDC_CLIENT_SECRET_FILE` | none | Path of a file with the client secret, instead of the two above |
| `signIn.oidc.name` | `PLOTGRES_OIDC_NAME` | single sign-on | Name on the button |
| `signIn.oidc.allowedDomains` | `PLOTGRES_OIDC_ALLOWED_DOMAINS` | everyone | Email domains that can sign in |
| `signIn.oidc.defaultRole` | `PLOTGRES_OIDC_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, an administrator has to add them first |
| `signIn.oidc.groupsClaim` | `PLOTGRES_OIDC_GROUPS_CLAIM` | none | Claim with a person's [groups](sign-in.md#groups), such as `groups` or `/realm_access/roles` |
| `signIn.oidc.groupsScope` | `PLOTGRES_OIDC_GROUPS_SCOPE` | none | Extra scope, if the provider needs one to send groups |
| `signIn.oidc.viewerGroups` | `PLOTGRES_OIDC_VIEWER_GROUPS` | none | Groups whose members are viewers |
| `signIn.oidc.editorGroups` | `PLOTGRES_OIDC_EDITOR_GROUPS` | none | Groups whose members are editors |
| `signIn.oidc.administratorGroups` | `PLOTGRES_OIDC_ADMINISTRATOR_GROUPS` | none | Groups whose members are administrators. Needs `signIn.oidc.administratorsFromGroups` |
| `signIn.oidc.administratorsFromGroups` | `PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS` | false | `true` allows groups to make people administrators |
| `signIn.google.clientId` | `PLOTGRES_GOOGLE_CLIENT_ID` | none | Client ID |
| `signIn.google.clientSecret` or `signIn.google.existingSecret` | `PLOTGRES_GOOGLE_CLIENT_SECRET` | none | Client secret |
| `signIn.google.clientSecretFile` | `PLOTGRES_GOOGLE_CLIENT_SECRET_FILE` | none | Path of a file with the client secret, instead of the two above |
| `signIn.google.allowedDomains` | `PLOTGRES_GOOGLE_ALLOWED_DOMAINS` | everyone | Google Workspace domains that can sign in |
| `signIn.google.defaultRole` | `PLOTGRES_GOOGLE_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, an administrator has to add them first |
| `signIn.microsoft.clientId` | `PLOTGRES_MICROSOFT_CLIENT_ID` | none | Client ID |
| `signIn.microsoft.clientSecret` or `signIn.microsoft.existingSecret` | `PLOTGRES_MICROSOFT_CLIENT_SECRET` | none | Client secret |
| `signIn.microsoft.clientSecretFile` | `PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE` | none | Path of a file with the client secret, instead of the two above |
| `signIn.microsoft.tenants` | `PLOTGRES_MICROSOFT_TENANTS` | none | Directory (tenant) IDs. Required for Microsoft |
| `signIn.microsoft.allowedDomains` | `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` | everyone in the tenants | Email domains that can sign in |
| `signIn.microsoft.defaultRole` | `PLOTGRES_MICROSOFT_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, an administrator has to add them first |
| `signIn.microsoft.groupsClaim` | `PLOTGRES_MICROSOFT_GROUPS_CLAIM` | none | Claim with a person's [groups](sign-in.md#groups): `groups` or `roles` |
| `signIn.microsoft.viewerGroups` | `PLOTGRES_MICROSOFT_VIEWER_GROUPS` | none | Groups whose members are viewers |
| `signIn.microsoft.editorGroups` | `PLOTGRES_MICROSOFT_EDITOR_GROUPS` | none | Groups whose members are editors |
| `signIn.microsoft.administratorGroups` | `PLOTGRES_MICROSOFT_ADMINISTRATOR_GROUPS` | none | Groups whose members are administrators. Needs `signIn.microsoft.administratorsFromGroups` |
| `signIn.microsoft.administratorsFromGroups` | `PLOTGRES_MICROSOFT_ADMINISTRATORS_FROM_GROUPS` | false | `true` allows groups to make people administrators |
| `signIn.saml.metadataUrl` | `PLOTGRES_SAML_METADATA_URL` | none | Metadata URL of the SAML provider |
| `signIn.saml.metadataFile` | `PLOTGRES_SAML_METADATA_FILE` | none | Path of a file with the metadata, instead of the URL |
| `signIn.saml.entityId` | `PLOTGRES_SAML_ENTITY_ID` | address of the metadata of Plotgres | Entity ID of Plotgres at the provider |
| `signIn.saml.name` | `PLOTGRES_SAML_NAME` | single sign-on | Name on the button |
| `signIn.saml.emailAttribute` | `PLOTGRES_SAML_EMAIL_ATTRIBUTE` | `email` | Attribute with the email |
| `signIn.saml.nameAttribute` | `PLOTGRES_SAML_NAME_ATTRIBUTE` | `name` | Attribute with the name |
| `signIn.saml.idAttribute` | `PLOTGRES_SAML_ID_ATTRIBUTE` | the persistent NameID | Attribute that identifies a person permanently |
| `signIn.saml.allowedDomains` | `PLOTGRES_SAML_ALLOWED_DOMAINS` | everyone | Email domains that can sign in |
| `signIn.saml.defaultRole` | `PLOTGRES_SAML_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time. Without it, an administrator has to add them first |
| `signIn.saml.groupsAttribute` | `PLOTGRES_SAML_GROUPS_ATTRIBUTE` | none | Attribute with a person's [groups](sign-in.md#groups) |
| `signIn.saml.viewerGroups` | `PLOTGRES_SAML_VIEWER_GROUPS` | none | Groups whose members are viewers |
| `signIn.saml.editorGroups` | `PLOTGRES_SAML_EDITOR_GROUPS` | none | Groups whose members are editors |
| `signIn.saml.administratorGroups` | `PLOTGRES_SAML_ADMINISTRATOR_GROUPS` | none | Groups whose members are administrators. Needs `signIn.saml.administratorsFromGroups` |
| `signIn.saml.administratorsFromGroups` | `PLOTGRES_SAML_ADMINISTRATORS_FROM_GROUPS` | false | `true` allows groups to make people administrators |
| `smtp.host` | `PLOTGRES_SMTP_HOST` | none | SMTP server for [email](configuration.md#email). Without it, Plotgres sends no email. Also needs `settings.publicUrl` |
| `smtp.port` | `PLOTGRES_SMTP_PORT` | 587, or by `smtp.tls` | Port of the SMTP server: 465 by default with `tls`, 25 with `disable` |
| `smtp.tls` | `PLOTGRES_SMTP_TLS` | `starttls` | `starttls`, `tls` or `disable` |
| `smtp.from` | `PLOTGRES_SMTP_FROM` | required with a host | Sender address |
| `smtp.allowedDomains` | `PLOTGRES_SMTP_ALLOWED_DOMAINS` | every domain | Domains that Plotgres may send email to |
| `smtp.username` | `PLOTGRES_SMTP_USERNAME` | none | Username for the SMTP server |
| `smtp.password` or `smtp.passwordSecret` | `PLOTGRES_SMTP_PASSWORD` | none | Password for the SMTP server |
| `smtp.passwordFile` | `PLOTGRES_SMTP_PASSWORD_FILE` | none | Path of a file with the password, instead of the two above |
| `slack.webhookUrl` or `slack.webhookUrlSecret` | `PLOTGRES_SLACK_WEBHOOK_URL` | none | URL of an incoming webhook in [Slack](configuration.md#slack). Also needs `settings.publicUrl` |
| `slack.webhookUrlFile` | `PLOTGRES_SLACK_WEBHOOK_URL_FILE` | none | Path of a file with the URL, instead of the two above |
| `slack.botToken` or `slack.botTokenSecret` | `PLOTGRES_SLACK_BOT_TOKEN` | none | Bot token of a Slack app, instead of a webhook. Also needs `settings.publicUrl` |
| `slack.botTokenFile` | `PLOTGRES_SLACK_BOT_TOKEN_FILE` | none | Path of a file with the token, instead of the two above |
| `slack.defaultChannel` | `PLOTGRES_SLACK_DEFAULT_CHANNEL` | required with a token | Channel that is suggested first |
| `slack.channels` | `PLOTGRES_SLACK_CHANNELS` | only the default one | Other channels that people can choose |
| `teams.webhooks` or `teams.webhooksSecret` | `PLOTGRES_TEAMS_WEBHOOKS` | none | Named URLs of workflows in [Microsoft Teams](configuration.md#microsoft-teams). Also needs `settings.publicUrl` |
| `teams.webhooksFile` | `PLOTGRES_TEAMS_WEBHOOKS_FILE` | none | Path of a file with the list, instead of the two above |
| `webhooks.addresses` or `webhooks.addressesSecret` | `PLOTGRES_WEBHOOKS` | none | Named URLs of [webhooks](configuration.md#webhooks). Also needs `settings.publicUrl` |
| `webhooks.addressesFile` | `PLOTGRES_WEBHOOKS_FILE` | none | Path of a file with the list, instead of the two above |
| `webhooks.signingSecrets` or `webhooks.signingSecretsSecret` | `PLOTGRES_WEBHOOK_SECRETS` | required with webhooks | Secrets that sign the messages, with the same names as the webhooks |
| `webhooks.signingSecretsFile` | `PLOTGRES_WEBHOOK_SECRETS_FILE` | none | Path of a file with the secrets, instead of the two above |
| `sqlHelp.provider` | `PLOTGRES_SQL_HELP_PROVIDER` | none | `anthropic` or `chat_completions`, for the [AI SQL assistant](configuration.md#ai-sql-assistant) |
| `sqlHelp.url` | `PLOTGRES_SQL_HELP_URL` | `https://api.anthropic.com` for `anthropic` | URL of the model API. Required with `chat_completions` |
| `sqlHelp.model` | `PLOTGRES_SQL_HELP_MODEL` | required with a provider | Name of the model |
| `sqlHelp.key` or `sqlHelp.keySecret` | `PLOTGRES_SQL_HELP_KEY` | none | API key for the model. Required with `anthropic` |
| `sqlHelp.keyFile` | `PLOTGRES_SQL_HELP_KEY_FILE` | none | Path of a file with the key, instead of the two above |
| `sqlHelp.perUser` | `PLOTGRES_SQL_HELP_PER_USER` | 30 | Maximum requests per person in an hour |
| `sqlHelp.total` | `PLOTGRES_SQL_HELP_TOTAL` | 1000 | Maximum requests from all people together in a day |
| `sqlHelp.maxKilobytes` | `PLOTGRES_SQL_HELP_MAX_KILOBYTES` | 40 | Maximum size of one request |
| `sqlHelp.timeoutSeconds` | `PLOTGRES_SQL_HELP_TIMEOUT_SECONDS` | 120 | Maximum time for an answer, in seconds |
| `dueWork.mode` | `PLOTGRES_DUE_WORK` | `background` | `route` or `off` if Plotgres shouldn't run [schedules](configuration.md#due-work) by itself |
| `dueWork.cronSecret` or `dueWork.cronSecretSecret` | `PLOTGRES_CRON_SECRET` | required with `route` | The secret that a caller of the route sends |
| `dueWork.cronSecretFile` | `PLOTGRES_CRON_SECRET_FILE` | none | Path of a file with the secret, instead of the two above |
| `dueWork.cronSeconds` | `PLOTGRES_CRON_SECONDS` | 50 | How many seconds one call can take |


[values.yaml](../charts/plotgres/values.yaml) documents all other values, such as the image, resources, scheduling, security and the Service. Helm reports an error if you misspell a value.

Use `extraEnv` to set other env variables, directly or from a key of a Secret or ConfigMap. `extraEnvFrom` loads every key of a Secret or ConfigMap:

```yaml
extraEnv:
  - name: GOMEMLIMIT
    value: 200MiB
  - name: PGSSLPASSWORD
    valueFrom:
      secretKeyRef: { name: client-certificate, key: password }
extraEnvFrom:
  - configMapRef: { name: plotgres-environment }
```

`extraEnv` refuses the variables in the table above. The chart cannot check what `extraEnvFrom` loads, so make sure that it contains none of them. They would apply wherever the value in the chart is empty, and with a different port in `PLOTGRES_LISTEN_ADDRESS`, Kubernetes could not reach Plotgres.

### Email

```yaml
settings:
  publicUrl: https://plotgres.example.com
smtp:
  host: smtp.example.com
  from: Plotgres <plotgres@example.com>
  username: plotgres
  passwordSecret:
    name: plotgres
    key: PLOTGRES_SMTP_PASSWORD
```

If you set `networkPolicy.egress`, allow the SMTP server and its port.

### Slack

```yaml
settings:
  publicUrl: https://plotgres.example.com
slack:
  botTokenSecret:
    name: plotgres
    key: PLOTGRES_SLACK_BOT_TOKEN
  defaultChannel: "#alerts"
```

For a webhook, set only `slack.webhookUrlSecret`.

If you set `networkPolicy.egress`, allow port 443 to `slack.com` and `hooks.slack.com`. A NetworkPolicy cannot match host names and Slack has no fixed addresses, so in practice you have to allow port 443 to all public addresses. The same goes for Microsoft Teams. For other webhooks, allow their host and port.

### Outgoing connections

By default, the chart does not restrict outgoing connections. To restrict them, set `networkPolicy.enabled: true` and list what is allowed in `networkPolicy.egress`: the database of Plotgres, the databases you connect, and whichever of these you use:

| What | Port |
|---|---|
| The server of an [SSH tunnel](security.md#ssh-tunnels), instead of the database behind it | 22, or the one that you enter |
| The hosts of [applications that people connect by signing in](public-api.md#connect-by-signing-in), such as `claude.ai` | 443, or the one after the host |
| Metabase or Redash, during [an import](import.md) | The port in its URL |
| The model for the [AI SQL assistant](configuration.md#ai-sql-assistant) | The port in its URL: 443 for Anthropic |
| [Email](#email), [Slack, Microsoft Teams and webhooks](#slack), and [sign-in providers](#sign-in-providers) | See those sections |

### Secrets

Use your own Secrets in production. Values such as `encryptionKey.value` are meant for trying things out: the chart puts them into its own Secret (`plotgres-values` for a release called `plotgres`), but Helm also stores them with the release, and they can end up in your shell history or repository.

`helm upgrade` replaces the pods when you change their settings, including a value in the chart's own Secret. Helm cannot see changes in your own Secrets and ConfigMaps, so restart the pods after you change one:

```sh
kubectl --namespace plotgres rollout restart deployment/plotgres
```

### Sign-in providers

[Sign-in providers](sign-in.md) explains what to register with Google, Microsoft or another provider. Put the client secret into a Secret and refer to it by name:

```sh
kubectl --namespace plotgres create secret generic plotgres-google --from-literal PLOTGRES_GOOGLE_CLIENT_SECRET='SECRET'
```

```yaml
settings:
  publicUrl: https://plotgres.example.com
signIn:
  google:
    clientId: 123-abc.apps.googleusercontent.com
    existingSecret:
      name: plotgres-google
    allowedDomains: [example.com]
    defaultRole: viewer
```

SAML needs no client secret. If your provider has no metadata URL, put the metadata file into a ConfigMap:

```sh
kubectl --namespace plotgres create configmap plotgres-saml --from-file metadata.xml
```

```yaml
settings:
  publicUrl: https://plotgres.example.com
signIn:
  saml:
    metadataFile: /etc/plotgres/saml/metadata.xml
    allowedDomains: [example.com]
extraVolumes:
  - name: saml
    configMap: { name: plotgres-saml }
extraVolumeMounts:
  - name: saml
    mountPath: /etc/plotgres/saml
    readOnly: true
```

If you set `networkPolicy.egress`, allow port 443 to the provider.

### Number of pods

To survive the loss of a node, run two pods on different nodes. The `topologySpreadConstraints` in the [production example](#production-example) ask Kubernetes to spread them, but still allow both on one node if there is no room elsewhere.

More pods do not make queries faster, because PostgreSQL does the heavy work, so the chart has no autoscaling. Each pod opens its own connections to your databases. It also counts failed sign-ins separately, so an attacker gets more attempts.

## Upgrades

Read the [release notes](https://github.com/Sealos/plotgres/releases) and back up the database of Plotgres first. The chart has the same version number as Plotgres.

Some versions must not run next to an older one. If you upgrade to or past [one of these](#versions-that-need-recreate), or the release notes ask for it, add `--set strategy.type=Recreate` to the command. Plotgres is then unavailable during the upgrade.

```sh
helm upgrade plotgres oci://ghcr.io/sealos/charts/plotgres --namespace plotgres --version VERSION --values values.yaml
```

The first new pod migrates the database while other new pods wait, and new pods receive requests only once the migration is done. With the default strategy, the old pods keep serving requests until they are replaced, so for a while they work with a database that has already changed.

You cannot go back with `helm rollback` once the database has changed. Restore the backup, then install the old version.

If the upgrade takes longer than `progressDeadlineSeconds` or Helm's `--timeout`, it is reported as failed but continues. Follow it with `kubectl logs`. Do not use `--atomic` or `--rollback-on-failure`, which would return to the old version halfway through.

### Versions that need Recreate

Without `Recreate`, old pods cause these problems until the last one has stopped:

- 0.3.0 added folders, personal items, the archive and [access tokens](public-api.md). Older pods show private items to everyone who may use the connection, show archived items, and delete items permanently instead of archiving them.
- 0.4.0 added [two-factor authentication](security.md#two-factor-authentication-2fa). Pods with 0.3.0 do not ask for a second factor that someone has just set up, and show an error when you save a new text on a dashboard. Reading, running and saving questions still works.
- 0.5.0 added cohorts and lookup tables. On pods with 0.4.1, questions that use them fail or show wrong results, and saving a question with cohorts removes the cohorts.
- 0.6.0 added funnels, gauges, box plots and region maps. On pods with 0.5.0, questions that use them fail or show wrong results, and saving a question with box plots removes the box plots. These pods also let someone whose account came from [a file](files.md) choose a password without an invitation.

## Replace the encryption key

Follow the steps in this order, so that every pod can read all encrypted data at any time, even if Kubernetes restarts one in between. **Keep the old key until step 5 shows that nothing needs it.** The commands use the Secret from the quick start.

1. Create a new key and keep a copy outside the cluster. Run [this query](security.md#what-still-needs-the-old-key) in the database of Plotgres. If it shows more than one key, an older one is [still needed](security.md#replace-the-key) too.
2. Add the old and the new key as previous keys, which are only used to decrypt. The patch below replaces the whole list, so check first whether it already has keys. If `previousEncryptionKeys` names another Secret, use that one in both commands:

   ```sh
   kubectl --namespace plotgres get secret plotgres \
     --output go-template='{{with index .data "PLOTGRES_PREVIOUS_ENCRYPTION_KEYS"}}{{base64decode .}}{{"\n"}}{{end}}'
   ```

   If this prints keys, add them after the new one, separated by commas:

   ```sh
   kubectl --namespace plotgres patch secret plotgres --patch \
     '{"stringData": {"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS": "OLD KEY,NEW KEY"}}'
   ```

   Set `previousEncryptionKeys.existingSecret.name` to `plotgres` and run `helm upgrade`. If it was already set, restart the pods as shown [above](#secrets) instead. Wait until all pods have been replaced.

3. Make the new key the current one and restart the pods:

   ```sh
   kubectl --namespace plotgres patch secret plotgres --patch \
     '{"stringData": {"PLOTGRES_ENCRYPTION_KEY": "NEW KEY"}}'
   kubectl --namespace plotgres rollout restart deployment/plotgres
   kubectl --namespace plotgres rollout status deployment/plotgres
   ```

4. Encrypt everything with the new key:
   - Open each connection in Plotgres and save it. This encrypts its password, its client and SSH keys, and the key with which a database [checks who runs a query](security.md#let-the-database-check-it).
   - Under **Settings**, save Slack and the AI SQL assistant. For each Microsoft Teams and webhook address, click **Change**, then **Save**. Skip whatever is set through the chart.
   - Everyone with a [second factor](security.md#two-factor-authentication-2fa) has to sign in once with a code from their app. A recovery code does not count.
   - [Replace the keys of other sites](embedding.md#stop-it) that embed your dashboards. Saving them again is not enough.

   Lookup tables are converted automatically when the pods start with the new key.
5. Run [the same query](security.md#what-still-needs-the-old-key) again until only the new key is left. It is the one listed with the connections you just saved. This can take weeks, because everyone with a second factor has to sign in first. If someone does not, an administrator can choose **Reset two-factor authentication** under **Users**. [Some second factors](security.md#second-factors-that-stay-with-the-old-key) may stay with the old key.
6. Remove the old key: set `previousEncryptionKeys.existingSecret.name` back to empty, run `helm upgrade`, and delete `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` from the Secret. If [something stops working](security.md#if-the-old-key-is-removed-too-early), such as connections, Slack, Microsoft Teams, webhooks, second factors, lookup tables or dashboards embedded in other sites, add the old key again. Keep a copy of it for as long as you have backups from before the change.

If someone may have seen the old key, replacing it is not enough. You also have to [change what it protected](security.md#if-somebody-may-have-seen-the-old-key), such as the database passwords.

## Uninstall

`helm uninstall plotgres --namespace plotgres` removes everything the chart created, including the encryption key if you set it as a value. Your own Secrets and the database stay.
