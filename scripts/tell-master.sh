#!/usr/bin/env bash
# Keeps an issue open for as long as CI fails on master, so that somebody learns of it: pull requests run only the newest
# PostgreSQL, and what an older one does not like is found after the merge. The issue belongs to the owner of the repository, whom
# GitHub then tells. It is closed with the next run that succeeds.
#
# usage: scripts/tell-master.sh success|failure
#
# Needs the GitHub CLI with a token that may write issues and read runs, and the variables of GitHub Actions.
set -euo pipefail

if [[ ${1:-} != success && ${1:-} != failure ]]; then
	sed -n '6s/^# //p' "$0" >&2
	exit 2
fi
# An older run can be started again. What it says is about an older master.
newer=$(gh api "repos/$GITHUB_REPOSITORY/actions/workflows/ci.yml/runs?branch=master&event=push&per_page=50" \
	--jq "[.workflow_runs[] | select(.run_number > $GITHUB_RUN_NUMBER and (.conclusion == \"success\" or .conclusion == \"failure\"))] | length")
if ((newer > 0)); then
	echo "A newer run has told already."
	exit
fi
title="master is red"
export GH_REPO=$GITHUB_REPOSITORY
run="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"
# Only one of a workflow counts, because everybody can open an issue with this title.
number=$(gh issue list --state open --author 'github-actions[bot]' --limit 100 --json number,title \
	--jq "[.[] | select(.title == \"$title\")][0].number // empty")

if [[ $1 == success ]]; then
	if [[ -n $number ]]; then gh issue close "$number" --comment "Green again with $GITHUB_SHA: $run"; fi
	exit
fi
failed=$(gh api --paginate "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/jobs?per_page=100" \
	--jq '.jobs[] | select(.conclusion == "failure" or .conclusion == "timed_out") | "- [\(.name)](\(.html_url))"')
text="$GITHUB_SHA failed in [this run]($run):

$failed"
if [[ -n $number ]]; then
	gh issue comment "$number" --body "$text"
else
	gh issue create --title "$title" --assignee "$GITHUB_REPOSITORY_OWNER" --body "$text

A pull request runs only the newest PostgreSQL. To run all versions for a branch: \`gh workflow run ci.yml --ref BRANCH\`. This issue closes itself when master is green."
fi
