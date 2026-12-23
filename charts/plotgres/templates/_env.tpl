{{/*
The environment of Plotgres. Every setting that internal/config reads must be here;
a test there fails if one is missing. Secret values are only referenced.
*/}}
{{- define "plotgres.env" -}}
{{- $secret := include "plotgres.secretName" . }}
{{- with .Values.database }}
- name: DATABASE_URL
{{- if .host }}
  value: {{ include "plotgres.databaseURL" . | quote }}
{{- if or .password .passwordSecret.name }}
{{- /* Plotgres uses it because the address has no password. */}}
- name: PGPASSWORD
  {{- include "plotgres.secretRef" (list .passwordSecret $secret "PGPASSWORD") | nindent 2 }}
{{- end }}
{{- else }}
  {{- include "plotgres.secretRef" (list .existingSecret $secret "DATABASE_URL") | nindent 2 }}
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
{{- with .logLevel }}
- name: PLOTGRES_LOG_LEVEL
  value: {{ . | quote }}
{{- end }}
{{- with .listenAddress }}
- name: PLOTGRES_LISTEN_ADDRESS
  value: {{ . | quote }}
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
{{- with .Values.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/* Which value of the chart sets each variable, for extraEnv. */}}
{{- define "plotgres.settingNames" -}}
DATABASE_URL: database
PGPASSWORD: database.password or database.passwordSecret
PLOTGRES_ENCRYPTION_KEY: encryptionKey
PLOTGRES_ENCRYPTION_KEY_FILE: encryptionKey.file
PLOTGRES_PREVIOUS_ENCRYPTION_KEYS: previousEncryptionKeys
PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE: previousEncryptionKeys.file
PLOTGRES_PUBLIC_URL: settings.publicUrl
PLOTGRES_TRUSTED_PROXIES: settings.trustedProxies
PLOTGRES_ALLOWED_HOSTS: settings.allowedHosts
PLOTGRES_EXPORT_MAX_ROWS: settings.exportMaxRows
PLOTGRES_EXPORT_MAX_MEGABYTES: settings.exportMaxMegabytes
PLOTGRES_HISTORY_DAYS: settings.historyDays
PLOTGRES_HISTORY_MAX_ROWS: settings.historyMaxRows
PLOTGRES_AUDIT_DAYS: settings.auditDays
PLOTGRES_RESULT_MAX_MEGABYTES: settings.resultMaxMegabytes
PLOTGRES_RESULT_TOTAL_MEGABYTES: settings.resultTotalMegabytes
PLOTGRES_RESULT_DAYS: settings.resultDays
PLOTGRES_SCHEDULES_PER_USER: settings.schedulesPerUser
PLOTGRES_LOG_LEVEL: settings.logLevel
PLOTGRES_LISTEN_ADDRESS: settings.listenAddress
PLOTGRES_SMTP_HOST: smtp.host
PLOTGRES_SMTP_PORT: smtp.port
PLOTGRES_SMTP_TLS: smtp.tls
PLOTGRES_SMTP_FROM: smtp.from
PLOTGRES_SMTP_ALLOWED_DOMAINS: smtp.allowedDomains
PLOTGRES_SMTP_USERNAME: smtp.username
PLOTGRES_SMTP_PASSWORD: smtp.password or smtp.passwordSecret
PLOTGRES_SMTP_PASSWORD_FILE: smtp.passwordFile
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
{{- $given := index . 0 -}}
valueFrom:
  secretKeyRef:
    {{- if $given.name }}
    name: {{ $given.name | quote }}
    key: {{ $given.key | quote }}
    {{- else }}
    name: {{ index . 1 | quote }}
    key: {{ index . 2 | quote }}
    {{- end }}
{{- end }}
