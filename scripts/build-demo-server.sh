#!/bin/sh
# Compiles the server for a browser, for the demo on the website. The JavaScript that
# starts it comes from the same version of Go. web/demo/licences.ts publishes the licences.
set -eu

export GOOS=js GOARCH=wasm CGO_ENABLED=0
go vet ./internal/demo ./cmd/plotgres
# HTTP/2 needs TLS, which the demo has no use for. Without it the file is 5% smaller.
go build -trimpath -tags nethttpomithttp2 -ldflags '-s -w' -o bin/demo.wasm ./cmd/plotgres
root=$(go env GOROOT)
cat "$root/lib/wasm/wasm_exec.js" >bin/wasm_exec.js

line=================================================================================
modules=$(go list -deps -f '{{if not .Standard}}{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}{{end}}' ./cmd/plotgres | sort -u)
{
	printf '%s\n%s\n%s\n\n' "$line" "$(go env GOVERSION | sed 's/^go/Go /')" "$line"
	cat "$root/LICENSE"
	echo "$modules" | while read -r path version folder; do
		[ -n "$path" ] || continue
		printf '\n%s\n%s %s\n%s\n\n' "$line" "$path" "$version" "$line"
		cat "$folder"/LICENSE* # Fails if there is none, and with it the script.
		for file in "$folder"/NOTICE* "$folder"/COPYING*; do
			[ ! -f "$file" ] || { echo && cat "$file"; }
		done
	done
} >bin/demo-licences.txt
