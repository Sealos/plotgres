#!/usr/bin/env bash
# Fetches the Go package VERSION as people do, with the proxy and the checksums of Go, and builds the example of the guide with it.
#
# usage: scripts/check-go-package.sh VERSION WEB-APP
#
# WEB-APP is the folder with the web app of this version. Only after the tag go/VERSION is pushed: the proxy remembers for a
# while that there was no such version. Needs Go.
set -euo pipefail

if [[ $# -ne 2 ]]; then
	sed -n '4s/^# //p' "$0" >&2
	exit 2
fi
version=$1
webapp=$(cd "$2" && pwd)
module=github.com/Sealos/plotgres/go
work=$(mktemp -d)
trap 'chmod -R u+w "$work"; rm -rf "$work"' EXIT
cp "$(dirname "$0")/../go/examples/nethttp/main.go" "$work/"
cd "$work"
export GOMODCACHE=$work/modules GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org GOFLAGS=-mod=mod GOWORK=off
unset GOPRIVATE GONOSUMDB GONOPROXY GONOSUMCHECK
go mod init example.com/program
# More than half an hour, for which the proxy can remember that somebody asked too early.
for pause in 10 30 60 120 300 600 900 0; do
	if go get "$module@$version"; then break; fi
	if ((pause == 0)); then
		echo "::error::Go does not find $module@$version. If its tag is on GitHub, run this job again later."
		exit 1
	fi
	sleep "$pause"
done
go build -o program .
diff -r "$webapp" "$(go list -m -f '{{.Dir}}' "$module")/webapp"
echo "go get $module@$version works."
