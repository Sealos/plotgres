# Kubernetes

<!--
title: Install Plotgres on Kubernetes with Helm
description: Install Plotgres on Kubernetes with its Helm chart: a quick start, an example for production, every value, updates and how to remove it.
-->

The Helm chart installs Plotgres as a Deployment and a Service. You provide the PostgreSQL database (14 or later) where Plotgres keeps its own data, because the chart does not contain one. It needs Kubernetes 1.30 or later and Helm 3 or 4.

If you manage your cluster with Terraform, there is a [module](terraform.md) that installs this chart.

## Quick start

1. Create an encryption key and keep a copy outside the cluster. Plotgres encrypts the passwords of the databases you connect with it. Without it, you have to enter all of them again.

   ```sh
   openssl rand -base64 32
   ```

2. Put the address of the database and the key into a Secret. The address looks like `postgres://plotgres:PASSWORD@postgres.example.com:5432/plotgres?sslmode=require`. [Encode special characters](configuration.md#the-database-address) in the password, for example `@` as `%40`. This asks for both, so that they do not end up in the history of your shell:

   ```sh
   kubectl create namespace plotgres
   (printf 'Database address: ' >&2 && read -r url && printf 'Encryption key: ' >&2 && read -r key &&
     printf 'PLOTGRES_DATABASE_URL=%s\nPLOTGRES_ENCRYPTION_KEY=%s\n' "$url" "$key" |
     kubectl --namespace plotgres create secret generic plotgres --from-env-file /dev/stdin)
   ```

3. Install the chart. The public URL allows signing in without TLS at that address, for this first test.

   ```sh
   helm install plotgres oci://ghcr.io/sealos/charts/plotgres --namespace plotgres --wait \
     --set database.existingSecret.name=plotgres \
     --set encryptionKey.existingSecret.name=plotgres \
     --set settings.publicUrl=http://localhost:8080
   ```

4. Follow the notes that Helm prints: read the setup token from the log, forward port 8080 to the Service, and create the administrator at http://localhost:8080. [Getting started](getting-started.md) goes on from there. Its example database is only for the installation with Compose.

The database user must be able to create a schema in the database, or to create tables in one that [you made for it](configuration.md#the-schema). Do not use the same user for the databases you analyse, see [ADR 4](adr/0004-metadata-storage.md).

## Production example

An external PostgreSQL whose certificate is checked, two pods, and an ingress with TLS. Save it as `values.yaml` and add `--version` to the command, so that you choose when to upgrade:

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

If your PostgreSQL has a certificate from a public authority, leave out `sslRootCert`, `extraVolumes` and `extraVolumeMounts`.

## Behind an ingress or gateway

- **Give Plotgres a host name of its own**, or a path of one: with `settings.publicUrl: https://example.com/analytics`, the ingress and the route of the chart pass on only that path, and [two addresses for applications](reverse-proxy.md#below-a-path). Do not let the ingress take off the path. The health checks need no path. [What sharing a host means](security.md#other-applications-on-the-same-host).
- **Use TLS.** The session cookie is only sent over HTTPS. For plain HTTP, `settings.publicUrl` must be the `http://` address.
- **Set `settings.publicUrl`** if the proxy changes the `Host` header. Otherwise changes are refused as coming from another site. Setting it always does no harm.
- **Set `settings.trustedProxies`** to the addresses from which the ingress connects to the pods. Plotgres limits failed sign-ins for each client address. Without this setting everyone seems to have the address of the ingress, so one attacker can block sign-in for everyone. List only your proxies: anyone at a listed address can pretend to be someone else. Usually this is the network of the pods, so combine it with a network policy that admits only the ingress. Plotgres reads `X-Forwarded-For`, which the ingress must set or extend.
- With `service.type: LoadBalancer` and no proxy, set `service.externalTrafficPolicy: Local`, so that Plotgres sees the addresses of the clients.
- For the Gateway API use `httpRoute` in place of `ingress`. TLS is configured in the Gateway.

## Settings

Each setting of Plotgres has a value. Those you leave empty are not passed on, so the default of Plotgres applies.

| Value | Variable | Default | Meaning |
|---|---|---|---|
| `database.url`, `database.existingSecret` or `database.host` and the fields after it | `PLOTGRES_DATABASE_URL` | required | Database of Plotgres itself |
| `database.schema` | `PLOTGRES_DATABASE_SCHEMA` | `plotgres` | [Schema for the tables of Plotgres](configuration.md#the-schema), with any of the ways above to give the address |
| `encryptionKey.value` or `encryptionKey.existingSecret` | `PLOTGRES_ENCRYPTION_KEY` | required | 32 bytes in base64 |
| `encryptionKey.file` | `PLOTGRES_ENCRYPTION_KEY_FILE` | none | Path of a file with the key, in place of the two above |
| `previousEncryptionKeys.values` or `previousEncryptionKeys.existingSecret` | `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` | none | Keys that can still decrypt. In a Secret, separate them with commas |
| `previousEncryptionKeys.file` | `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE` | none | Path of a file with those keys |
| `settings.publicUrl` | `PLOTGRES_PUBLIC_URL` | none | Address where people open Plotgres. It can have [a path](reverse-proxy.md#below-a-path) |
| `settings.trustedProxies` | `PLOTGRES_TRUSTED_PROXIES` | none | Addresses or networks whose `X-Forwarded-For` is believed |
| `settings.allowedHosts` | `PLOTGRES_ALLOWED_HOSTS` | every host | Host names, addresses and networks that connections may go to. [Some addresses](configuration.md#allowed-hosts) have to be listed or are always refused |
| `settings.databaseConnections` | `PLOTGRES_DATABASE_CONNECTIONS` | 20 | [Connections](configuration.md#connections-to-the-database-of-plotgres) of one pod to the database of Plotgres |
| `settings.exportMaxRows` | `PLOTGRES_EXPORT_MAX_ROWS` | 1000000 | Rows in one export, as CSV or to Excel |
| `settings.exportMaxMegabytes` | `PLOTGRES_EXPORT_MAX_MEGABYTES` | 1000 | Size of the data in one export |
| `settings.historyDays` | `PLOTGRES_HISTORY_DAYS` | 90 | Days that the history of queries is kept |
| `settings.historyMaxRows` | `PLOTGRES_HISTORY_MAX_ROWS` | 500000 | Queries that the history has at most |
| `settings.auditDays` | `PLOTGRES_AUDIT_DAYS` | 365 | Days that the audit log is kept |
| `settings.resultMaxMegabytes` | `PLOTGRES_RESULT_MAX_MEGABYTES` | 10 | Size of one [stored result](configuration.md#stored-results), as it is stored, so compressed |
| `settings.resultTotalMegabytes` | `PLOTGRES_RESULT_TOTAL_MEGABYTES` | 1000 | Size of all stored results together. The oldest are deleted first |
| `settings.resultDays` | `PLOTGRES_RESULT_DAYS` | 35 | Days that a stored result is kept, unless a newer one replaces it |
| `settings.schedulesPerUser` | `PLOTGRES_SCHEDULES_PER_USER` | 50 | Scheduled questions that one person can have |
| `settings.alertsPerUser` | `PLOTGRES_ALERTS_PER_USER` | 20 | Alerts that one person can have |
| `settings.versionDays` | `PLOTGRES_VERSION_DAYS` | 365 | Days that an earlier version of a question or a dashboard is kept, from when it was replaced |
| `settings.versionMaxCount` | `PLOTGRES_VERSION_MAX_COUNT` | 100 | Earlier versions of each question and each dashboard |
| `settings.secretsDirectory` | `PLOTGRES_SECRETS_DIRECTORY` | none | Path in the container of a directory with secrets that [files with connections](files.md#secrets) can name, see `extraVolumes` |
| `settings.reportsPerUser` | `PLOTGRES_REPORTS_PER_USER` | 20 | Scheduled reports that one person can have |
| `settings.mapTilesUrl` | `PLOTGRES_MAP_TILES_URL` | none | Server for the pictures [below maps](configuration.md#maps), for example `https://tiles.example.com/{z}/{x}/{y}.png` |
| `settings.mapAttribution` | `PLOTGRES_MAP_ATTRIBUTION` | none | Who made these pictures. Needed with the setting above |
| `settings.publicLinks` | `PLOTGRES_PUBLIC_LINKS` | an administrator decides, off at first | `true` allows [public links](sharing.md) of dashboards, `false` forbids them |
| `settings.signedEmbedding` | `PLOTGRES_SIGNED_EMBEDDING` | an administrator decides, off at first | `true` allows other sites to show dashboards [with signed tokens](embedding.md), `false` forbids it |
| `settings.embedOrigins` | `PLOTGRES_EMBED_ORIGINS` | an administrator decides, none at first | List of sites that may show dashboards in a frame, or `[none]` |
| `settings.apiTokens` | `PLOTGRES_API_TOKENS` | an administrator decides, off at first | `true` allows access tokens for [the API](public-api.md), `false` forbids them |
| `settings.apiTokenMaxDays` | `PLOTGRES_API_TOKEN_MAX_DAYS` | an administrator decides, 90 at first | After how many days a new token expires at the latest |
| `settings.apiTokenSignInDays` | `PLOTGRES_API_TOKEN_SIGN_IN_DAYS` | an administrator decides, 30 at first | After how many days without a sign-in the tokens of people without a password, or with something from a group, pause. 0 turns it off, except for the time that administrators chose for groups |
| `settings.mcp` | `PLOTGRES_MCP` | an administrator decides, off at first | `true` allows the [MCP server](public-api.md#the-mcp-server), `false` forbids it |
| `settings.mcpApplicationHosts` | `PLOTGRES_MCP_APPLICATION_HOSTS` | an administrator decides, none at first | List of hosts whose applications people can [connect by signing in](public-api.md#connect-by-signing-in), such as `claude.ai`, or `[none]`. Needs `settings.publicUrl` |
| `settings.logLevel` | `PLOTGRES_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `settings.listenAddress` | `PLOTGRES_LISTEN_ADDRESS` | `:8080` | Port in the container. Only for all addresses, as `:8080`, `0.0.0.0:8080` or `[::]:8080`, because Kubernetes has to reach it |
| `signIn.passwords` | `PLOTGRES_PASSWORD_SIGN_IN` | true | `false` turns off passwords |
| `signIn.requireSecondFactor` | `PLOTGRES_REQUIRE_SECOND_FACTOR` | an administrator decides, off at first | `true` asks everyone who signs in with a password for [two-factor authentication](security.md#two-factor-authentication-2fa) too |
| `signIn.oidc.issuer` | `PLOTGRES_OIDC_ISSUER` | none | Address of the provider |
| `signIn.oidc.clientId` | `PLOTGRES_OIDC_CLIENT_ID` | none | Client ID |
| `signIn.oidc.clientSecret` or `signIn.oidc.existingSecret` | `PLOTGRES_OIDC_CLIENT_SECRET` | none | Client secret |
| `signIn.oidc.clientSecretFile` | `PLOTGRES_OIDC_CLIENT_SECRET_FILE` | none | Path of a file with it, in place of the two above |
| `signIn.oidc.name` | `PLOTGRES_OIDC_NAME` | single sign-on | Name on the button |
| `signIn.oidc.allowedDomains` | `PLOTGRES_OIDC_ALLOWED_DOMAINS` | everyone | Domains whose people can sign in |
| `signIn.oidc.defaultRole` | `PLOTGRES_OIDC_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time |
| `signIn.oidc.groupsClaim` | `PLOTGRES_OIDC_GROUPS_CLAIM` | none | Claim with [the groups](sign-in.md#groups) of a person, such as `groups` or `/realm_access/roles` |
| `signIn.oidc.groupsScope` | `PLOTGRES_OIDC_GROUPS_SCOPE` | none | Scope that the provider needs for that |
| `signIn.oidc.viewerGroups` | `PLOTGRES_OIDC_VIEWER_GROUPS` | none | Groups whose people are viewers |
| `signIn.oidc.editorGroups` | `PLOTGRES_OIDC_EDITOR_GROUPS` | none | Groups whose people are editors |
| `signIn.oidc.administratorGroups` | `PLOTGRES_OIDC_ADMINISTRATOR_GROUPS` | none | Groups whose people are administrators |
| `signIn.oidc.administratorsFromGroups` | `PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS` | false | `true` lets groups make administrators |
| `signIn.google.clientId` | `PLOTGRES_GOOGLE_CLIENT_ID` | none | Client ID |
| `signIn.google.clientSecret` or `signIn.google.existingSecret` | `PLOTGRES_GOOGLE_CLIENT_SECRET` | none | Client secret |
| `signIn.google.clientSecretFile` | `PLOTGRES_GOOGLE_CLIENT_SECRET_FILE` | none | Path of a file with it, in place of the two above |
| `signIn.google.allowedDomains` | `PLOTGRES_GOOGLE_ALLOWED_DOMAINS` | everyone | Domains whose people can sign in |
| `signIn.google.defaultRole` | `PLOTGRES_GOOGLE_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time |
| `signIn.microsoft.clientId` | `PLOTGRES_MICROSOFT_CLIENT_ID` | none | Client ID |
| `signIn.microsoft.clientSecret` or `signIn.microsoft.existingSecret` | `PLOTGRES_MICROSOFT_CLIENT_SECRET` | none | Client secret |
| `signIn.microsoft.clientSecretFile` | `PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE` | none | Path of a file with it, in place of the two above |
| `signIn.microsoft.tenants` | `PLOTGRES_MICROSOFT_TENANTS` | none | Directory (tenant) IDs. Required |
| `signIn.microsoft.allowedDomains` | `PLOTGRES_MICROSOFT_ALLOWED_DOMAINS` | everyone in the tenants | Domains whose people can sign in |
| `signIn.microsoft.defaultRole` | `PLOTGRES_MICROSOFT_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time |
| `signIn.microsoft.groupsClaim` | `PLOTGRES_MICROSOFT_GROUPS_CLAIM` | none | Claim with [the groups](sign-in.md#groups) of a person: `groups` or `roles` |
| `signIn.microsoft.viewerGroups` | `PLOTGRES_MICROSOFT_VIEWER_GROUPS` | none | Groups whose people are viewers |
| `signIn.microsoft.editorGroups` | `PLOTGRES_MICROSOFT_EDITOR_GROUPS` | none | Groups whose people are editors |
| `signIn.microsoft.administratorGroups` | `PLOTGRES_MICROSOFT_ADMINISTRATOR_GROUPS` | none | Groups whose people are administrators |
| `signIn.microsoft.administratorsFromGroups` | `PLOTGRES_MICROSOFT_ADMINISTRATORS_FROM_GROUPS` | false | `true` lets groups make administrators |
| `signIn.saml.metadataUrl` | `PLOTGRES_SAML_METADATA_URL` | none | Where a provider with SAML describes itself |
| `signIn.saml.metadataFile` | `PLOTGRES_SAML_METADATA_FILE` | none | Path of a file with the same, in place of the address |
| `signIn.saml.entityId` | `PLOTGRES_SAML_ENTITY_ID` | address of the metadata of Plotgres | What Plotgres is called at the provider |
| `signIn.saml.name` | `PLOTGRES_SAML_NAME` | single sign-on | Name on the button |
| `signIn.saml.emailAttribute` | `PLOTGRES_SAML_EMAIL_ATTRIBUTE` | `email` | Attribute with the email |
| `signIn.saml.nameAttribute` | `PLOTGRES_SAML_NAME_ATTRIBUTE` | `name` | Attribute with the name |
| `signIn.saml.idAttribute` | `PLOTGRES_SAML_ID_ATTRIBUTE` | the persistent NameID | Attribute by which people are known |
| `signIn.saml.allowedDomains` | `PLOTGRES_SAML_ALLOWED_DOMAINS` | everyone | Domains whose people can sign in |
| `signIn.saml.defaultRole` | `PLOTGRES_SAML_DEFAULT_ROLE` | none | `viewer` or `editor`, for people who sign in for the first time |
| `signIn.saml.groupsAttribute` | `PLOTGRES_SAML_GROUPS_ATTRIBUTE` | none | Attribute with [the groups](sign-in.md#groups) of a person |
| `signIn.saml.viewerGroups` | `PLOTGRES_SAML_VIEWER_GROUPS` | none | Groups whose people are viewers |
| `signIn.saml.editorGroups` | `PLOTGRES_SAML_EDITOR_GROUPS` | none | Groups whose people are editors |
| `signIn.saml.administratorGroups` | `PLOTGRES_SAML_ADMINISTRATOR_GROUPS` | none | Groups whose people are administrators |
| `signIn.saml.administratorsFromGroups` | `PLOTGRES_SAML_ADMINISTRATORS_FROM_GROUPS` | false | `true` lets groups make administrators |
| `smtp.host` | `PLOTGRES_SMTP_HOST` | none | Server that takes [email](configuration.md#email). Without it, Plotgres sends none. Also needs `settings.publicUrl` |
| `smtp.port` | `PLOTGRES_SMTP_PORT` | 587, or by `smtp.tls` | Its port |
| `smtp.tls` | `PLOTGRES_SMTP_TLS` | `starttls` | `starttls`, `tls` or `disable` |
| `smtp.from` | `PLOTGRES_SMTP_FROM` | required with a host | Address that the email comes from |
| `smtp.allowedDomains` | `PLOTGRES_SMTP_ALLOWED_DOMAINS` | every domain | Domains that email may go to |
| `smtp.username` | `PLOTGRES_SMTP_USERNAME` | none | User of the SMTP server |
| `smtp.password` or `smtp.passwordSecret` | `PLOTGRES_SMTP_PASSWORD` | none | Its password |
| `smtp.passwordFile` | `PLOTGRES_SMTP_PASSWORD_FILE` | none | Path of a file with the password, in place of the two above |
| `slack.webhookUrl` or `slack.webhookUrlSecret` | `PLOTGRES_SLACK_WEBHOOK_URL` | none | Address of an incoming webhook of [Slack](configuration.md#slack). Also needs `settings.publicUrl` |
| `slack.webhookUrlFile` | `PLOTGRES_SLACK_WEBHOOK_URL_FILE` | none | Path of a file with the address, in place of the two above |
| `slack.botToken` or `slack.botTokenSecret` | `PLOTGRES_SLACK_BOT_TOKEN` | none | Bot token of a Slack app, in place of a webhook. Also needs `settings.publicUrl` |
| `slack.botTokenFile` | `PLOTGRES_SLACK_BOT_TOKEN_FILE` | none | Path of a file with the token, in place of the two above |
| `slack.defaultChannel` | `PLOTGRES_SLACK_DEFAULT_CHANNEL` | required with a token | Channel that is suggested |
| `slack.channels` | `PLOTGRES_SLACK_CHANNELS` | only the default one | Other channels that may be used |
| `teams.webhooks` or `teams.webhooksSecret` | `PLOTGRES_TEAMS_WEBHOOKS` | none | Addresses of workflows in [Microsoft Teams](configuration.md#microsoft-teams), with their names. Also needs `settings.publicUrl` |
| `teams.webhooksFile` | `PLOTGRES_TEAMS_WEBHOOKS_FILE` | none | Path of a file with the list, in place of the two above |
| `webhooks.addresses` or `webhooks.addressesSecret` | `PLOTGRES_WEBHOOKS` | none | Addresses of [webhooks](configuration.md#webhooks), with their names. Also needs `settings.publicUrl` |
| `webhooks.addressesFile` | `PLOTGRES_WEBHOOKS_FILE` | none | Path of a file with the list, in place of the two above |
| `webhooks.signingSecrets` or `webhooks.signingSecretsSecret` | `PLOTGRES_WEBHOOK_SECRETS` | required with webhooks | What signs the messages, with the same names |
| `webhooks.signingSecretsFile` | `PLOTGRES_WEBHOOK_SECRETS_FILE` | none | Path of a file with the secrets, in place of the two above |
| `sqlHelp.provider` | `PLOTGRES_SQL_HELP_PROVIDER` | none | `anthropic` or `chat_completions`, for the [AI SQL assistant](configuration.md#ai-sql-assistant) |
| `sqlHelp.url` | `PLOTGRES_SQL_HELP_URL` | `https://api.anthropic.com` for `anthropic` | Address of the model. Required with `chat_completions` |
| `sqlHelp.model` | `PLOTGRES_SQL_HELP_MODEL` | required with a provider | Name of the model |
| `sqlHelp.key` or `sqlHelp.keySecret` | `PLOTGRES_SQL_HELP_KEY` | none | Key for the model |
| `sqlHelp.keyFile` | `PLOTGRES_SQL_HELP_KEY_FILE` | none | Path of a file with the key, in place of the two above |
| `sqlHelp.perUser` | `PLOTGRES_SQL_HELP_PER_USER` | 30 | Requests that one person can send in an hour |
| `sqlHelp.total` | `PLOTGRES_SQL_HELP_TOTAL` | 1000 | Requests that all people can send in a day |
| `sqlHelp.maxKilobytes` | `PLOTGRES_SQL_HELP_MAX_KILOBYTES` | 40 | Size of one request |
| `sqlHelp.timeoutSeconds` | `PLOTGRES_SQL_HELP_TIMEOUT_SECONDS` | 120 | Seconds that an answer can take |
| `dueWork.mode` | `PLOTGRES_DUE_WORK` | `background` | `route` or `off`, if Plotgres must not run [schedules](configuration.md#due-work) by itself |
| `dueWork.cronSecret` or `dueWork.cronSecretSecret` | `PLOTGRES_CRON_SECRET` | required with `route` | What a caller of the route sends |
| `dueWork.cronSecretFile` | `PLOTGRES_CRON_SECRET_FILE` | none | Path of a file with the secret, in place of the two above |
| `dueWork.cronSeconds` | `PLOTGRES_CRON_SECONDS` | 50 | Seconds that one call can take |

[values.yaml](../charts/plotgres/values.yaml) explains every other value: image, resources, scheduling, security, service and so on. A misspelled value is an error.

For other environment variables use `extraEnv`, which takes values and references to Secrets and ConfigMaps, or `extraEnvFrom`, which loads all their keys:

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

`extraEnv` refuses the variables in the table above. `extraEnvFrom` cannot be checked, so make sure that it does not contain them: a value that is set wins, but one that is empty does not, and the chart would not know the port of a `PLOTGRES_LISTEN_ADDRESS` from there.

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

If `networkPolicy.egress` is set, it must also allow the SMTP server and its port.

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

For a webhook, set only `slack.webhookUrlSecret`. A provider with SAML needs no secret. If it has no address for its metadata, put the file into a ConfigMap:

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

If `networkPolicy.egress` is set, it must also allow port 443 to `slack.com` and `hooks.slack.com`. A NetworkPolicy knows no names and Slack has no fixed addresses, so that means port 443 to every public address. The same holds for Microsoft Teams, and for a webhook its own host and port.

### Outgoing connections

Without `networkPolicy.egress`, Plotgres can connect to everything. If you set it, it must allow the database of Plotgres, those that you connect, and what you use of these:

| What | Port |
|---|---|
| The server of an [SSH tunnel](security.md#ssh-tunnels), in place of the database behind it | 22, or the one that you enter |
| The hosts of [applications that people connect by signing in](public-api.md#connect-by-signing-in), such as `claude.ai` | 443, or the one after the host |
| Metabase or Redash, during [an import](import.md) | That of its address |
| The model for the [AI SQL assistant](configuration.md#ai-sql-assistant) | That of its address: 443 for Anthropic |
| [Email](#email), [Slack, Microsoft Teams and webhooks](#slack), and [sign-in providers](#sign-in-providers) | See there |

### Secrets

Values such as `encryptionKey.value` are for trying things out. The chart puts them into a Secret of its own, called `plotgres-values` for a release called `plotgres`, but Helm also stores them with the release, and they end up in your shell history or repository. Prefer Secrets of your own.

Pods restart when a value of the chart changes, including those in its own Secret. Helm cannot see changes in your Secrets and ConfigMaps, so restart the pods after changing one:

```sh
kubectl --namespace plotgres rollout restart deployment/plotgres
```

### Sign-in providers

[Sign-in providers](sign-in.md) explains what to register at Google, Microsoft or another provider. Put the client secret into a Secret of yours, and name it:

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

If `networkPolicy.egress` is set, it must also allow port 443 to the provider.

### Number of pods

Use two to survive the loss of a node. There is no autoscaling: PostgreSQL does the heavy work, so more pods do not make queries faster. Each pod opens its own connections to your databases, and counts failed sign-ins on its own, so more pods also mean weaker limits.

## Upgrades

```sh
helm upgrade plotgres oci://ghcr.io/sealos/charts/plotgres --namespace plotgres --version VERSION --values values.yaml
```

The chart and Plotgres have the same version. Read the [release notes](https://github.com/Sealos/plotgres/releases) and back up the database first.

- The new version changes the database when it starts. One pod does it while the others wait. The new pod receives requests only when it has finished, however long that takes.
- The old pods serve requests until then, already with the changed database. If release notes say that this does not work, set `strategy.type` to `Recreate` for that upgrade. Plotgres is then unavailable during it.
- **The version that adds folders, personal items and the archive is such a version.** Pods of the version before do not know them. While both run, the old ones show private items to everyone who may use the connection, show what is in the archive, and delete permanently. Set `strategy.type` to `Recreate` for this upgrade.
- The version that adds [access tokens](public-api.md) also requires that you stop the old version first, so use `Recreate` for it too.
- **Version 0.4.0**: use `Recreate` for this upgrade too. While both versions run, a pod of 0.3.0 fails to save a new text on a dashboard, with an error, and does not ask for a [second factor](security.md#two-factor-authentication-2fa) that someone has just set up. Reading, running and saving questions works in both. It is over when the last old pod has stopped.
- **Version 0.5.0**: use `Recreate` once more. A pod of 0.4.1 does not know cohorts and lookup tables. Questions with them are wrong there or fail, and one with cohorts loses them when someone saves it there.
- **Version 0.6.0**: use `Recreate` for it as well. A pod of 0.5.0 does not have its new tables and columns: it does not know funnels, gauges, box plots and maps of regions. Questions with them are wrong there or fail, and one with box plots loses them when somebody saves it there. It also lets somebody whose account came from [a file](files.md) choose a password without an invitation.
- If it takes longer than `progressDeadlineSeconds` or the `--timeout` of Helm, the upgrade is reported as failed but continues. Follow it with `kubectl logs`. Do not use `--atomic` or `--rollback-on-failure`, which would go back to the old version halfway.
- **You cannot go back** to an older version with `helm rollback` once the database has changed. Restore the backup, then install the old version.

## Replace the encryption key

Do it in this order, so that at every moment each pod, including one that Kubernetes happens to restart, can read everything that is encrypted. **The old key has to stay until step 5 says that nothing needs it.** The example uses the Secret of the quick start.

1. Create a new key and keep a copy outside the cluster. Run [this query](security.md#what-still-needs-the-old-key) in the database of Plotgres. If it shows more than one key, an older one is [still needed](security.md#replace-the-key) too.
2. Add the old and the new key as previous keys, which can only decrypt. First look whether there are some already, because the next command replaces the whole list. If `previousEncryptionKeys` names another Secret, use that one in both commands:

   ```sh
   kubectl --namespace plotgres get secret plotgres \
     --output go-template='{{with index .data "PLOTGRES_PREVIOUS_ENCRYPTION_KEYS"}}{{base64decode .}}{{"\n"}}{{end}}'
   ```

   If this prints keys, write them after the new one, also separated by commas:

   ```sh
   kubectl --namespace plotgres patch secret plotgres --patch \
     '{"stringData": {"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS": "OLD KEY,NEW KEY"}}'
   ```

   Set `previousEncryptionKeys.existingSecret.name` to `plotgres` and run `helm upgrade`. If it was set already, restart the pods as shown [above](#secrets) instead. Wait until all pods are replaced.

3. Now make the new key the current one, and restart the pods:

   ```sh
   kubectl --namespace plotgres patch secret plotgres --patch \
     '{"stringData": {"PLOTGRES_ENCRYPTION_KEY": "NEW KEY"}}'
   kubectl --namespace plotgres rollout restart deployment/plotgres
   kubectl --namespace plotgres rollout status deployment/plotgres
   ```

4. Bring everything over to the new key:
   - Open each connection in Plotgres and save it. This encrypts its password, its other keys, and the key with which a database [checks who runs a query](security.md#let-the-database-check-it).
   - Under **Settings**, save Slack, and each address for Microsoft Teams and webhooks with **Change** and **Save**, if they were entered there.
   - Everybody with a [second factor](security.md#two-factor-authentication-2fa) has to sign in once with a code from their app.
   - [Replace the keys of other sites](embedding.md#stop-it) that show your dashboards. Saving does not help for them.
5. **Check that nothing needs an older key any more**, with [the same query](security.md#what-still-needs-the-old-key). Go on when only one key is left: that of the connections that you just saved. This can take weeks, until the last person has signed in. [Some second factors](security.md#second-factors-that-stay-with-the-old-key) may stay, and an administrator can reset others.
6. Remove the old key: set `previousEncryptionKeys.existingSecret.name` to empty again, run `helm upgrade`, and delete `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS` from the Secret. If something still needed it, see [what stops working](security.md#if-the-old-key-is-removed-too-early): connections, Slack, Microsoft Teams, webhooks, second factors and other sites. Add the old key again then.

**If somebody may have seen the old key**, new encryption is not enough: [make new what it protected](security.md#if-somebody-may-have-seen-the-old-key), such as the passwords of the databases.

## Uninstall

`helm uninstall plotgres --namespace plotgres` removes everything the chart created, including the encryption key if you gave it as a value. Your own Secrets and the database stay.
