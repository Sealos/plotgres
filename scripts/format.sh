#!/usr/bin/env bash
# Formats the code, and corrects what the linters can correct by themselves. `make format` installs what this needs and
# runs it. What must not change is in .oxfmtrc.json.
#
# usage: scripts/format.sh
#
# ESLint is slow, so it only gets the files that differ from master, or every file with ALL=1. Needs Docker.
set -euo pipefail
cd "$(dirname "$0")/.."
log=$(mktemp -d)
trap 'rm -rf "$log"' EXIT

since=HEAD
for master in origin/master master; do
	if since=$(git merge-base HEAD "$master" 2>/dev/null); then break; fi
	since=HEAD
done

# lint FOLDER: what is left after the corrections is for "make lint-web" and the others, and here it is only shown.
lint() (
	cd "$1"
	files=(.)
	if [[ -z ${ALL:-} ]]; then
		files=()
		git diff --name-only --relative --diff-filter=d -z "$since" -- '*.ts' '*.tsx' '*.js' '*.mjs' >"$log/$1.files"
		git ls-files --others --exclude-standard -z -- '*.ts' '*.tsx' '*.js' '*.mjs' >>"$log/$1.files"
		while IFS= read -r -d '' file; do files+=("$file"); done <"$log/$1.files"
		if ((${#files[@]} == 0)); then exit; fi
	fi
	if [[ $1 == node ]]; then pnpm exec tsc --build packages/*/tsconfig.json; fi # ESLint reads the types of the packages.
	pnpm exec eslint --fix --no-warn-ignored "${files[@]}" || [[ $? == 1 ]] # 2 is a failure of ESLint itself.
)

go() {
	docker run --rm --name "${DOCKER_PREFIX:-plotgres-dev}-format" --volume "$PWD:/src" --workdir /src \
		--volume "${DOCKER_PREFIX:-plotgres-dev}-lint:/root/.cache" \
		"golangci/golangci-lint:v$(cat .golangci-lint-version)-alpine" golangci-lint fmt
}

jobs=()
for folder in web e2e node; do
	lint "$folder" >"$log/$folder" 2>&1 &
	jobs+=("$folder:$!")
done
go >"$log/go" 2>&1 &
jobs+=("go:$!")
failed=0
for job in "${jobs[@]}"; do
	if ! wait "${job#*:}"; then failed=1; fi
	cat "$log/${job%%:*}" >&2
done
# Last, because the corrections have no format of their own.
web/node_modules/.bin/oxfmt web node e2e website scripts
exit "$failed"
