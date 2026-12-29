{{- define "plotgres.name" -}}
{{- .Values.nameOverride | default .Chart.Name | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "plotgres.fullname" -}}
{{- $name := include "plotgres.name" . }}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}

{{- define "plotgres.selectorLabels" -}}
app.kubernetes.io/name: {{ include "plotgres.name" . | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end }}

{{/* The labels of the chart come last, so that commonLabels cannot break the selector. */}}
{{- define "plotgres.labels" -}}
{{- with omit .Values.commonLabels "app.kubernetes.io/name" "app.kubernetes.io/instance" "app.kubernetes.io/version" "app.kubernetes.io/managed-by" "helm.sh/chart" }}
{{ toYaml . }}
{{- end }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{ include "plotgres.selectorLabels" . }}
{{- end }}

{{/* Its own name, so that it cannot be confused with a Secret that the user created. */}}
{{- define "plotgres.secretName" -}}
{{- include "plotgres.fullname" . | trunc 56 | trimSuffix "-" }}-values
{{- end }}

{{/* Without the line break at the end of a file. Spaces can belong to a password. */}}
{{- define "plotgres.secretValue" -}}
{{- . | trimSuffix "\n" | trimSuffix "\r" }}
{{- end }}

{{- define "plotgres.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- .Values.serviceAccount.name | default (include "plotgres.fullname" .) }}
{{- else }}
{{- .Values.serviceAccount.name | default "default" }}
{{- end }}
{{- end }}

{{/*
What an ingress or a route passes on, as a list in JSON. Below a path, applications find the descriptions of the MCP server
before that path: see docs/reverse-proxy.md.
*/}}
{{- define "plotgres.paths" -}}
{{- $path := .Values.settings.publicUrl | default "" | regexFind "[^/:]/.*$" | trimSuffix "/" }}
{{- if le (len $path) 1 }}
{{- list "/" | toJson }}
{{- else }}
{{- $path = substr 1 -1 $path }}
{{- list $path (printf "/.well-known/oauth-protected-resource%s" $path) (printf "/.well-known/oauth-authorization-server%s" $path) | toJson }}
{{- end }}
{{- end }}

{{- define "plotgres.image" -}}
{{- .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}
{{- with .Values.image.digest }}@{{ . }}{{ end }}
{{- end }}

{{- define "plotgres.port" -}}
{{- .Values.settings.listenAddress | default ":8080" | regexFind "[0-9]+$" }}
{{- end }}

{{/*
The values below slack, sqlHelp, dueWork, teams, webhooks and smtp. After an upgrade with --reuse-values from a version
without them, they have only what somebody set, or are missing.
*/}}
{{- define "plotgres.slack" -}}
{{- $defaults := dict "webhookUrlSecret" (dict "name" "" "key" "PLOTGRES_SLACK_WEBHOOK_URL") "botTokenSecret" (dict "name" "" "key" "PLOTGRES_SLACK_BOT_TOKEN") }}
{{- merge (deepCopy (.Values.slack | default dict)) $defaults | toYaml }}
{{- end }}

{{- define "plotgres.sqlHelp" -}}
{{- $defaults := dict "keySecret" (dict "name" "" "key" "PLOTGRES_SQL_HELP_KEY") }}
{{- merge (deepCopy (.Values.sqlHelp | default dict)) $defaults | toYaml }}
{{- end }}

{{- define "plotgres.dueWork" -}}
{{- $defaults := dict "cronSecretSecret" (dict "name" "" "key" "PLOTGRES_CRON_SECRET") }}
{{- merge (deepCopy (.Values.dueWork | default dict)) $defaults | toYaml }}
{{- end }}

{{- define "plotgres.teams" -}}
{{- $defaults := dict "webhooksSecret" (dict "name" "" "key" "PLOTGRES_TEAMS_WEBHOOKS") }}
{{- merge (deepCopy (.Values.teams | default dict)) $defaults | toYaml }}
{{- end }}

{{- define "plotgres.webhooks" -}}
{{- $defaults := dict "addressesSecret" (dict "name" "" "key" "PLOTGRES_WEBHOOKS") "signingSecretsSecret" (dict "name" "" "key" "PLOTGRES_WEBHOOK_SECRETS") }}
{{- merge (deepCopy (.Values.webhooks | default dict)) $defaults | toYaml }}
{{- end }}

{{- define "plotgres.smtp" -}}
{{- $defaults := dict "tls" "" "passwordSecret" (dict "name" "" "key" "PLOTGRES_SMTP_PASSWORD") }}
{{- merge (deepCopy (.Values.smtp | default dict)) $defaults | toYaml }}
{{- end }}
