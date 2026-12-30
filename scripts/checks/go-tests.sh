#!/usr/bin/env bash
# Runs one part of the tests in Go that need a database, for the job "go-tests" of CI. parts.mjs says which tests are in it.
#
# usage: scripts/checks/go-tests.sh GROUP PART PARTS FILE [GO-TEST-ARGUMENT...]
#        scripts/checks/go-tests.sh api 2 4 times.json -race
#
# GROUP is api, for the tests of internal/app, or packages, for all others. The times of the tests go to FILE. With
# PLOTGRES_TEST_DATABASE_SCHEMA, only those packages run that depend on the name of the schema and do not test several themselves.
set -euo pipefail
cd "$(dirname "$0")/../.."

group=$1 part=$2 parts=$3 file=$4
shift 4
arguments=(-count=1 -parallel 8 -tags integration "$@")

case $group in
	api)
		listed=$(go test "${arguments[@]}" -list . ./internal/app)
		names=$(grep -E '^(Test|Fuzz|Example)' <<<"$listed")
		;;
	packages)
		if [[ -n ${PLOTGRES_TEST_DATABASE_SCHEMA:-} ]]; then
			names=$(printf './%s\n' cmd/plotgres internal/{store,auth,openid,saml,jobs,delivery})
		else
			module=$(go list -m)
			names=$(go list -tags integration ./... | sed "s#^$module#.#" | grep --invert-match '^\./internal/app$')
		fi
		;;
	*)
		echo "There is no group $group." >&2
		exit 1
		;;
esac

mapfile -t mine < <(node scripts/checks/parts.mjs "$group" "$part" "$parts" <<<"$names")
((${#mine[@]} > 0)) || exit 1
if [[ $group == api ]]; then
	arguments+=(-run "^($(IFS='|' && echo "${mine[*]}"))\$" ./internal/app)
else
	arguments+=("${mine[@]}")
fi
# Most tests wait, for PostgreSQL or for a time limit, so 8 of them run at once in each package, which is more than there are processors.
go test -json "${arguments[@]}" | node scripts/checks/go-output.mjs "$group" "$file"
