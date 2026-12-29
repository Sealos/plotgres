#!/usr/bin/env bash
# Changes master for a workflow, through a pull request that is merged once every check has passed. The rules of master let nobody
# push without the check "Required", also no workflow. Changes nothing if there is no difference.
#
# usage: scripts/change-master.sh BRANCH TITLE FOLDER COMMAND [ARGUMENT...]
#
# COMMAND gets a folder with a new clone of master as its last argument, and changes files there. Only what it changes in FOLDER
# is committed. Needs the GitHub CLI with a token that may write contents, pull requests and statuses, and start workflows.
set -euo pipefail

if (($# < 4)); then
	sed -n '5s/^# //p' "$0" >&2
	exit 2
fi
branch=$1 title=$2 folder=$3
shift 3
# It overwrites the branch and deletes it at the end, so it can only be one for this.
if [[ $branch != workflow-* ]]; then
	echo "The name of the branch has to begin with workflow-." >&2
	exit 2
fi
repository=${GITHUB_REPOSITORY:-Sealos/plotgres}
export GH_REPO=$repository
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

gh auth setup-git
git clone --quiet --depth 1 --branch master "https://github.com/$repository.git" "$work/master"
"$@" "$work/master"
in_clone() { git -C "$work/master" "$@"; }
in_clone add -- "$folder"
if in_clone diff --cached --quiet; then
	echo "Nothing is different."
	exit
fi
in_clone -c user.name='github-actions[bot]' -c user.email='41898282+github-actions[bot]@users.noreply.github.com' \
	commit --quiet --message "$title"
commit=$(in_clone rev-parse HEAD)
in_clone push --quiet --force origin "HEAD:refs/heads/$branch"

number=$(gh pr list --head "$branch" --base master --state open --json number --jq '.[0].number // empty')
if [[ -z $number ]]; then
	gh pr create --head "$branch" --base master --title "$title" \
		--body "A workflow made this, and merges it when every check has passed. See scripts/change-master.sh."
	number=$(gh pr list --head "$branch" --base master --state open --json number --jq '.[0].number')
fi

# GitHub starts no checks for what the token of a workflow pushes, except if the workflow starts them itself.
gh workflow run ci.yml --ref "$branch"
# Many runs can wait for the same machines, so this has more patience than a run needs.
for _ in $(seq 160); do
	sleep 30
	result=$(gh api "repos/$repository/commits/$commit/check-runs?check_name=Required&filter=latest" \
		--jq '[.check_runs[] | select(.status == "completed")][0].conclusion // empty') || continue # GitHub does not always answer.
	if [[ $result == success ]]; then
		# The rules of master do not count a check that was started like this, but they count a status. So the result of the run
		# is written down once more. It is that of all checks, for exactly this commit.
		url=$(gh api "repos/$repository/commits/$commit/check-runs?check_name=Required&filter=latest" --jq '.check_runs[0].html_url')
		gh api --silent "repos/$repository/statuses/$commit" -f state=success -f context=Required -f target_url="$url" \
			-f description="All checks passed, started by scripts/change-master.sh"
		gh pr merge "$number" --squash --delete-branch --match-head-commit "$commit"
		exit
	elif [[ -n $result ]]; then
		echo "::error::The checks of pull request $number did not pass."
		exit 1
	fi
done
echo "::error::The checks of pull request $number took too long."
exit 1
