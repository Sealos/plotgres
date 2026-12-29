#!/usr/bin/env bash
# Looks for known vulnerabilities.
#
# usage: scripts/scan.sh go COMMAND... | packages | image IMAGE
#
# COMMAND runs govulncheck. The other two need jq, and pnpm or Docker.
#
# It fails for a vulnerability that ships with Plotgres, matters and has a fix:
# - in Go, if Plotgres calls the vulnerable function;
# - in the `dependencies` of a package.json, or in the image, if it is high or
#   critical.
# It only reports the others, so that a new advisory for a development tool does not
# stop every pull request. With SCAN_STRICT=1, as once a week, it fails for
# everything that has a fix, and also if it could not look.
#
# .github/scanner/accepted.txt lists the ones that do not affect Plotgres.
set -euo pipefail

usage() {
	sed -n '4s/^# //p' "$0" >&2
	exit 2
}

cd "$(dirname "$0")/.."
strict=${SCAN_STRICT:-}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
touch "$work/found"
accepted=.github/scanner/accepted.txt
today=$(date -u +%F)
failed=
incomplete=

# A scan that fails, for example because of the network, stops nobody. But what may
# have broken it must not be merged. This needs the last two commits, see scripts/checks/plan.mjs.
must_work=$strict
if [[ ${GITHUB_EVENT_NAME:-} == pull_request ]] &&
	! git diff --quiet HEAD^1 HEAD -- scripts/scan.sh .github/scanner Makefile go.mod '*/package.json' '*/pnpm-*.yaml' .github/workflows/ci.yml; then
	must_work=1
fi

message() { # message error|warning TEXT
	if [[ ${GITHUB_ACTIONS:-} == true ]]; then echo "::$1::$2"; else echo "$1: $2"; fi
}

# What was found before still counts, so this does not end the script.
unavailable() {
	if [[ $must_work == 1 ]]; then
		message error "Could not look for vulnerabilities: $1"
		failed=1
	else
		message warning "Could not look for vulnerabilities: $1"
	fi
	incomplete=1
}

# Every scan writes one line for each vulnerability to $work/found, with tabs
# between: whether it ships and matters, the version with the fix or nothing, and a
# description.
scan_go() {
	"$@" -format json ./... >"$work/go.json" || { unavailable "govulncheck failed."; return; }
	jq --slurp --raw-output '
		(map(.osv // empty | {(.id): .summary}) | add) as $summaries
		| map(.finding // empty) | group_by(.osv)[]
		| (map(select(.trace[0].function)) | first) as $called
		| ($called // .[0])
		| [$called != null, .fixed_version // "",
			"\(.osv) in \(.trace[0].module) \(.trace[0].version // ""): \($summaries[.osv] // "") https://pkg.go.dev/vuln/\(.osv)"]
		| @tsv' "$work/go.json" >"$work/found"
}

scan_packages() {
	local folder
	for folder in web website e2e node; do
		# It also fails if it finds something. Only an answer has advisories.
		(cd "$folder" && pnpm audit --json) >"$work/audit.json" || true
		jq --exit-status '.advisories | type == "object"' "$work/audit.json" >/dev/null 2>&1 ||
			{ unavailable "pnpm audit failed in $folder."; continue; }
		jq --raw-output --arg folder "$folder" '
			.advisories[]
			| [any(.findings[]; .dev | not) and (.severity | IN("high", "critical")),
				(.patched_versions // "" | if . == "<0.0.0" then "" else . end),
				"\(.github_advisory_id) (\(.severity)) in \(.module_name) \(.findings[0].version), used by \($folder): \(.title) \(.url)"]
			| @tsv' "$work/audit.json" >>"$work/found"
	done
}

scan_image() {
	local scanner
	scanner=$(sed -n 's/^FROM //p' .github/scanner/Dockerfile)
	if ! docker save "$1" --output "$work/image.tar"; then
		message error "There is no image $1."
		failed=1 incomplete=1
		return
	fi
	# The scanner gets a file and not Docker's socket, which would give it the machine.
	docker run --rm --name "${DOCKER_PREFIX:-plotgres-dev}-scan-image" --volume "$work/image.tar:/image.tar:ro" \
		"$scanner" docker-archive:/image.tar --output json >"$work/image.json" || { unavailable "the image scanner failed."; return; }
	# Go modules are left to govulncheck, which knows what Plotgres calls. But once a
	# week the image is a published one, with older modules than the code here.
	jq --raw-output --arg strict "$strict" '
		.matches | map(select($strict == "1" or .artifact.type != "go-module"))
		| unique_by([.vulnerability.id, .artifact.name])[]
		| [(.vulnerability.severity | IN("High", "Critical")),
			(if .vulnerability.fix.state == "fixed" then .vulnerability.fix.versions[0] // "" else "" end),
			"\(.vulnerability.id) (\(.vulnerability.severity)) in \(.artifact.name) \(.artifact.version) of the image: \(.vulnerability.dataSource)"]
		| @tsv' "$work/image.json" >"$work/found"
}

# A mistake in the list must not hide anything, or accept it for ever. Of two lines
# for the same ID, the later date counts.
if grep --invert-match --extended-regexp '^(#.*|[^[:space:]#]+ [0-9]{4}-(0[1-9]|1[0-2])-[0-3][0-9] .*[^[:space:]].*)?$' "$accepted"; then
	message error "Write each line of $accepted as: ID YYYY-MM-DD reason"
	exit 1
fi

case "${1:-} $#" in
	"go 1") usage ;;
	go\ *) scan_go "${@:2}" ;;
	"packages 1") scan_packages ;;
	"image 2") scan_image "$2" ;;
	*) usage ;;
esac

# "read" would skip an empty field between tabs, so another character that no text has
# takes their place. @tsv has escaped line breaks, so an advisory cannot write lines of
# its own.
while IFS=$'\037' read -r matters fix description; do
	read -r until reason < <(awk -v id="${description%% *}" '$1 == id && $2 > until { until = $2; $1 = ""; line = $0 } END { print line }' "$accepted") || true
	if [[ -n $until && ! $today > $until ]]; then
		message warning "$description (accepted until $until: $reason)"
	elif [[ -z $fix ]]; then
		message warning "$description (no fix yet)"
	elif [[ $matters == true || $strict == 1 ]]; then
		message error "$description (fixed in $fix)"
		failed=1
	else
		message warning "$description (fixed in $fix)"
	fi
done < <(tr '\t' '\037' <"$work/found")
if [[ -n $failed ]]; then exit 1; fi
if [[ -z $incomplete && ! -s $work/found ]]; then echo "No known vulnerabilities."; fi
