#!/usr/bin/env bash
# Keeps one issue open for as long as a check finds something, and closes it when it does not any more. The issue belongs
# to the owner of the repository, whom GitHub then tells. A comment comes only if something is different.
#
# usage: scripts/keep-issue.sh TITLE [FILE]
#
# Without FILE, it only prints the text of the open issue, if there is one.
# FILE has what the check found, in Markdown, and is empty if all is well. Needs the GitHub CLI with a token that may write
# issues, and the variables of GitHub Actions.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || ( $# -eq 2 && ! -f $2 ) ]]; then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
title=$1
export GH_REPO=$GITHUB_REPOSITORY
run="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"
# Only one of a workflow counts, because everybody can open an issue with this title.
issue=$(gh issue list --state open --author 'github-actions[bot]' --limit 100 --json number,title,body |
	jq --arg title "$title" '[.[] | select(.title == $title)][0] // empty')
number=$(jq --raw-output '.number // empty' <<<"$issue")

if [[ $# -eq 1 ]]; then
	jq --raw-output '.body // empty' <<<"$issue"
	exit
fi
found=$(<"$2")
if [[ -z $found ]]; then
	if [[ -n $number ]]; then gh issue close "$number" --comment "Nothing is left of it: $run"; fi
	exit
fi
text="$found

[This run]($run) found it. A workflow looks once a week, and closes this issue when nothing is left. It replaces this text, so write notes as comments."
if [[ -z $number ]]; then
	gh issue create --title "$title" --assignee "$GITHUB_REPOSITORY_OWNER" --body "$text"
elif [[ $(jq --raw-output .body <<<"$issue" | tr -d '\r') != "$found"$'\n\n[This run]('* ]]; then
	gh issue edit "$number" --body "$text"
	gh issue comment "$number" --body "The list is different now: $run"
fi
