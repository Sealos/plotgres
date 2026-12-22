# Lets clients connect with TLS. The launcher creates the certificate and its
# key for this run only.
(umask 077 && printf '%s\n' "$SAMPLE_TLS_PEM" >"$PGDATA/server.pem")
printf '%s\n' "ssl = on" "ssl_cert_file = 'server.pem'" "ssl_key_file = 'server.pem'" >>"$PGDATA/postgresql.conf"
