{{/*
What the schema cannot check, or could only report by printing a secret value.
*/}}
{{- define "plotgres.validate" -}}
{{- with .Values.database }}
{{- $given := compact (list .url .existingSecret.name .host) | len }}
{{- if eq $given 0 }}
{{- fail "\n\nPlotgres needs a PostgreSQL database for its own data. Set database.existingSecret.name to a Secret with the key DATABASE_URL, or set database.url or database.host." }}
{{- else if gt $given 1 }}
{{- fail "\n\nSet only one of database.url, database.existingSecret.name and database.host." }}
{{- end }}
{{- if and .url (not (regexMatch "^postgres(ql)?://" (trim .url))) }}
{{- fail "\n\ndatabase.url must start with postgres:// or postgresql://" }}
{{- end }}
{{- if and .password .passwordSecret.name }}
{{- fail "\n\nSet only one of database.password and database.passwordSecret.name." }}
{{- end }}
{{- if and (or .password .passwordSecret.name) (not .host) }}
{{- fail "\n\ndatabase.password and database.passwordSecret are used only with database.host. database.url and database.existingSecret contain the password themselves." }}
{{- end }}
{{- if and .host (not (regexMatch "^([A-Za-z0-9._-]+|\\[?[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*\\]?)$" .host)) }}
{{- fail "\n\ndatabase.host must be only a host name or address. The port goes into database.port, and a whole address into database.url." }}
{{- end }}
{{- if and .host (not (and .name .user)) }}
{{- fail "\n\ndatabase.host also needs database.name and database.user." }}
{{- end }}
{{- end }}

{{- with .Values.encryptionKey }}
{{- $given := compact (list .value .existingSecret.name .file) | len }}
{{- if eq $given 0 }}
{{- fail "\n\nPlotgres needs a key to encrypt the passwords of the databases you connect. The chart does not generate one, because those passwords cannot be read again if it is lost. Create one with\n\n  openssl rand -base64 32\n\nkeep a copy outside the cluster, and put it into a Secret that you name in encryptionKey.existingSecret.name, or set encryptionKey.value." }}
{{- else if gt $given 1 }}
{{- fail "\n\nSet only one of encryptionKey.value, encryptionKey.existingSecret.name and encryptionKey.file." }}
{{- end }}
{{- if and .value (not (regexMatch "^[A-Za-z0-9+/]{43}=$" (trim .value))) }}
{{- fail "\n\nencryptionKey.value must be 32 bytes in base64. Create it with: openssl rand -base64 32" }}
{{- end }}
{{- end }}

{{- with .Values.previousEncryptionKeys }}
{{- if gt (compact (list (join "," .values) .existingSecret.name .file) | len) 1 }}
{{- fail "\n\nSet only one of previousEncryptionKeys.values, previousEncryptionKeys.existingSecret.name and previousEncryptionKeys.file." }}
{{- end }}
{{- range .values }}
{{- if not (regexMatch "^[A-Za-z0-9+/]{43}=$" (trim .)) }}
{{- fail "\n\nEach key in previousEncryptionKeys.values must be 32 bytes in base64." }}
{{- end }}
{{- end }}
{{- end }}

{{- range $path, $file := dict "encryptionKey.file" .Values.encryptionKey.file "previousEncryptionKeys.file" .Values.previousEncryptionKeys.file }}
{{- if and $file (not (hasPrefix "/" $file)) }}
{{- fail (printf "\n\n%s must be the absolute path of a file in the container, not the key itself." $path) }}
{{- end }}
{{- end }}
{{- with .Values.settings }}
{{- if and .publicUrl (not (regexMatch "^https?://[^/@?#\\s]+/?$" .publicUrl)) }}
{{- fail "\n\nsettings.publicUrl must be an address without a path or password, such as https://plotgres.example.com" }}
{{- end }}
{{- end }}
{{- $port := include "plotgres.port" . | int }}
{{- if or (lt $port 1) (gt $port 65535) }}
{{- fail "\n\nsettings.listenAddress must have a port from 1 to 65535." }}
{{- end }}

{{- $own := include "plotgres.secretName" . }}
{{- range list .Values.database.existingSecret .Values.database.passwordSecret .Values.encryptionKey.existingSecret .Values.previousEncryptionKeys.existingSecret }}
{{- if eq .name $own }}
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
