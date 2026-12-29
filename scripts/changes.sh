#!/usr/bin/env bash
# Prints "code=false" if a pull request changes only documents, which need no images,
# end-to-end tests or integration tests, and "code=true" otherwise. In the same way,
# "node=false" means that nothing changed of what the npm packages are made of or tested with,
# "demo=false" means that nothing changed of what the demo on the website is made of, and
# "pictures=false" nothing of what its pictures show or are taken with.
#
# Jobs run this as their first step and skip the others. They are not skipped as a
# whole, because pull requests wait for a result with the name of each job, and a
# skipped matrix job has no name of its own.
#
# It needs the last two commits: "fetch-depth: 2".
set -euo pipefail

code=true
demo=true
node=true
pictures=true
# Not for a push to master: the run of the commit before may have been skipped for
# this one, which then has to test the changes of both.
if [[ ${GITHUB_EVENT_NAME:-} == pull_request ]]; then
	# GitHub checks out the pull request merged into its base, the first parent. A
	# file that moves out of the code counts in both places.
	changed=$(git diff --name-only --no-renames HEAD^1 HEAD)
	if [[ -n $changed ]] && ! grep --quiet --invert-match --extended-regexp '^(docs/|website/|benchmark/|[^/]+\.md$)' <<<"$changed"; then
		code=false
	fi
	if [[ -n $changed ]] && ! grep --quiet --extended-regexp \
		'^(cmd/|internal/|web/|node/|e2e/openid/|docs/configuration\.md|go\.(mod|sum)|Dockerfile|\.dockerignore|compose\.dev\.yaml|Makefile|scripts/(build-(node-server|packages|programs)|test-node(-systems)?|go-licences|changes)\.sh|\.github/workflows/ci\.yml)' <<<"$changed"; then
		node=false
	fi
	if [[ -n $changed ]] && ! grep --quiet --extended-regexp \
		'^(cmd/|internal/|web/|website/|e2e/(demo/|package\.json|pnpm-)|go\.(mod|sum)|Makefile|scripts/(build-demo-server|go-licences|picture-fonts|changes)\.sh|\.github/workflows/website\.yml)' <<<"$changed"; then
		demo=false
	fi
	if [[ -n $changed ]] && ! grep --quiet --extended-regexp \
		'^(cmd/|internal/|web/|website/(scripts/|src/(examples|site)\.ts)|docs/((installation|getting-started|guides/(postgresql-alerts|retention-cohorts))\.md|examples/)|go\.(mod|sum)|Dockerfile|Makefile|scripts/(website-images|picture-fonts|changes)\.sh|\.github/workflows/website\.yml)' <<<"$changed"; then
		pictures=false
	fi
fi
echo "code=$code"
echo "demo=$demo"
echo "node=$node"
echo "pictures=$pictures"
