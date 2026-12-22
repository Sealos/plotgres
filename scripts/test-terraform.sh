#!/usr/bin/env bash
# Checks the Terraform module and its examples without a cluster. The tests use
# mocks in place of the providers.
# usage: scripts/test-terraform.sh [terraform or tofu]
set -euo pipefail

terraform=${1:-terraform}
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/plotgres-terraform.XXXXXX")
trap 'rm -rf "$work"' EXIT
# Nothing here needs a cluster. This file does not exist, so none can be reached.
# shellcheck disable=SC2046 # One argument for each name.
unset $(compgen -e | grep -E '^(HELM_KUBE|KUBE|TF_)') HELM_NAMESPACE
export KUBECONFIG="$work/none"
export TF_IN_AUTOMATION=1 TF_PLUGIN_CACHE_DIR="$work/plugins"
mkdir "$TF_PLUGIN_CACHE_DIR"

"$terraform" version
"$terraform" fmt -check -diff -recursive "$root/terraform"

# In a copy, so that nothing is left in the repository. A test reads the chart.
mkdir -p "$work/charts/plotgres"
cp "$root/charts/plotgres/Chart.yaml" "$work/charts/plotgres/"
(cd "$root" && git ls-files --cached --others --exclude-standard -z terraform | xargs -0 tar -cf -) | tar -xf - -C "$work"

for module in "$work/terraform" "$work"/terraform/examples/*/; do
  echo "Validate ${module#"$work/"}"
  "$terraform" -chdir="$module" init -backend=false -input=false >"$work/output" || {
    cat "$work/output"
    exit 1
  }
  "$terraform" -chdir="$module" validate
done

"$terraform" -chdir="$work/terraform" test
