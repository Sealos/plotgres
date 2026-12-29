{{/*
The environment of Plotgres. Every setting that internal/config reads must be here;
a test there fails if one is missing. Secret values are only referenced.
*/}}
{{- define "plotgres.env" -}}
{{- $secret := include "plotgres.secretName" . }}
{{- with .Values.database }}
- name: PLOTGRES_DATABASE_URL
{{- if .host }}
  value: {{ include "plotgres.databaseURL" . | quote }}
{{- if or .password .passwordSecret.name }}
{{- /* Plotgres uses it because the address has no password. */}}
- name: PGPASSWORD
  {{- include "plotgres.secretRef" (list .passwordSecret $secret "PGPASSWORD") | nindent 2 }}
{{- end }}
{{- else }}
  {{- include "plotgres.secretRef" (list .existingSecret $secret "PLOTGRES_DATABASE_URL") | nindent 2 }}
{{- end }}
{{- with .schema }}
{{- /* Kubernetes would replace $(NAME) with another variable. */}}
- name: PLOTGRES_DATABASE_SCHEMA
  value: {{ . | replace "$(" "$$(" | quote }}
{{- end }}
{{- end }}
{{- with .Values.encryptionKey }}
{{- if .file }}
- name: PLOTGRES_ENCRYPTION_KEY_FILE
  value: {{ .file | quote }}
{{- else }}
- name: PLOTGRES_ENCRYPTION_KEY
  {{- include "plotgres.secretRef" (list .existingSecret $secret "PLOTGRES_ENCRYPTION_KEY") | nindent 2 }}
{{- end }}
{{- end }}
{{- with .Values.previousEncryptionKeys }}
{{- if .file }}
- name: PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE
  value: {{ .file | quote }}
{{- else if or .values .existingSecret.name }}
- name: PLOTGRES_PREVIOUS_ENCRYPTION_KEYS
  {{- include "plotgres.secretRef" (list .existingSecret $secret "PLOTGRES_PREVIOUS_ENCRYPTION_KEYS") | nindent 2 }}
{{- end }}
{{- end }}
{{- with .Values.settings }}
{{- with .publicUrl }}
- name: PLOTGRES_PUBLIC_URL
  value: {{ . | quote }}
{{- end }}
{{- with .trustedProxies }}
- name: PLOTGRES_TRUSTED_PROXIES
  value: {{ join "," . | quote }}
{{- end }}
{{- with .allowedHosts }}
- name: PLOTGRES_ALLOWED_HOSTS
  value: {{ join "," . | quote }}
{{- end }}
{{- /* Without int64, Helm writes large numbers as 1e+06. */}}
{{- with .databaseConnections }}
- name: PLOTGRES_DATABASE_CONNECTIONS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .exportMaxRows }}
- name: PLOTGRES_EXPORT_MAX_ROWS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .exportMaxMegabytes }}
- name: PLOTGRES_EXPORT_MAX_MEGABYTES
  value: {{ int64 . | quote }}
{{- end }}
{{- with .historyDays }}
- name: PLOTGRES_HISTORY_DAYS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .historyMaxRows }}
- name: PLOTGRES_HISTORY_MAX_ROWS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .auditDays }}
- name: PLOTGRES_AUDIT_DAYS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .resultMaxMegabytes }}
- name: PLOTGRES_RESULT_MAX_MEGABYTES
  value: {{ int64 . | quote }}
{{- end }}
{{- with .resultTotalMegabytes }}
- name: PLOTGRES_RESULT_TOTAL_MEGABYTES
  value: {{ int64 . | quote }}
{{- end }}
{{- with .resultDays }}
- name: PLOTGRES_RESULT_DAYS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .schedulesPerUser }}
- name: PLOTGRES_SCHEDULES_PER_USER
  value: {{ int64 . | quote }}
{{- end }}
{{- with .alertsPerUser }}
- name: PLOTGRES_ALERTS_PER_USER
  value: {{ int64 . | quote }}
{{- end }}
{{- with .versionDays }}
- name: PLOTGRES_VERSION_DAYS
  value: {{ int64 . | quote }}
{{- end }}
{{- with .versionMaxCount }}
- name: PLOTGRES_VERSION_MAX_COUNT
  value: {{ int64 . | quote }}
{{- end }}
{{- with .secretsDirectory }}
- name: PLOTGRES_SECRETS_DIRECTORY
  value: {{ . | quote }}
{{- end }}
{{- with .reportsPerUser }}
- name: PLOTGRES_REPORTS_PER_USER
  value: {{ int64 . | quote }}
{{- end }}
{{- with .mapTilesUrl }}
- name: PLOTGRES_MAP_TILES_URL
  value: {{ . | quote }}
{{- end }}
{{- with .mapAttribution }}
- name: PLOTGRES_MAP_ATTRIBUTION
  value: {{ . | quote }}
{{- end }}
{{- if kindIs "bool" .publicLinks }}
- name: PLOTGRES_PUBLIC_LINKS
  value: {{ .publicLinks | quote }}
{{- end }}
{{- if kindIs "bool" .signedEmbedding }}
- name: PLOTGRES_SIGNED_EMBEDDING
  value: {{ .signedEmbedding | quote }}
{{- end }}
{{- with .embedOrigins }}
- name: PLOTGRES_EMBED_ORIGINS
  value: {{ join "," . | quote }}
{{- end }}
{{- if kindIs "bool" .apiTokens }}
- name: PLOTGRES_API_TOKENS
  value: {{ .apiTokens | quote }}
{{- end }}
{{- with .apiTokenMaxDays }}
- name: PLOTGRES_API_TOKEN_MAX_DAYS
  value: {{ int64 . | quote }}
{{- end }}
{{- if not (kindIs "invalid" .apiTokenSignInDays) }}
- name: PLOTGRES_API_TOKEN_SIGN_IN_DAYS
  value: {{ int64 .apiTokenSignInDays | quote }}
{{- end }}
{{- if kindIs "bool" .mcp }}
- name: PLOTGRES_MCP
  value: {{ .mcp | quote }}
{{- end }}
{{- with .mcpApplicationHosts }}
- name: PLOTGRES_MCP_APPLICATION_HOSTS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .logLevel }}
- name: PLOTGRES_LOG_LEVEL
  value: {{ . | quote }}
{{- end }}
{{- with .listenAddress }}
- name: PLOTGRES_LISTEN_ADDRESS
  value: {{ . | quote }}
{{- end }}
{{- end }}
{{- /* Upgrades with --reuse-values from 0.1.0 do not have signIn, or only a part of it. */}}
{{- $signIn := .Values.signIn | default dict }}
{{- if kindIs "bool" $signIn.passwords }}
- name: PLOTGRES_PASSWORD_SIGN_IN
  value: {{ $signIn.passwords | quote }}
{{- end }}
{{- if kindIs "bool" $signIn.requireSecondFactor }}
- name: PLOTGRES_REQUIRE_SECOND_FACTOR
  value: {{ $signIn.requireSecondFactor | quote }}
{{- end }}
{{- with $signIn.oidc }}
{{- with .issuer }}
- name: PLOTGRES_OIDC_ISSUER
  value: {{ . | quote }}
{{- end }}
{{- with .clientId }}
- name: PLOTGRES_OIDC_CLIENT_ID
  value: {{ . | quote }}
{{- end }}
{{- with .name }}
- name: PLOTGRES_OIDC_NAME
  value: {{ . | quote }}
{{- end }}
{{- with .allowedDomains }}
- name: PLOTGRES_OIDC_ALLOWED_DOMAINS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .defaultRole }}
- name: PLOTGRES_OIDC_DEFAULT_ROLE
  value: {{ . | quote }}
{{- end }}
{{- with .groupsClaim }}
- name: PLOTGRES_OIDC_GROUPS_CLAIM
  value: {{ . | quote }}
{{- end }}
{{- with .groupsScope }}
- name: PLOTGRES_OIDC_GROUPS_SCOPE
  value: {{ . | quote }}
{{- end }}
{{- with .viewerGroups }}
- name: PLOTGRES_OIDC_VIEWER_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- with .editorGroups }}
- name: PLOTGRES_OIDC_EDITOR_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- with .administratorGroups }}
- name: PLOTGRES_OIDC_ADMINISTRATOR_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- if kindIs "bool" .administratorsFromGroups }}
- name: PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS
  value: {{ .administratorsFromGroups | quote }}
{{- end }}
{{- if .clientSecretFile }}
- name: PLOTGRES_OIDC_CLIENT_SECRET_FILE
  value: {{ .clientSecretFile | quote }}
{{- else if or .clientSecret (.existingSecret | default dict).name }}
- name: PLOTGRES_OIDC_CLIENT_SECRET
  {{- include "plotgres.secretRef" (list .existingSecret $secret "PLOTGRES_OIDC_CLIENT_SECRET") | nindent 2 }}
{{- end }}
{{- end }}
{{- with $signIn.google }}
{{- with .clientId }}
- name: PLOTGRES_GOOGLE_CLIENT_ID
  value: {{ . | quote }}
{{- end }}
{{- with .allowedDomains }}
- name: PLOTGRES_GOOGLE_ALLOWED_DOMAINS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .defaultRole }}
- name: PLOTGRES_GOOGLE_DEFAULT_ROLE
  value: {{ . | quote }}
{{- end }}
{{- if .clientSecretFile }}
- name: PLOTGRES_GOOGLE_CLIENT_SECRET_FILE
  value: {{ .clientSecretFile | quote }}
{{- else if or .clientSecret (.existingSecret | default dict).name }}
- name: PLOTGRES_GOOGLE_CLIENT_SECRET
  {{- include "plotgres.secretRef" (list .existingSecret $secret "PLOTGRES_GOOGLE_CLIENT_SECRET") | nindent 2 }}
{{- end }}
{{- end }}
{{- with $signIn.microsoft }}
{{- with .clientId }}
- name: PLOTGRES_MICROSOFT_CLIENT_ID
  value: {{ . | quote }}
{{- end }}
{{- with .tenants }}
- name: PLOTGRES_MICROSOFT_TENANTS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .allowedDomains }}
- name: PLOTGRES_MICROSOFT_ALLOWED_DOMAINS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .defaultRole }}
- name: PLOTGRES_MICROSOFT_DEFAULT_ROLE
  value: {{ . | quote }}
{{- end }}
{{- with .groupsClaim }}
- name: PLOTGRES_MICROSOFT_GROUPS_CLAIM
  value: {{ . | quote }}
{{- end }}
{{- with .viewerGroups }}
- name: PLOTGRES_MICROSOFT_VIEWER_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- with .editorGroups }}
- name: PLOTGRES_MICROSOFT_EDITOR_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- with .administratorGroups }}
- name: PLOTGRES_MICROSOFT_ADMINISTRATOR_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- if kindIs "bool" .administratorsFromGroups }}
- name: PLOTGRES_MICROSOFT_ADMINISTRATORS_FROM_GROUPS
  value: {{ .administratorsFromGroups | quote }}
{{- end }}
{{- if .clientSecretFile }}
- name: PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE
  value: {{ .clientSecretFile | quote }}
{{- else if or .clientSecret (.existingSecret | default dict).name }}
- name: PLOTGRES_MICROSOFT_CLIENT_SECRET
  {{- include "plotgres.secretRef" (list .existingSecret $secret "PLOTGRES_MICROSOFT_CLIENT_SECRET") | nindent 2 }}
{{- end }}
{{- end }}
{{- with $signIn.saml }}
{{- with .metadataUrl }}
- name: PLOTGRES_SAML_METADATA_URL
  value: {{ . | quote }}
{{- end }}
{{- with .metadataFile }}
- name: PLOTGRES_SAML_METADATA_FILE
  value: {{ . | quote }}
{{- end }}
{{- with .entityId }}
- name: PLOTGRES_SAML_ENTITY_ID
  value: {{ . | quote }}
{{- end }}
{{- with .name }}
- name: PLOTGRES_SAML_NAME
  value: {{ . | quote }}
{{- end }}
{{- with .emailAttribute }}
- name: PLOTGRES_SAML_EMAIL_ATTRIBUTE
  value: {{ . | quote }}
{{- end }}
{{- with .nameAttribute }}
- name: PLOTGRES_SAML_NAME_ATTRIBUTE
  value: {{ . | quote }}
{{- end }}
{{- with .idAttribute }}
- name: PLOTGRES_SAML_ID_ATTRIBUTE
  value: {{ . | quote }}
{{- end }}
{{- with .allowedDomains }}
- name: PLOTGRES_SAML_ALLOWED_DOMAINS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .defaultRole }}
- name: PLOTGRES_SAML_DEFAULT_ROLE
  value: {{ . | quote }}
{{- end }}
{{- with .groupsAttribute }}
- name: PLOTGRES_SAML_GROUPS_ATTRIBUTE
  value: {{ . | quote }}
{{- end }}
{{- with .viewerGroups }}
- name: PLOTGRES_SAML_VIEWER_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- with .editorGroups }}
- name: PLOTGRES_SAML_EDITOR_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- with .administratorGroups }}
- name: PLOTGRES_SAML_ADMINISTRATOR_GROUPS
  value: {{ join ";" . | replace "$(" "$$(" | quote }}
{{- end }}
{{- if kindIs "bool" .administratorsFromGroups }}
- name: PLOTGRES_SAML_ADMINISTRATORS_FROM_GROUPS
  value: {{ .administratorsFromGroups | quote }}
{{- end }}
{{- end }}
{{- with include "plotgres.smtp" . | fromYaml }}
{{- with .host }}
- name: PLOTGRES_SMTP_HOST
  value: {{ . | quote }}
{{- end }}
{{- with .port }}
- name: PLOTGRES_SMTP_PORT
  value: {{ int64 . | quote }}
{{- end }}
{{- with .tls }}
- name: PLOTGRES_SMTP_TLS
  value: {{ . | quote }}
{{- end }}
{{- with .from }}
- name: PLOTGRES_SMTP_FROM
  value: {{ . | quote }}
{{- end }}
{{- with .allowedDomains }}
- name: PLOTGRES_SMTP_ALLOWED_DOMAINS
  value: {{ join "," . | quote }}
{{- end }}
{{- with .username }}
- name: PLOTGRES_SMTP_USERNAME
  value: {{ . | quote }}
{{- end }}
{{- if .passwordFile }}
- name: PLOTGRES_SMTP_PASSWORD_FILE
  value: {{ .passwordFile | quote }}
{{- else if or .password .passwordSecret.name }}
- name: PLOTGRES_SMTP_PASSWORD
  {{- include "plotgres.secretRef" (list .passwordSecret $secret "PLOTGRES_SMTP_PASSWORD") | nindent 2 }}
{{- end }}
{{- end }}
{{- with include "plotgres.slack" . | fromYaml }}
{{- if .webhookUrlFile }}
- name: PLOTGRES_SLACK_WEBHOOK_URL_FILE
  value: {{ .webhookUrlFile | quote }}
{{- else if or .webhookUrl .webhookUrlSecret.name }}
- name: PLOTGRES_SLACK_WEBHOOK_URL
  {{- include "plotgres.secretRef" (list .webhookUrlSecret $secret "PLOTGRES_SLACK_WEBHOOK_URL") | nindent 2 }}
{{- end }}
{{- if .botTokenFile }}
- name: PLOTGRES_SLACK_BOT_TOKEN_FILE
  value: {{ .botTokenFile | quote }}
{{- else if or .botToken .botTokenSecret.name }}
- name: PLOTGRES_SLACK_BOT_TOKEN
  {{- include "plotgres.secretRef" (list .botTokenSecret $secret "PLOTGRES_SLACK_BOT_TOKEN") | nindent 2 }}
{{- end }}
{{- with .defaultChannel }}
- name: PLOTGRES_SLACK_DEFAULT_CHANNEL
  value: {{ . | quote }}
{{- end }}
{{- with .channels }}
- name: PLOTGRES_SLACK_CHANNELS
  value: {{ join "," . | quote }}
{{- end }}
{{- end }}
{{- with include "plotgres.sqlHelp" . | fromYaml }}
{{- with .provider }}
- name: PLOTGRES_SQL_HELP_PROVIDER
  value: {{ . | quote }}
{{- end }}
{{- with .url }}
- name: PLOTGRES_SQL_HELP_URL
  value: {{ . | quote }}
{{- end }}
{{- with .model }}
- name: PLOTGRES_SQL_HELP_MODEL
  value: {{ . | quote }}
{{- end }}
{{- if .keyFile }}
- name: PLOTGRES_SQL_HELP_KEY_FILE
  value: {{ .keyFile | quote }}
{{- else if or .key .keySecret.name }}
- name: PLOTGRES_SQL_HELP_KEY
  {{- include "plotgres.secretRef" (list .keySecret $secret "PLOTGRES_SQL_HELP_KEY") | nindent 2 }}
{{- end }}
{{- with .perUser }}
- name: PLOTGRES_SQL_HELP_PER_USER
  value: {{ . | int64 | quote }}
{{- end }}
{{- with .total }}
- name: PLOTGRES_SQL_HELP_TOTAL
  value: {{ . | int64 | quote }}
{{- end }}
{{- with .maxKilobytes }}
- name: PLOTGRES_SQL_HELP_MAX_KILOBYTES
  value: {{ . | int64 | quote }}
{{- end }}
{{- with .timeoutSeconds }}
- name: PLOTGRES_SQL_HELP_TIMEOUT_SECONDS
  value: {{ . | int64 | quote }}
{{- end }}
{{- end }}
{{- with include "plotgres.dueWork" . | fromYaml }}
{{- with .mode }}
- name: PLOTGRES_DUE_WORK
  value: {{ . | quote }}
{{- end }}
{{- if .cronSecretFile }}
- name: PLOTGRES_CRON_SECRET_FILE
  value: {{ .cronSecretFile | quote }}
{{- else if or .cronSecret .cronSecretSecret.name }}
- name: PLOTGRES_CRON_SECRET
  {{- include "plotgres.secretRef" (list .cronSecretSecret $secret "PLOTGRES_CRON_SECRET") | nindent 2 }}
{{- end }}
{{- with .cronSeconds }}
- name: PLOTGRES_CRON_SECONDS
  value: {{ . | int64 | quote }}
{{- end }}
{{- end }}
{{- with include "plotgres.teams" . | fromYaml }}
{{- if .webhooksFile }}
- name: PLOTGRES_TEAMS_WEBHOOKS_FILE
  value: {{ .webhooksFile | quote }}
{{- else if or .webhooks .webhooksSecret.name }}
- name: PLOTGRES_TEAMS_WEBHOOKS
  {{- include "plotgres.secretRef" (list .webhooksSecret $secret "PLOTGRES_TEAMS_WEBHOOKS") | nindent 2 }}
{{- end }}
{{- end }}
{{- with include "plotgres.webhooks" . | fromYaml }}
{{- if .addressesFile }}
- name: PLOTGRES_WEBHOOKS_FILE
  value: {{ .addressesFile | quote }}
{{- else if or .addresses .addressesSecret.name }}
- name: PLOTGRES_WEBHOOKS
  {{- include "plotgres.secretRef" (list .addressesSecret $secret "PLOTGRES_WEBHOOKS") | nindent 2 }}
{{- end }}
{{- end }}
{{- with include "plotgres.webhooks" . | fromYaml }}
{{- if .signingSecretsFile }}
- name: PLOTGRES_WEBHOOK_SECRETS_FILE
  value: {{ .signingSecretsFile | quote }}
{{- else if or .signingSecrets .signingSecretsSecret.name }}
- name: PLOTGRES_WEBHOOK_SECRETS
  {{- include "plotgres.secretRef" (list .signingSecretsSecret $secret "PLOTGRES_WEBHOOK_SECRETS") | nindent 2 }}
{{- end }}
{{- end }}
{{- with .Values.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/* Which value of the chart sets each variable, for extraEnv. */}}
{{- define "plotgres.settingNames" -}}
PLOTGRES_DATABASE_URL: database
PGPASSWORD: database.password or database.passwordSecret
PLOTGRES_DATABASE_SCHEMA: database.schema
PLOTGRES_ENCRYPTION_KEY: encryptionKey
PLOTGRES_ENCRYPTION_KEY_FILE: encryptionKey.file
PLOTGRES_PREVIOUS_ENCRYPTION_KEYS: previousEncryptionKeys
PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE: previousEncryptionKeys.file
PLOTGRES_PUBLIC_URL: settings.publicUrl
PLOTGRES_TRUSTED_PROXIES: settings.trustedProxies
PLOTGRES_ALLOWED_HOSTS: settings.allowedHosts
PLOTGRES_DATABASE_CONNECTIONS: settings.databaseConnections
PLOTGRES_EXPORT_MAX_ROWS: settings.exportMaxRows
PLOTGRES_EXPORT_MAX_MEGABYTES: settings.exportMaxMegabytes
PLOTGRES_HISTORY_DAYS: settings.historyDays
PLOTGRES_HISTORY_MAX_ROWS: settings.historyMaxRows
PLOTGRES_AUDIT_DAYS: settings.auditDays
PLOTGRES_RESULT_MAX_MEGABYTES: settings.resultMaxMegabytes
PLOTGRES_RESULT_TOTAL_MEGABYTES: settings.resultTotalMegabytes
PLOTGRES_RESULT_DAYS: settings.resultDays
PLOTGRES_SCHEDULES_PER_USER: settings.schedulesPerUser
PLOTGRES_ALERTS_PER_USER: settings.alertsPerUser
PLOTGRES_REPORTS_PER_USER: settings.reportsPerUser
PLOTGRES_VERSION_DAYS: settings.versionDays
PLOTGRES_VERSION_MAX_COUNT: settings.versionMaxCount
PLOTGRES_SECRETS_DIRECTORY: settings.secretsDirectory
PLOTGRES_MAP_TILES_URL: settings.mapTilesUrl
PLOTGRES_MAP_ATTRIBUTION: settings.mapAttribution
PLOTGRES_PUBLIC_LINKS: settings.publicLinks
PLOTGRES_SIGNED_EMBEDDING: settings.signedEmbedding
PLOTGRES_EMBED_ORIGINS: settings.embedOrigins
PLOTGRES_API_TOKENS: settings.apiTokens
PLOTGRES_API_TOKEN_MAX_DAYS: settings.apiTokenMaxDays
PLOTGRES_API_TOKEN_SIGN_IN_DAYS: settings.apiTokenSignInDays
PLOTGRES_MCP: settings.mcp
PLOTGRES_MCP_APPLICATION_HOSTS: settings.mcpApplicationHosts
PLOTGRES_LOG_LEVEL: settings.logLevel
PLOTGRES_LISTEN_ADDRESS: settings.listenAddress
PLOTGRES_PASSWORD_SIGN_IN: signIn.passwords
PLOTGRES_REQUIRE_SECOND_FACTOR: signIn.requireSecondFactor
PLOTGRES_OIDC_ISSUER: signIn.oidc.issuer
PLOTGRES_OIDC_CLIENT_ID: signIn.oidc.clientId
PLOTGRES_OIDC_NAME: signIn.oidc.name
PLOTGRES_OIDC_ALLOWED_DOMAINS: signIn.oidc.allowedDomains
PLOTGRES_OIDC_DEFAULT_ROLE: signIn.oidc.defaultRole
PLOTGRES_OIDC_GROUPS_CLAIM: signIn.oidc.groupsClaim
PLOTGRES_OIDC_GROUPS_SCOPE: signIn.oidc.groupsScope
PLOTGRES_OIDC_VIEWER_GROUPS: signIn.oidc.viewerGroups
PLOTGRES_OIDC_EDITOR_GROUPS: signIn.oidc.editorGroups
PLOTGRES_OIDC_ADMINISTRATOR_GROUPS: signIn.oidc.administratorGroups
PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS: signIn.oidc.administratorsFromGroups
PLOTGRES_OIDC_CLIENT_SECRET: signIn.oidc.clientSecret or signIn.oidc.existingSecret
PLOTGRES_OIDC_CLIENT_SECRET_FILE: signIn.oidc.clientSecretFile
PLOTGRES_GOOGLE_CLIENT_ID: signIn.google.clientId
PLOTGRES_GOOGLE_ALLOWED_DOMAINS: signIn.google.allowedDomains
PLOTGRES_GOOGLE_DEFAULT_ROLE: signIn.google.defaultRole
PLOTGRES_GOOGLE_CLIENT_SECRET: signIn.google.clientSecret or signIn.google.existingSecret
PLOTGRES_GOOGLE_CLIENT_SECRET_FILE: signIn.google.clientSecretFile
PLOTGRES_MICROSOFT_CLIENT_ID: signIn.microsoft.clientId
PLOTGRES_MICROSOFT_TENANTS: signIn.microsoft.tenants
PLOTGRES_MICROSOFT_ALLOWED_DOMAINS: signIn.microsoft.allowedDomains
PLOTGRES_MICROSOFT_DEFAULT_ROLE: signIn.microsoft.defaultRole
PLOTGRES_MICROSOFT_GROUPS_CLAIM: signIn.microsoft.groupsClaim
PLOTGRES_MICROSOFT_VIEWER_GROUPS: signIn.microsoft.viewerGroups
PLOTGRES_MICROSOFT_EDITOR_GROUPS: signIn.microsoft.editorGroups
PLOTGRES_MICROSOFT_ADMINISTRATOR_GROUPS: signIn.microsoft.administratorGroups
PLOTGRES_MICROSOFT_ADMINISTRATORS_FROM_GROUPS: signIn.microsoft.administratorsFromGroups
PLOTGRES_MICROSOFT_CLIENT_SECRET: signIn.microsoft.clientSecret or signIn.microsoft.existingSecret
PLOTGRES_MICROSOFT_CLIENT_SECRET_FILE: signIn.microsoft.clientSecretFile
PLOTGRES_SAML_METADATA_URL: signIn.saml.metadataUrl
PLOTGRES_SAML_METADATA_FILE: signIn.saml.metadataFile
PLOTGRES_SAML_ENTITY_ID: signIn.saml.entityId
PLOTGRES_SAML_NAME: signIn.saml.name
PLOTGRES_SAML_EMAIL_ATTRIBUTE: signIn.saml.emailAttribute
PLOTGRES_SAML_NAME_ATTRIBUTE: signIn.saml.nameAttribute
PLOTGRES_SAML_ID_ATTRIBUTE: signIn.saml.idAttribute
PLOTGRES_SAML_ALLOWED_DOMAINS: signIn.saml.allowedDomains
PLOTGRES_SAML_DEFAULT_ROLE: signIn.saml.defaultRole
PLOTGRES_SAML_GROUPS_ATTRIBUTE: signIn.saml.groupsAttribute
PLOTGRES_SAML_VIEWER_GROUPS: signIn.saml.viewerGroups
PLOTGRES_SAML_EDITOR_GROUPS: signIn.saml.editorGroups
PLOTGRES_SAML_ADMINISTRATOR_GROUPS: signIn.saml.administratorGroups
PLOTGRES_SAML_ADMINISTRATORS_FROM_GROUPS: signIn.saml.administratorsFromGroups
PLOTGRES_SMTP_HOST: smtp.host
PLOTGRES_SMTP_PORT: smtp.port
PLOTGRES_SMTP_TLS: smtp.tls
PLOTGRES_SMTP_FROM: smtp.from
PLOTGRES_SMTP_ALLOWED_DOMAINS: smtp.allowedDomains
PLOTGRES_SMTP_USERNAME: smtp.username
PLOTGRES_SMTP_PASSWORD: smtp.password or smtp.passwordSecret
PLOTGRES_SMTP_PASSWORD_FILE: smtp.passwordFile
PLOTGRES_SLACK_WEBHOOK_URL: slack.webhookUrl or slack.webhookUrlSecret
PLOTGRES_SLACK_WEBHOOK_URL_FILE: slack.webhookUrlFile
PLOTGRES_SLACK_BOT_TOKEN: slack.botToken or slack.botTokenSecret
PLOTGRES_SLACK_BOT_TOKEN_FILE: slack.botTokenFile
PLOTGRES_SLACK_DEFAULT_CHANNEL: slack.defaultChannel
PLOTGRES_SLACK_CHANNELS: slack.channels
PLOTGRES_SQL_HELP_PROVIDER: sqlHelp.provider
PLOTGRES_SQL_HELP_URL: sqlHelp.url
PLOTGRES_SQL_HELP_MODEL: sqlHelp.model
PLOTGRES_SQL_HELP_KEY: sqlHelp.key or sqlHelp.keySecret
PLOTGRES_SQL_HELP_KEY_FILE: sqlHelp.keyFile
PLOTGRES_SQL_HELP_PER_USER: sqlHelp.perUser
PLOTGRES_SQL_HELP_TOTAL: sqlHelp.total
PLOTGRES_SQL_HELP_MAX_KILOBYTES: sqlHelp.maxKilobytes
PLOTGRES_SQL_HELP_TIMEOUT_SECONDS: sqlHelp.timeoutSeconds
PLOTGRES_DUE_WORK: dueWork.mode
PLOTGRES_CRON_SECRET: dueWork.cronSecret or dueWork.cronSecretSecret
PLOTGRES_CRON_SECRET_FILE: dueWork.cronSecretFile
PLOTGRES_CRON_SECONDS: dueWork.cronSeconds
PLOTGRES_TEAMS_WEBHOOKS: teams.webhooks or teams.webhooksSecret
PLOTGRES_TEAMS_WEBHOOKS_FILE: teams.webhooksFile
PLOTGRES_WEBHOOKS: webhooks.addresses or webhooks.addressesSecret
PLOTGRES_WEBHOOKS_FILE: webhooks.addressesFile
PLOTGRES_WEBHOOK_SECRETS: webhooks.signingSecrets or webhooks.signingSecretsSecret
PLOTGRES_WEBHOOK_SECRETS_FILE: webhooks.signingSecretsFile
{{- end }}

{{- define "plotgres.databaseURL" -}}
{{- $query := list }}
{{- with .sslMode }}{{ $query = append $query (printf "sslmode=%s" .) }}{{ end }}
{{- with .sslRootCert }}{{ $query = append $query (printf "sslrootcert=%s" (urlquery .)) }}{{ end }}
{{- $user := .user | urlquery | replace "+" "%20" }}
{{- $name := .name | urlquery | replace "+" "%20" }}
{{- $host := .host }}
{{- if and (contains ":" $host) (not (hasPrefix "[" $host)) }}{{ $host = printf "[%s]" $host }}{{ end }}
{{- printf "postgres://%s@%s:%d/%s" $user $host (int .port) $name }}
{{- with $query }}?{{ join "&" . }}{{ end }}
{{- end }}

{{/* Arguments: the reference in the values, the Secret of the chart and the key in it. */}}
{{- define "plotgres.secretRef" -}}
{{- $given := index . 0 | default dict -}}
valueFrom:
  secretKeyRef:
    {{- if $given.name }}
    name: {{ $given.name | quote }}
    key: {{ $given.key | default (index . 2) | quote }}
    {{- else }}
    name: {{ index . 1 | quote }}
    key: {{ index . 2 | quote }}
    {{- end }}
{{- end }}
