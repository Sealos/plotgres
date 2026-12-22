#!/usr/bin/env bash
# Installs the Helm chart with a local image into a new kind cluster with a real
# PostgreSQL, and uses Plotgres through its Service. The cluster has its own
# configuration file, so no other cluster can be reached, and is deleted at the end.
# usage: scripts/test-chart.sh IMAGE
set -euo pipefail

image=$1
cluster=${CHART_TEST_CLUSTER:-plotgres-chart-$$}
context=kind-$cluster
node=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
gateway_api=https://raw.githubusercontent.com/kubernetes-sigs/gateway-api/1f723f2ee5474d6d375cecabe132415ed3ad0bef/config/crd/standard
root=$(cd "$(dirname "$0")/.." && pwd)
chart=$root/charts/plotgres
work=$(mktemp -d "${TMPDIR:-/tmp}/plotgres-chart.XXXXXX")
# Never the configuration of the person who runs this. Helm also reads variables
# such as HELM_KUBEAPISERVER, which win over the file.
# shellcheck disable=SC2046 # One argument for each name.
unset $(compgen -e | grep -E '^(HELM_KUBE|KUBE)') HELM_NAMESPACE
export KUBECONFIG="$work/kubeconfig"
server=none.invalid # Set once the cluster exists.
node_id=            # The container of the cluster that this run created.
failures=0

# Every command names the file, the context and the address.
kubectl() { command kubectl --kubeconfig "$KUBECONFIG" --context "$context" --server "$server" "$@"; }
helm() { command helm --kubeconfig "$KUBECONFIG" --kube-context "$context" --kube-apiserver "$server" "$@"; }
find_node() { docker inspect --format '{{.Id}}' "$cluster-control-plane" 2>/dev/null || true; }

cleanup() {
  local status=$?
  if [[ -n $node_id ]]; then
    if ((status != 0)); then
      kubectl get pods --all-namespaces || true
      kubectl --namespace plotgres describe pods || true
      # The log contains the setup token, which is worthless once the cluster is gone.
      kubectl --namespace plotgres logs --selector app.kubernetes.io/name=plotgres --all-containers --tail 50 || true
    fi
    # On a busy machine, Docker sometimes needs several attempts to stop the node.
    for _ in 1 2 3 4 5 6; do
      if [[ $(find_node) != "$node_id" ]]; then
        echo "$cluster is no longer the cluster that this run created, so it stays." >&2
        break
      fi
      if kind delete cluster --name "$cluster" --kubeconfig "$KUBECONFIG"; then break; fi
      sleep 5
    done
    if [[ $(find_node) == "$node_id" ]]; then
      echo "The cluster is still there. Run: kind delete cluster --name $cluster" >&2
      status=1
    fi
  fi
  rm -rf "$work"
  exit "$status"
}
trap cleanup EXIT

check() { # check NAME ACTUAL EXPECTED
  if [[ "$2" == "$3" ]]; then
    printf 'ok    %-52s %s\n' "$1" "$2"
  else
    printf 'FAIL  %-52s got "%s", want "%s"\n' "$1" "$2" "$3"
    failures=$((failures + 1))
  fi
}

step() { printf '\n%s (%ss)\n' "$1" "$SECONDS"; }

step 'Create the cluster'
clusters=$(kind get clusters) # Stops here if the list cannot be read.
if grep --quiet --line-regexp --fixed-strings "$cluster" <<<"$clusters"; then
  echo "A kind cluster called $cluster exists already. This script uses only one that it creates." >&2
  exit 1
fi
# If this fails, kind removes what it started.
kind create cluster --quiet --name "$cluster" --kubeconfig "$KUBECONFIG" --image "$node" --wait 2m
node_id=$(find_node)
# A kind cluster listens on this machine, at the port of its container.
server=$(command kubectl --kubeconfig "$KUBECONFIG" --context "$context" config view --minify --output 'jsonpath={.clusters[0].cluster.server}')
for address in "$server" "$(helm env HELM_KUBEAPISERVER)"; do
  if [[ -z $node_id || $address != "https://$(docker port "$node_id" 6443/tcp)" || $address != https://127.0.0.1:* ]]; then
    echo "$context is at $address, which is not the cluster that this run created." >&2
    exit 1
  fi
done
kind load docker-image --name "$cluster" "$image"

step 'Validate the objects against the API server'
kubectl create namespace plotgres
# Refuses pods that do not follow the strictest standard of Kubernetes.
kubectl label namespace plotgres pod-security.kubernetes.io/enforce=restricted
kubectl create namespace database
kubectl create namespace clients
kubectl apply --filename "$gateway_api/gateway.networking.k8s.io_httproutes.yaml"
kubectl wait --for condition=Established --timeout 1m crd/httproutes.gateway.networking.k8s.io
for values in "$chart"/ci/*-values.yaml; do
  helm template release "$chart" --namespace plotgres --values "$values" >"$work/rendered.yaml"
  if kubectl apply --dry-run=server --validate=strict --filename "$work/rendered.yaml" >"$work/output" 2>&1; then
    result=valid
  else
    result=invalid
    cat "$work/output"
  fi
  check "$(basename "$values")" "$result" valid
done

step 'Start PostgreSQL with TLS'
database=postgres.database.svc
# Needs encoding in an address, and Kubernetes would replace the end in a plain value.
# shellcheck disable=SC2016
password='p@ss/w:rd %41 $(HOME)'
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=$database" -addext "subjectAltName=DNS:$database" \
  -keyout "$work/tls.key" -out "$work/tls.crt" 2>/dev/null
kubectl --namespace database create secret generic postgres --from-literal "password=$password" \
  --from-file "$work/tls.key" --from-file "$work/tls.crt"
kubectl --namespace plotgres create configmap database-ca --from-file "ca.crt=$work/tls.crt"
kubectl --namespace database apply --filename - <<'YAML'
apiVersion: v1
kind: Service
metadata: { name: postgres }
spec:
  selector: { app: postgres }
  ports: [{ port: 5432 }]
---
apiVersion: apps/v1
kind: Deployment
metadata: { name: postgres }
spec:
  selector: { matchLabels: { app: postgres } }
  template:
    metadata: { labels: { app: postgres } }
    spec:
      securityContext: { fsGroup: 70 }
      containers:
        - name: postgres
          image: postgres:18-alpine
          args: [-c, ssl=on, -c, ssl_cert_file=/tls/tls.crt, -c, ssl_key_file=/tls/tls.key]
          env:
            - { name: POSTGRES_USER, value: plotgres }
            - { name: POSTGRES_PASSWORD, valueFrom: { secretKeyRef: { name: postgres, key: password } } }
          readinessProbe:
            exec: { command: [pg_isready, -h, 127.0.0.1, -U, plotgres] }
            periodSeconds: 1
            failureThreshold: 60
          volumeMounts: [{ name: tls, mountPath: /tls }]
      volumes:
        - name: tls
          secret: { secretName: postgres, defaultMode: 0640 }
YAML
curl_image=curlimages/curl:8.24.0@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c
for namespace in clients database; do
  kubectl --namespace "$namespace" run curl --image "$curl_image" --restart Never --command -- sleep 3600
done
kubectl --namespace database rollout status --timeout 3m deployment/postgres
kubectl --namespace clients wait --for condition=Ready --timeout 2m pod/curl
kubectl --namespace database wait --for condition=Ready --timeout 2m pod/curl

step 'Install'
url=http://plotgres.plotgres.svc
cat >"$work/values.yaml" <<YAML
image: { repository: "${image%:*}", tag: "${image##*:}", pullPolicy: Never }
database:
  host: $database
  sslMode: verify-full
  sslRootCert: /etc/plotgres/database-ca/ca.crt
extraVolumes:
  - name: database-ca
    configMap: { name: database-ca }
extraVolumeMounts:
  - name: database-ca
    mountPath: /etc/plotgres/database-ca
settings:
  publicUrl: $url
YAML
printf %s "$password" >"$work/password"
first_key=$(openssl rand -base64 32)
second_key=$(openssl rand -base64 32)

deploy() { # deploy HELM_OPTIONS...
  helm upgrade --install plotgres "$chart" --namespace plotgres --values "$work/values.yaml" \
    --set-file "database.password=$work/password" --wait --timeout 3m "$@" >"$work/notes"
}
# request PATH [CURL OPTIONS]: prints the status and leaves $work/response with the headers and body
request() {
  local path=$1
  shift
  kubectl --namespace clients exec curl -- curl --silent --include --max-time 10 --write-out '\n%{http_code}' "$@" "$url$path" \
    >"$work/response" || true
  tail -n 1 "$work/response"
}
post() { request "$1" --header 'Content-Type: application/json' --data "$2" "${@:3}"; }
pods() { kubectl --namespace plotgres get pods --selector app.kubernetes.io/instance=plotgres --output name | sort; }
# Old pods still end for a while after an upgrade.
wait_for_pods() { # wait_for_pods COUNT
  for _ in $(seq 60); do
    if [[ $(pods | wc -l) -eq $1 ]]; then return; fi
    sleep 1
  done
}

deploy --set "encryptionKey.value=$first_key"
check 'ready through the Service' "$(request /readyz)" 200
# The command that the notes show, without its context.
command=$(sed -n 's/^  kubectl \(.*setup_token.*\)/kubectl \1/p' "$work/notes")
token=$(eval "$command" | sed -n 's/.*"setup_token":"\([^"]*\)".*/\1/p')
check 'the notes find the setup token' "$([[ -n $token ]] && echo found)" found
# In variables, because bash 3 expands braces inside nested quotes.
sign_in='{"email":"admin@example.com","password":"chart test password"}'
setup="${sign_in%?},\"name\":\"Admin\",\"token\":\"$token\"}"
check 'secret values in the notes' "$(grep --count --fixed-strings -e "$first_key" -e "$password" "$work/notes" || true)" 0
check 'first-run setup' "$(post /api/setup "$setup")" 201
sign_in() { post /api/session "$sign_in"; }
check 'sign in' "$(sign_in)" 200
session=$(tr -d '\r' <"$work/response" | sed -n 's/^[Ss]et-[Cc]ookie: \([^;]*\).*/\1/p')
check 'account' "$(request /api/account --header "Cookie: $session")" 200
check 'pods with a service account token' \
  "$(kubectl --namespace plotgres get pods --output yaml | grep --count kube-api-access || true)" 0

# While something changes, every request must succeed. Each uses a new connection.
start_requests() {
  kubectl --namespace clients exec curl -- sh -c "rm -f /tmp/stop /tmp/done /tmp/log; (while [ ! -f /tmp/stop ]; do
    curl --silent --output /dev/null --max-time 10 --write-out '%{http_code}\n' $url/readyz >>/tmp/log; sleep 0.05; done; touch /tmp/done) >/dev/null 2>&1 &"
}
stop_requests() { # stop_requests NAME
  # One more than the time limit of a request, so that a stuck one is counted.
  kubectl --namespace clients exec curl -- sh -c 'touch /tmp/stop
    for _ in $(seq 11); do [ -f /tmp/done ] && break; sleep 1; done; cat /tmp/log' >"$work/log"
  check "$1: failed requests" "$(grep --count --invert-match '^200$' "$work/log" || true)" 0
  check "$1: enough requests" "$(($(wc -l <"$work/log") > 50))" 1
  echo "      $(wc -l <"$work/log" | tr -d ' ') requests"
}

step 'Upgrade with a changed setting and a second replica'
start_requests
deploy --set "encryptionKey.value=$first_key" --set settings.logLevel=debug,replicaCount=2
# Until the last old pod is gone.
wait_for_pods 2
stop_requests 'upgrade'
check 'replicas' "$(pods | wc -l | tr -d ' ')" 2
for pod in $(pods); do
  kubectl --namespace plotgres logs "$pod" >"$work/log"
  check 'the setting applies' "$(grep --quiet '"level":"DEBUG"' "$work/log" && echo debug)" debug
done
for _ in 1 2 3 4; do check 'session on two replicas' "$(request /api/account --header "Cookie: $session")" 200; done

step 'Change the Secret of the chart'
before=$(pods)
start_requests
deploy --set "encryptionKey.value=$second_key,previousEncryptionKeys.values={$first_key}" --set replicaCount=2
wait_for_pods 2
stop_requests 'new key'
check 'pods that were not replaced' "$(comm -12 <(echo "$before") <(pods))" ''
check 'sign in' "$(sign_in)" 200

step 'Replace the encryption key in a Secret of the user'
# In the order of the guide, with a pod lost at each point in between.
third_key=$(openssl rand -base64 32)
patch_keys() { kubectl --namespace plotgres patch secret keys --patch "{\"stringData\": {$1}}"; }
lose_pod() { # lose_pod WHEN
  local pod
  pod=$(pods | head -n 1)
  kubectl --namespace plotgres delete "$pod" # Waits until it is gone.
  kubectl --namespace plotgres rollout status --timeout 2m deployment/plotgres
  check "ready without the lost pod, $1" "$(comm -12 <(echo "$pod") <(pods))$(request /readyz)" 200
}
kubectl --namespace plotgres create secret generic keys --from-literal "PLOTGRES_ENCRYPTION_KEY=$second_key"
deploy --set encryptionKey.existingSecret.name=keys,replicaCount=2
wait_for_pods 2
start_requests
patch_keys "\"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS\": \"$second_key,$third_key\""
lose_pod 'before the upgrade'
deploy --set encryptionKey.existingSecret.name=keys,previousEncryptionKeys.existingSecret.name=keys,replicaCount=2
wait_for_pods 2
patch_keys "\"PLOTGRES_ENCRYPTION_KEY\": \"$third_key\""
lose_pod 'before the restart'
kubectl --namespace plotgres rollout restart deployment/plotgres
kubectl --namespace plotgres rollout status --timeout 3m deployment/plotgres
wait_for_pods 2
stop_requests 'the order of the guide'
check 'restarts of containers' "$(kubectl --namespace plotgres get pods --output 'jsonpath={.items[*].status.containerStatuses[*].restartCount}')" '0 0'
check 'sign in' "$(sign_in)" 200

step 'Restrict the network'
cat >>"$work/values.yaml" <<'YAML'
networkPolicy:
  enabled: true
  ingressFrom:
    - namespaceSelector: { matchLabels: { kubernetes.io/metadata.name: clients } }
  egress:
    - to: [{ namespaceSelector: { matchLabels: { kubernetes.io/metadata.name: database } } }]
      ports: [{ port: 5432 }]
podDisruptionBudget: { enabled: true }
YAML
blocked() { kubectl --namespace database exec curl -- curl --silent --output /dev/null --max-time 3 "$url/healthz" >/dev/null 2>&1 && echo open || echo blocked; }
check 'another namespace, before' "$(blocked)" open
deploy --set encryptionKey.existingSecret.name=keys,replicaCount=2
for _ in $(seq 20); do if [[ $(blocked) == blocked ]]; then break; fi; sleep 1; done
check 'another namespace' "$(blocked)" blocked
check 'the allowed namespace' "$(request /readyz)" 200
check 'sign in' "$(sign_in)" 200
check 'disruptions allowed' "$(kubectl --namespace plotgres get poddisruptionbudget plotgres --output 'jsonpath={.status.disruptionsAllowed}')" 1

step 'Uninstall'
helm uninstall plotgres --namespace plotgres --wait --timeout 2m
check 'objects left' "$(kubectl --namespace plotgres get \
  deployments,services,secrets,serviceaccounts,networkpolicies,poddisruptionbudgets,ingresses,httproutes \
  --selector app.kubernetes.io/instance=plotgres --output name | wc -l | tr -d ' ')" 0

echo
if ((failures > 0)); then
  echo "$failures checks failed (${SECONDS}s)"
  exit 1
fi
echo "All checks passed in ${SECONDS}s."
