#!/usr/bin/env bash
# Deploys the watcher to its kind cluster, creating the cluster if needed, and
# checks that it works. It exits with an error if any check fails. It never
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

watcher_pods() { k get pods -l app=watcher --field-selector=status.phase=Running -o jsonpath='{.items[*].metadata.name}'; }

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
k rollout restart deployment/watcher
k rollout status deployment/watcher --timeout=90s

step "Check that /status shows a successful check of the live site"
check_up services/watcher:http

step "Delete the watcher pod and check that its replacement resumes checking"
old=$(watcher_pods)
k delete pod "$old" --timeout=60s
replaced() { new=$(watcher_pods) && [[ -n $new && $new != "$old" ]]; }
wait_for 60 "a replacement pod" replaced
k wait --for=condition=Ready "pod/$new" --timeout=60s
# Results are held in memory, so any result here is one the new pod made.
check_up "pods/$new:8080"

step "PASSED"
