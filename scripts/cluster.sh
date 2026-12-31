#!/usr/bin/env bash
# Deploys the watcher and Prometheus to their kind cluster, creating the cluster
# if needed, and checks that they work. It exits with an error if any check fails. It never
# deletes the cluster.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

cluster=gym-tracker-watcher
node_image=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
image=gym-tracker-watcher:dev

k() { kubectl --context "kind-$cluster" --namespace default "$@"; }
step() { printf '\n== %s\n' "$*"; }
fail() { printf 'FAILED: %s\n' "$*" >&2; exit 1; }
trap 'printf "FAILED: line %s: %s\n" "$LINENO" "$BASH_COMMAND" >&2' ERR

# wait_for TRIES WHAT COMMAND... runs the command about once a second until it
# succeeds. It counts tries because WSL's clock can jump, which makes elapsed
# time unreliable.
wait_for() {
	local tries=$1 what=$2
	shift 2
	until "$@"; do
		((--tries > 0)) || fail "timed out waiting for $what${status:+; last answer: ${status:0:300}}"
		sleep 1
	done
}

# read_status PATH puts the /status of a Service or pod in $status, and succeeds
# once the newest result there is a successful check.
read_status() {
	local successful='^\[\{"startedAt":"[^"]*","up":true,'
	status=$(k get --raw "/api/v1/namespaces/default/$1/proxy/status" 2>&1) &&
		[[ $status =~ $successful ]]
}

# check_up PATH waits for a successful check to show there. The wait covers a
# second check: just after the cluster restarts, its DNS is not ready and the
# first one fails.
check_up() {
	status='no answer'
	wait_for 90 "a successful check at $1/status" read_status "$1"
	echo "${status%%\}*}}"
	status=
}

# running_pods APP prints the names of the app's running pods.
running_pods() { k get pods -l "app=$1" --field-selector=status.phase=Running -o jsonpath='{.items[*].metadata.name}'; }

# delete_pod APP deletes the app's pod, waits for its replacement to be ready and
# puts the replacement's name in $new.
delete_pod() {
	local app=$1 old
	old=$(running_pods "$app")
	k delete pod "$old" --timeout=60s
	replaced() { new=$(running_pods "$app") && [[ -n $new && $new != "$old" ]]; }
	wait_for 60 "a replacement $app pod" replaced
	k wait --for=condition=Ready "pod/$new" --timeout=60s
}

# read_prometheus PATH PATTERN puts what Prometheus's API answers at PATH, under
# a Service or pod, in $status, and succeeds once it matches the pattern.
read_prometheus() {
	status=$(k get --raw "/api/v1/namespaces/default/$1" 2>&1) && [[ $status =~ $2 ]]
}

step "Cluster $cluster"
if [[ -z $(kind get nodes --name "$cluster" 2>/dev/null) ]]; then
	kind create cluster --name "$cluster" --image "$node_image" --wait 2m
else
	# The node is stopped after WSL has stopped Ubuntu. Starting a running node
	# does nothing.
	docker start "$cluster-control-plane" >/dev/null
fi
api_ready() { k get --raw /readyz >/dev/null 2>&1; }
wait_for 120 "the Kubernetes API" api_ready

step "Build the image and load it into the cluster"
# Without provenance, an unchanged image keeps its ID, so reruns don't pile up
# copies of it.
docker build --quiet --provenance=false --tag "$image" .
kind load docker-image "$image" --name "$cluster"

step "Deploy"
k apply -f k8s/
# The image tag never changes, and a changed ConfigMap doesn't restart pods, so
# only a restart is sure to run what was just built and applied.
# Nor does a changed Prometheus configuration.
k rollout restart deployment/watcher deployment/prometheus
k rollout status deployment/watcher --timeout=90s
# The first time, this pulls Prometheus's image.
k rollout status deployment/prometheus --timeout=5m

step "Check that /status shows a successful check of the live site"
check_up services/watcher:http

step "Delete the watcher pod and check that its replacement resumes checking"
delete_pod watcher
# Results are held in memory, so any result here is one the new pod made.
check_up "pods/$new:8080"

step "Check that Prometheus is collecting the watcher's metrics"
api=services/prometheus:http/proxy/api/v1
# What Prometheus is scraping now, whatever its history holds.
target='"scrapeUrl":"http://watcher:8080/metrics",.*"health":"up"'
status='no answer'
wait_for 90 "Prometheus to scrape the watcher" read_prometheus "$api/targets?state=active" "$target"
echo "Prometheus scrapes http://watcher:8080/metrics"
# The successful checks it has stored, ending with the newest sample: its time in
# seconds and its value.
series='watcher_checks_total%7Bjob%3D%22watcher%22%2Cresult%3D%22succeeded%22%7D%5B5m%5D'
newest='\[([0-9.]+),"([1-9][0-9]*)"\]\]'
wait_for 90 "a sample of a successful check in Prometheus" read_prometheus "$api/query?query=$series" "$newest"
at=${BASH_REMATCH[1]}
sample="[$at,\"${BASH_REMATCH[2]}\"]"
status=
echo "A sample of watcher_checks_total{result=\"succeeded\"}: $sample"

step "Delete the Prometheus pod and check that its history is still there"
delete_pod prometheus
# Asking as of the sample's own time finds it whatever the clock says now, and
# only the history holds a sample with that time.
kept() { status=$(k get --raw "/api/v1/namespaces/default/pods/$new:9090/proxy/api/v1/query?query=$series&time=$at" 2>&1) && [[ $status == *"$sample"* ]]; }
status='no answer'
wait_for 30 "the sample $sample from before the deletion" kept
status=
echo "The replacement pod still has $sample"

step "PASSED"
