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
scripts/go-licences.sh ./cmd/plotgres >bin/demo-licences.txt
