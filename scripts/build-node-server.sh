#!/bin/sh
# Compiles the server for Node, for the npm package: the program, the JavaScript of the same version of Go that starts
# it, and the licences of what is in both. The web app has to be built already. scripts/build-demo-server.sh does the
# same for the demo.
#
# usage: scripts/build-node-server.sh VERSION FOLDER
set -eu

version=$1
folder=$2
export GOOS=js GOARCH=wasm CGO_ENABLED=0
tags=webapp,nodehost
go vet -tags "$tags" ./internal/nodehost ./internal/sockets ./internal/jshost ./internal/app ./cmd/plotgres
mkdir -p "$folder"
go build -trimpath -tags "$tags" -ldflags "-s -w -X main.version=$version" -o "$folder/plotgres.wasm" ./cmd/plotgres
cat "$(go env GOROOT)/lib/wasm/wasm_exec.js" >"$folder/wasm_exec.js"
{
	printf 'Plotgres contains the software below, under these licences. That of Plotgres is in the file LICENSE.\n\n'
	scripts/go-licences.sh -tags "$tags" ./cmd/plotgres
	echo
	cat bin/web-licences.txt
} >"$folder/THIRD-PARTY-LICENSES.txt"
