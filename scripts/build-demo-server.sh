#!/bin/sh
# Compiles the server for a browser, for the demo on the website. The JavaScript that
# starts it comes from the same version of Go.
set -eu

export GOOS=js GOARCH=wasm CGO_ENABLED=0
go vet ./internal/demo ./cmd/plotgres
go build -trimpath -ldflags '-s -w' -o bin/demo.wasm ./cmd/plotgres
cat "$(go env GOROOT)/lib/wasm/wasm_exec.js" >bin/wasm_exec.js
