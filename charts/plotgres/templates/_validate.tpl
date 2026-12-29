{{/*
What the schema cannot check, or could only report by printing a secret value.
*/}}
{{- define "plotgres.validate" -}}
{{- with .Values.database }}
{{- $given := compact (list .url .existingSecret.name .host) | len }}
{{- if eq $given 0 }}
{{- fail "\n\nPlotgres needs a PostgreSQL database for its own data. Set database.existingSecret.name to a Secret with the key PLOTGRES_DATABASE_URL, or set database.url or database.host." }}
{{- else if gt $given 1 }}
{{- fail "\n\nSet only one of database.url, database.existingSecret.name and database.host." }}
{{- end }}
{{- if and .url (not (regexMatch "^postgres(ql)?://" .url)) }}
{{- fail "\n\ndatabase.url must start with postgres:// or postgresql://" }}
{{- end }}
{{- if and .password .passwordSecret.name }}
{{- fail "\n\nSet only one of database.password and database.passwordSecret.name." }}
{{- end }}
{{- if and (or .password .passwordSecret.name) (not .host) }}
{{- fail "\n\ndatabase.password and database.passwordSecret are used only with database.host. database.url and database.existingSecret contain the password themselves." }}
{{- end }}
{{- if and (or .sslMode .sslRootCert (ne (int .port) 5432) (ne .name "plotgres") (ne .user "plotgres")) (not .host) }}
{{- fail "\n\ndatabase.port, name, user, sslMode and sslRootCert are used only with database.host. With database.url or database.existingSecret, put them into the address, for example ?sslmode=verify-full&sslrootcert=/path" }}
{{- end }}
{{- if and .sslRootCert (not (has .sslMode (list "verify-ca" "verify-full"))) }}
{{- fail "\n\ndatabase.sslRootCert also needs database.sslMode verify-full, or verify-ca. In any other mode, Plotgres does not reliably check the certificate." }}
{{- end }}
{{- if and .host (not (regexMatch "^([A-Za-z0-9._-]+|\\[?[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*\\]?)$" .host)) }}
{{- fail "\n\ndatabase.host must be only a host name or address. The port goes into database.port, and a whole address into database.url." }}
{{- end }}
{{- if and .host (not (and .name .user)) }}
{{- fail "\n\ndatabase.host also needs database.name and database.user." }}
{{- end }}
{{- with .schema }}
{{- if or (hasPrefix "pg_" .) (has . (list "public" "information_schema")) (gt (len .) 63) }}
{{- fail "\n\ndatabase.schema must be the name of a schema only for Plotgres, with at most 63 bytes: not public or information_schema, and nothing that starts with pg_." }}
{{- end }}
{{- if or (ne (trim .) .) (regexMatch "\\p{Cc}" .) (contains "$$" .) }}
{{- fail "\n\ndatabase.schema must not start or end with a space, and must not contain control characters or $$." }}
{{- end }}
{{- end }}
{{- end }}

{{- with .Values.encryptionKey }}
{{- $given := compact (list .value .existingSecret.name .file) | len }}
{{- if eq $given 0 }}
{{- fail "\n\nPlotgres needs a key to encrypt the passwords of the databases you connect. The chart does not generate one, because those passwords cannot be read again if it is lost. Create one with\n\n  openssl rand -base64 32\n\nkeep a copy outside the cluster, and put it into a Secret that you name in encryptionKey.existingSecret.name, or set encryptionKey.value." }}
{{- else if gt $given 1 }}
{{- fail "\n\nSet only one of encryptionKey.value, encryptionKey.existingSecret.name and encryptionKey.file." }}
{{- end }}
{{- if and .value (not (regexMatch "^[A-Za-z0-9+/]{43}=$" (include "plotgres.secretValue" .value))) }}
{{- fail "\n\nencryptionKey.value must be 32 bytes in base64. Create it with: openssl rand -base64 32" }}
{{- end }}
{{- end }}

{{- with .Values.previousEncryptionKeys }}
{{- if gt (compact (list (join "," .values) .existingSecret.name .file) | len) 1 }}
{{- fail "\n\nSet only one of previousEncryptionKeys.values, previousEncryptionKeys.existingSecret.name and previousEncryptionKeys.file." }}
{{- end }}
{{- range .values }}
{{- if not (regexMatch "^[A-Za-z0-9+/]{43}=$" (include "plotgres.secretValue" .)) }}
{{- fail "\n\nEach key in previousEncryptionKeys.values must be 32 bytes in base64." }}
{{- end }}
{{- end }}
{{- end }}

{{- $smtp := include "plotgres.smtp" . | fromYaml }}
{{- with $smtp }}
{{- if .host }}
{{- if not (regexMatch "^([A-Za-z0-9._-]+|[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*)$" .host) }}
{{- fail "\n\nsmtp.host must be only a host name or address. The port goes into smtp.port, and the user into smtp.username." }}
{{- end }}
{{- if not .from }}
{{- fail "\n\nsmtp.host also needs smtp.from, the address that the email comes from." }}
{{- end }}
{{- if not $.Values.settings.publicUrl }}
{{- fail "\n\nsmtp.host also needs settings.publicUrl, because the links in the email start with it." }}
{{- end }}
{{- else if or .port .tls .from .allowedDomains .username .password .passwordSecret.name .passwordFile }}
{{- fail "\n\nThe values below smtp do nothing without smtp.host." }}
{{- end }}
{{- $given := compact (list .password .passwordSecret.name .passwordFile) | len }}
{{- if gt $given 1 }}
{{- fail "\n\nSet only one of smtp.password, smtp.passwordSecret.name and smtp.passwordFile." }}
{{- end }}
{{- if ne (empty .username) (eq $given 0) }}
{{- fail "\n\nsmtp.username and its password belong together: set both, or neither if the server needs no password." }}
{{- end }}
{{- if and .username (eq .tls "disable") }}
{{- fail "\n\nsmtp.tls disable would send the password without encryption. Use starttls or tls." }}
{{- end }}
{{- end }}

{{- $slack := include "plotgres.slack" . | fromYaml }}
{{- with $slack }}
{{- $webhooks := compact (list .webhookUrl .webhookUrlSecret.name .webhookUrlFile) | len }}
{{- $tokens := compact (list .botToken .botTokenSecret.name .botTokenFile) | len }}
{{- if gt $webhooks 1 }}
{{- fail "\n\nSet only one of slack.webhookUrl, slack.webhookUrlSecret.name and slack.webhookUrlFile." }}
{{- end }}
{{- if gt $tokens 1 }}
{{- fail "\n\nSet only one of slack.botToken, slack.botTokenSecret.name and slack.botTokenFile." }}
{{- end }}
{{- if and $webhooks $tokens }}
{{- fail "\n\nSet either a webhook or a bot token below slack, not both." }}
{{- end }}
{{- if and .webhookUrl (not (regexMatch "^https://hooks\\.slack\\.com/services/[A-Za-z0-9]+/[A-Za-z0-9]+/[A-Za-z0-9]+$" (include "plotgres.secretValue" .webhookUrl))) }}
{{- fail "\n\nslack.webhookUrl must be the address of an incoming webhook, which starts with https://hooks.slack.com/services/" }}
{{- end }}
{{- if and .botToken (not (regexMatch "^xoxb-[A-Za-z0-9-]+$" (include "plotgres.secretValue" .botToken))) }}
{{- fail "\n\nslack.botToken must be the bot token of a Slack app, which starts with xoxb-" }}
{{- end }}
{{- if and $tokens (not .defaultChannel) }}
{{- fail "\n\nA bot token for Slack also needs slack.defaultChannel, such as \"#alerts\"." }}
{{- end }}
{{- if and (or .defaultChannel .channels) (not $tokens) }}
{{- fail "\n\nslack.defaultChannel and slack.channels only work with a bot token. A webhook has one channel, which was chosen in Slack." }}
{{- end }}
{{- if and (or $webhooks $tokens) (not $.Values.settings.publicUrl) }}
{{- fail "\n\nslack also needs settings.publicUrl, because the links in the messages start with it." }}
{{- end }}
{{- end }}

{{- with include "plotgres.dueWork" . | fromYaml }}
{{- $secrets := compact (list .cronSecret .cronSecretSecret.name .cronSecretFile) | len }}
{{- if gt $secrets 1 }}
{{- fail "\n\nSet only one of dueWork.cronSecret, dueWork.cronSecretSecret.name and dueWork.cronSecretFile." }}
{{- end }}
{{- if and (or $secrets .cronSeconds) (ne (.mode | default "") "route") }}
{{- fail "\n\ndueWork.cronSeconds and the secret do nothing without dueWork.mode route." }}
{{- end }}
{{- if and (eq (.mode | default "") "route") (not $secrets) }}
{{- fail "\n\ndueWork.mode route needs one of dueWork.cronSecret, dueWork.cronSecretSecret.name and dueWork.cronSecretFile." }}
{{- end }}
{{- if and .cronSecret (lt (len .cronSecret) 16) }}
{{- fail "\n\ndueWork.cronSecret must have at least 16 characters. Create one with: openssl rand -hex 32" }}
{{- end }}
{{- if and .cronSecretFile (not (hasPrefix "/" .cronSecretFile)) }}
{{- fail "\n\ndueWork.cronSecretFile must be the absolute path of a file, and not the secret itself." }}
{{- end }}
{{- end }}
{{- $sqlHelp := include "plotgres.sqlHelp" . | fromYaml }}
{{- with $sqlHelp }}
{{- $keys := compact (list .key .keySecret.name .keyFile) | len }}
{{- if gt $keys 1 }}
{{- fail "\n\nSet only one of sqlHelp.key, sqlHelp.keySecret.name and sqlHelp.keyFile." }}
{{- end }}
{{- if and (or .url .model $keys) (not .provider) }}
{{- fail "\n\nsqlHelp.url, sqlHelp.model and the key do nothing without sqlHelp.provider." }}
{{- end }}
{{- if .provider }}
{{- if not .model }}
{{- fail "\n\nsqlHelp also needs sqlHelp.model." }}
{{- end }}
{{- if and (eq .provider "anthropic") (not $keys) }}
{{- fail "\n\nsqlHelp.provider anthropic needs one of sqlHelp.key, sqlHelp.keySecret.name and sqlHelp.keyFile." }}
{{- end }}
{{- if and (eq .provider "chat_completions") (not .url) }}
{{- fail "\n\nsqlHelp.provider chat_completions needs sqlHelp.url, such as https://models.example.com/v1." }}
{{- end }}
{{- if and .url (not (regexMatch "^https?://[^@?#\\s]+$" .url)) }}
{{- fail "\n\nsqlHelp.url must be an address such as https://models.example.com/v1, without a password." }}
{{- end }}
{{- end }}
{{- end }}

{{- $teams := include "plotgres.teams" . | fromYaml }}
{{- $webhooks := include "plotgres.webhooks" . | fromYaml }}
{{- $teamsCount := compact (list $teams.webhooks $teams.webhooksSecret.name $teams.webhooksFile) | len }}
{{- $addressCount := compact (list $webhooks.addresses $webhooks.addressesSecret.name $webhooks.addressesFile) | len }}
{{- $signingCount := compact (list $webhooks.signingSecrets $webhooks.signingSecretsSecret.name $webhooks.signingSecretsFile) | len }}
{{- if gt $teamsCount 1 }}
{{- fail "\n\nSet only one of teams.webhooks, teams.webhooksSecret.name and teams.webhooksFile." }}
{{- end }}
{{- if gt $addressCount 1 }}
{{- fail "\n\nSet only one of webhooks.addresses, webhooks.addressesSecret.name and webhooks.addressesFile." }}
{{- end }}
{{- if gt $signingCount 1 }}
{{- fail "\n\nSet only one of webhooks.signingSecrets, webhooks.signingSecretsSecret.name and webhooks.signingSecretsFile." }}
{{- end }}
{{- if ne $addressCount $signingCount }}
{{- fail "\n\nThe addresses and the signing secrets below webhooks belong together: set both, or neither." }}
{{- end }}
{{- if and (or $teamsCount $addressCount) (not .Values.settings.publicUrl) }}
{{- fail "\n\nteams and webhooks also need settings.publicUrl, because the links in the messages start with it." }}
{{- end }}
{{- range $path, $file := dict "teams.webhooksFile" $teams.webhooksFile "webhooks.addressesFile" $webhooks.addressesFile "webhooks.signingSecretsFile" $webhooks.signingSecretsFile "encryptionKey.file" .Values.encryptionKey.file "previousEncryptionKeys.file" .Values.previousEncryptionKeys.file "smtp.passwordFile" $smtp.passwordFile "slack.webhookUrlFile" $slack.webhookUrlFile "slack.botTokenFile" $slack.botTokenFile "sqlHelp.keyFile" $sqlHelp.keyFile }}
{{- /* A key can begin with a slash too, but always ends with an equals sign. */}}
{{- if and $file (not (regexMatch "^/[^=,\\s]+$" $file)) }}
{{- fail (printf "\n\n%s must be the absolute path of a file in the container, without = , or spaces, and not the key itself." $path) }}
{{- end }}
{{- end }}
{{- with .Values.settings }}
{{- if and .publicUrl (not (regexMatch "^https?://[^/@?#\\s]+(/[A-Za-z0-9._~-]*[A-Za-z0-9_~-][A-Za-z0-9._~-]*)*/?$" .publicUrl)) }}
{{- fail "\n\nsettings.publicUrl must be an address without a password, such as https://plotgres.example.com or https://example.com/analytics. A path can have letters, digits, hyphens, underscores, dots and ~." }}
{{- end }}
{{- end }}
{{- if not (regexMatch "^(|(0\\.0\\.0\\.0|\\[::\\])?:[0-9]+)$" .Values.settings.listenAddress) }}
{{- fail "\n\nsettings.listenAddress must be :port, 0.0.0.0:port or [::]:port. Kubernetes could not reach Plotgres at another address, such as 127.0.0.1." }}
{{- end }}
{{- $port := include "plotgres.port" . | int }}
{{- if or (lt $port 1) (gt $port 65535) }}
{{- fail "\n\nsettings.listenAddress must have a port from 1 to 65535." }}
{{- end }}

{{- range $id, $provider := omit (.Values.signIn | default dict) "saml" }}
{{- if kindIs "map" $provider }}
{{- $path := printf "signIn.%s" $id }}
{{- $existing := (.existingSecret | default dict).name }}
{{- if gt (compact (list .clientSecret $existing .clientSecretFile) | len) 1 }}
{{- fail (printf "\n\nSet only one of %s.clientSecret, %s.existingSecret.name and %s.clientSecretFile." $path $path $path) }}
{{- end }}
{{- if and .clientSecretFile (not (regexMatch "^/[^=,\\s]+$" .clientSecretFile)) }}
{{- fail (printf "\n\n%s.clientSecretFile must be the absolute path of a file in the container, and not the secret itself." $path) }}
{{- end }}
{{- $secret := or .clientSecret $existing .clientSecretFile }}
{{- if and $secret (not .clientId) }}
{{- fail (printf "\n\n%s also needs clientId." $path) }}
{{- end }}
{{- if and .clientId (not $secret) }}
{{- fail (printf "\n\n%s needs one of clientSecret, existingSecret.name and clientSecretFile." $path) }}
{{- end }}
{{- if and .clientId (not $.Values.settings.publicUrl) }}
{{- fail (printf "\n\n%s also needs settings.publicUrl, because the provider sends people back to this address." $path) }}
{{- end }}
{{- end }}
{{- end }}

{{- with (.Values.signIn | default dict).saml }}
{{- if and .metadataUrl .metadataFile }}
{{- fail "\n\nSet only one of signIn.saml.metadataUrl and signIn.saml.metadataFile." }}
{{- end }}
{{- if or .metadataUrl .metadataFile }}
{{- if not $.Values.settings.publicUrl }}
{{- fail "\n\nsignIn.saml also needs settings.publicUrl, because the provider sends people back to this address." }}
{{- end }}
{{- else if or .entityId .name .emailAttribute .nameAttribute .idAttribute .allowedDomains .defaultRole }}
{{- fail "\n\nThe values below signIn.saml do nothing without metadataUrl or metadataFile." }}
{{- end }}
{{- end }}

{{- $own := include "plotgres.secretName" . }}
{{- $signIn := .Values.signIn | default dict }}
{{- range $path, $given := dict
  "database.existingSecret" (list .Values.database.existingSecret "PLOTGRES_DATABASE_URL")
  "database.passwordSecret" (list .Values.database.passwordSecret "password")
  "encryptionKey.existingSecret" (list .Values.encryptionKey.existingSecret "PLOTGRES_ENCRYPTION_KEY")
  "previousEncryptionKeys.existingSecret" (list .Values.previousEncryptionKeys.existingSecret "PLOTGRES_PREVIOUS_ENCRYPTION_KEYS")
  "signIn.oidc.existingSecret" (list ($signIn.oidc | default dict).existingSecret "PLOTGRES_OIDC_CLIENT_SECRET")
  "signIn.google.existingSecret" (list ($signIn.google | default dict).existingSecret "PLOTGRES_GOOGLE_CLIENT_SECRET")
  "signIn.microsoft.existingSecret" (list ($signIn.microsoft | default dict).existingSecret "PLOTGRES_MICROSOFT_CLIENT_SECRET")
  "smtp.passwordSecret" (list $smtp.passwordSecret "PLOTGRES_SMTP_PASSWORD")
  "slack.webhookUrlSecret" (list $slack.webhookUrlSecret "PLOTGRES_SLACK_WEBHOOK_URL")
  "slack.botTokenSecret" (list $slack.botTokenSecret "PLOTGRES_SLACK_BOT_TOKEN")
  "dueWork.cronSecretSecret" (list (include "plotgres.dueWork" . | fromYaml).cronSecretSecret "PLOTGRES_CRON_SECRET")
  "sqlHelp.keySecret" (list $sqlHelp.keySecret "PLOTGRES_SQL_HELP_KEY")
  "teams.webhooksSecret" (list $teams.webhooksSecret "PLOTGRES_TEAMS_WEBHOOKS")
  "webhooks.addressesSecret" (list $webhooks.addressesSecret "PLOTGRES_WEBHOOKS")
  "webhooks.signingSecretsSecret" (list $webhooks.signingSecretsSecret "PLOTGRES_WEBHOOK_SECRETS")
}}
{{- $secret := index $given 0 | default dict }}
{{- if and (not $secret.name) $secret.key (ne $secret.key (index $given 1)) }}
{{- fail (printf "\n\n%s.key is used only together with %s.name." $path $path) }}
{{- end }}
{{- if eq $secret.name $own }}
{{- fail (printf "\n\nThe Secret %s belongs to the chart, which deletes it when its values are no longer set. Copy it to a Secret with another name first." $own) }}
{{- end }}
{{- end }}

{{- $settings := include "plotgres.settingNames" . | fromYaml }}
{{- $seen := dict }}
{{- range .Values.extraEnv }}
{{- if hasKey $settings .name }}
{{- fail (printf "\n\nextraEnv contains %s, which is a setting of the chart. Use the value %s instead." .name (get $settings .name)) }}
{{- end }}
{{- if hasKey $seen .name }}
{{- fail (printf "\n\nextraEnv contains %s twice." .name) }}
{{- end }}
{{- $_ := set $seen .name true }}
{{- end }}

{{- with .Values.service }}
{{- if and (eq .type "ClusterIP") (or .nodePort .externalTrafficPolicy) }}
{{- fail "\n\nservice.nodePort and service.externalTrafficPolicy are used only with service.type NodePort or LoadBalancer." }}
{{- end }}
{{- end }}
{{- with .Values.networkPolicy }}
{{- if and (not .enabled) (or .ingressFrom .egress) }}
{{- fail "\n\nnetworkPolicy.ingressFrom and networkPolicy.egress restrict nothing unless networkPolicy.enabled is true." }}
{{- end }}
{{- end }}
{{- if and (not .Values.serviceAccount.create) .Values.serviceAccount.annotations }}
{{- fail "\n\nserviceAccount.annotations are used only if serviceAccount.create is true." }}
{{- end }}

{{- if lt (int .Values.terminationGracePeriodSeconds) (add 10 (int .Values.preStopSleepSeconds) | int) }}
{{- fail "\n\nterminationGracePeriodSeconds must be at least 10 seconds longer than preStopSleepSeconds, so that requests in progress can finish." }}
{{- end }}
{{- if and .Values.ingress.enabled (not .Values.ingress.hosts) }}
{{- fail "\n\ningress.enabled needs at least one name in ingress.hosts." }}
{{- end }}
{{- if and .Values.httpRoute.enabled (not .Values.httpRoute.parentRefs) }}
{{- fail "\n\nhttpRoute.enabled needs the Gateway in httpRoute.parentRefs." }}
{{- end }}
{{- end }}
