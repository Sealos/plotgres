#!/usr/bin/env bash
# Prints "code=false" if a pull request changes only documents, which need no images,
# end-to-end tests or integration tests, and "code=true" otherwise.
#
# Jobs run this as their first step and skip the others. They are not skipped as a
# whole, because pull requests wait for a result with the name of each job, and a
# skipped matrix job has no name of its own.
#
# It needs the last two commits: "fetch-depth: 2".
set -euo pipefail

code=true
# Not for a push to master: the run of the commit before may have been skipped for
# this one, which then has to test the changes of both.
if [[ ${GITHUB_EVENT_NAME:-} == pull_request ]]; then
	# GitHub checks out the pull request merged into its base, the first parent. A
	# file that moves out of the code counts in both places.
	changed=$(git diff --name-only --no-renames HEAD^1 HEAD)
	if [[ -n $changed ]] && ! grep --quiet --invert-match --extended-regexp '^(docs/|website/|[^/]+\.md$)' <<<"$changed"; then
		code=false
	fi
fi
echo "code=$code"
