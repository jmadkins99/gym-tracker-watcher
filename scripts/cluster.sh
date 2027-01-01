#!/usr/bin/env bash
# usage: cluster.sh [--version COMMIT | --local]
# Tests the objective's queries, deploys the watcher, Prometheus and Grafana to
# their kind cluster, creating the cluster if needed, and checks that they work.
# It exits with an error if any check fails. It never deletes the cluster.
# With a grafana-cloud.env file, Prometheus also pushes the watcher's metrics to
# Grafana Cloud, and the script checks that they arrive.
# The watcher runs the image published for the checked-out commit. --version
# runs the one published for another commit, given by its full ID, and --local
# one built from the working tree. Everything else that is deployed always comes
# from the working tree.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

cluster=gym-tracker-watcher
node_image=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
# Where CI publishes the watcher's image, labelled with the commit it was built
# from.
repository=jmadkins99/gym-tracker-watcher
# The image Prometheus runs as, which also holds its rule tester.
prometheus_image=$(sed -n 's/^ *image: \(prom\/prometheus:.*\)$/\1/p' k8s/prometheus.yaml)

k() { kubectl --context "kind-$cluster" --namespace default "$@"; }
step() { printf '\n== %s\n' "$*"; }
fail() { printf 'FAILED: %s\n' "$*" >&2; exit 1; }
trap 'printf "FAILED: line %s: %s\n" "$LINENO" "$BASH_COMMAND" >&2' ERR

usage='usage: scripts/cluster.sh [--version COMMIT | --local]'
local_build=
commit=
case "$#:${1-}" in
0:) ;;
1:--local) local_build=yes ;;
2:--version)
	commit=$2
	[[ $commit =~ ^[0-9a-f]{40}$ ]] ||
		fail "--version takes a full commit ID, as 'git rev-parse COMMIT' prints it, not '$commit'"
	;;
*) fail "$usage" ;;
esac

# The push's settings and tokens. They are never exported, printed or put in a
# command's arguments, which other processes can read.
cloud_file=grafana-cloud.env
push=
declare -A cloud=()
if [[ -f $cloud_file ]]; then
	# Read, not sourced, so that a mistake in it can't run or be printed.
	while IFS= read -r line || [[ -n $line ]]; do
		line=${line%$'\r'}
		[[ $line == GRAFANA_CLOUD_*=* ]] && cloud[${line%%=*}]=${line#*=}
	done <"$cloud_file"
	missing=
	for name in GRAFANA_CLOUD_{PUSH_URL,QUERY_URL,USERNAME,PUSH_TOKEN,READ_TOKEN}; do
		[[ -n ${cloud[$name]:-} ]] || missing+=" $name"
	done
	[[ -z $missing ]] || fail "$cloud_file has no value for:$missing"
	push=yes
fi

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

# configmap NAME FILE puts the file in a ConfigMap, where a pod can read it.
configmap() { k create configmap "$1" --from-file="$2" --dry-run=client -o yaml | k apply -f -; }

# prometheus_config prints Prometheus's configuration, with the push if it is on.
prometheus_config() {
	cat prometheus/prometheus.yml
	if [[ -n $push ]]; then
		local remote_write
		remote_write=$(<prometheus/remote_write.yml)
		printf '%s\n' "${remote_write//GRAFANA_CLOUD_PUSH_URL/${cloud[GRAFANA_CLOUD_PUSH_URL]}}"
	fi
}

# read_cloud QUERY succeeds once Grafana Cloud has a result for the query, and
# puts what it answered with in $status.
read_cloud() {
	local answer
	# The token goes to curl on its standard input.
	answer=$(printf 'user = "%s:%s"\n' "${cloud[GRAFANA_CLOUD_USERNAME]}" "${cloud[GRAFANA_CLOUD_READ_TOKEN]}" |
		curl --silent --config - --max-time 10 --write-out '\n%{http_code}' --data-urlencode "query=$1" \
			"${cloud[GRAFANA_CLOUD_QUERY_URL]}/api/v1/query") || true
	status="HTTP ${answer##*$'\n'}"
	[[ $answer == *'"value":['* ]]
}

# Asked before anything on the cluster changes.
if [[ -z $local_build ]]; then
	step "Find the published image"
	checked_out=
	if [[ -z $commit ]]; then
		commit=$(git rev-parse HEAD)
		checked_out=yes
	fi
	image=ghcr.io/$repository:$commit
	answer=$(bash scripts/image-published.sh "$repository" "$commit") ||
		fail "couldn't ask the registry whether $image is published; the cluster is unchanged"
	[[ $answer == published=true* ]] ||
		fail "there is no published image $image. Only commits merged to main have one. Choose another with --version COMMIT, or build the working tree with --local"
	digest=${answer##*digest=}
	echo "$image is published, with digest $digest"
	if [[ -n $checked_out ]]; then
		changed=$(git status --porcelain -- '*.go' go.mod go.sum Dockerfile)
		[[ -z $changed ]] ||
			printf 'WARNING: these uncommitted changes are not in that image (--local builds them):\n%s\n' "$changed"
	fi
fi

step "Test the objective's queries with known numbers"
docker run --rm --entrypoint promtool --volume "$PWD/prometheus:/rules:ro" "$prometheus_image" test rules /rules/rules_test.yml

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

if [[ -n $local_build ]]; then
	step "Build the image and load it into the cluster"
	# Without provenance, an unchanged image keeps its ID, so reruns don't pile up
	# copies of it.
	docker build --quiet --provenance=false --tag gym-tracker-watcher:dev .
	# The tag is made from the ID of the image's contents, so that a tag of the
	# same name can't stand for an older build.
	manifest=$(docker save gym-tracker-watcher:dev | tar -xO manifest.json)
	[[ $manifest =~ \"Config\":\"[^\"]*([0-9a-f]{64}) ]] || fail "can't find the built image's ID"
	id=sha256:${BASH_REMATCH[1]}
	image=gym-tracker-watcher:local-${BASH_REMATCH[1]:0:12}
	docker tag gym-tracker-watcher:dev "$image"
	kind load docker-image "$image" --name "$cluster"
fi

step "Deploy"
configmap prometheus-rules prometheus/rules.yml
configmap grafana-dashboard grafana/dashboard.json
configmap prometheus prometheus.yml=<(prometheus_config)
if [[ -n $push ]]; then
	# Server-side, so that no annotation keeps a second copy of the token.
	k create secret generic prometheus-push \
		--from-file=username=<(printf %s "${cloud[GRAFANA_CLOUD_USERNAME]}") \
		--from-file=password=<(printf %s "${cloud[GRAFANA_CLOUD_PUSH_TOKEN]}") \
		--dry-run=client -o yaml | k apply --server-side -f -
	echo "The push to Grafana Cloud is on"
else
	k delete secret prometheus-push --ignore-not-found
	echo "The push to Grafana Cloud is off: there is no $cloud_file"
fi
for manifest in k8s/*.yaml; do
	sed "s|image: WATCHER_IMAGE\$|image: $image|" "$manifest" | k apply -f -
done
# A changed ConfigMap doesn't restart pods, so only a restart is sure to run with
# the watcher's settings, Prometheus's configuration and rules, and Grafana's
# files as just applied.
k rollout restart deployment/watcher deployment/prometheus deployment/grafana
k rollout status deployment/watcher --timeout=90s
# The first time, this pulls Prometheus's image.
k rollout status deployment/prometheus --timeout=5m
# By the clock the samples are stamped with, which the cluster shares.
deployed=$(date +%s)
k rollout status deployment/grafana --timeout=5m

step "Check that the watcher is running the chosen image"
pod=$(running_pods watcher)
named=$(k get pod "$pod" -o jsonpath='{.spec.containers[0].image}')
[[ $named == "$image" ]] || fail "the watcher's pod names $named, not $image"
# The name alone doesn't show what is in it, so compare what the node runs.
if [[ -n $local_build ]]; then
	# Asked of the container, as the pod only gives a name that loading made up.
	container=$(k get pod "$pod" -o jsonpath='{.status.containerStatuses[0].containerID}')
	running=$(docker exec "$cluster-control-plane" crictl inspect --output go-template --template '{{.status.imageId}}' "${container#containerd://}")
	[[ $running == "$id" ]] || fail "the watcher runs image $running, not the one just built, $id"
	echo "$pod runs $image, whose ID is $running"
else
	running=$(k get pod "$pod" -o jsonpath='{.status.containerStatuses[0].imageID}')
	[[ $running == *"@$digest" ]] || fail "the watcher runs $running, not the published $digest"
	echo "$pod runs $image: $running"
fi

step "Check that /status shows a successful check of the live site"
check_up services/watcher:http

step "Delete the watcher pod and check that its replacement resumes checking"
delete_pod watcher
# The old pod is gone and results are held in memory, so any result here is one
# the new pod made.
check_up services/watcher:http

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

step "Check that Grafana has the dashboard and the objective has a value"
grafana=services/grafana:http/proxy
dashboard=$(k get --raw "/api/v1/namespaces/default/$grafana/api/dashboards/uid/watcher")
[[ $dashboard == *'"provisioned":true'* ]] || fail "the dashboard is not the one from the repo's file"
echo "Grafana has the dashboard from grafana/dashboard.json"
# Asked through Grafana's data source, as the dashboard asks. Each name must be
# one the dashboard shows.
value='"value":\[[0-9.]+,"(-?[0-9][0-9.e+-]*)"\]'
for query in watcher:check_success:ratio7d watcher:error_budget_remaining:ratio7d watcher:checks:increase7d; do
	[[ $dashboard == *"\"expr\":\"$query\""* ]] || fail "the dashboard doesn't show $query"
	status='no answer'
	# A new cluster has no value until Prometheus has seen a counter go up, which
	# takes the watcher's second check.
	wait_for 150 "a value of $query" read_prometheus "$grafana/api/datasources/proxy/uid/prometheus/api/v1/query?query=$query" "$value"
	echo "$query is ${BASH_REMATCH[1]}"
done
status=
# What shows that the watcher has stopped.
for query in watcher_last_check_finished_timestamp_seconds 'up%7Bjob%3D%22watcher%22%7D'; do
	status='no answer'
	wait_for 90 "a value of $query" read_prometheus "$grafana/api/datasources/proxy/uid/prometheus/api/v1/query?query=$query" "$value"
	echo "${query%%%*} is ${BASH_REMATCH[1]}"
done
status=

step "Check that viewing needs no sign-in, and that nobody can edit or sign in"
[[ $dashboard == *'"canSave":false'* && $dashboard == *'"canEdit":false'* ]] ||
	fail "a visitor can edit the dashboard"
# The API server's proxy drops passwords, so these go through a port forward.
forward=$(mktemp)
k port-forward service/grafana :3000 >"$forward" 2>&1 &
forward_pid=$!
trap 'kill "$forward_pid" 2>/dev/null || true; rm -f "$forward"' EXIT
forwarding() { [[ $(<"$forward") =~ 127\.0\.0\.1:([0-9]+) ]]; }
wait_for 30 "a port forward to Grafana" forwarding
address=http://127.0.0.1:${BASH_REMATCH[1]}
# expect CODE WHAT CURL_ARGUMENTS... fails unless Grafana answers with the code.
expect() {
	local code=$1 what=$2 got
	shift 2
	got=$(curl --silent --output /dev/null --write-out '%{http_code}' --max-time 10 "$@")
	[[ $got == "$code" ]] || fail "$what: Grafana answered $got, not $code"
	echo "$what: $got"
}
json='Content-Type: application/json'
expect 200 "A visitor views the dashboard" "$address/api/dashboards/uid/watcher"
expect 403 "A visitor saves a dashboard" -H "$json" -d '{"dashboard":{"title":"edited"}}' "$address/api/dashboards/db"
expect 403 "A visitor deletes the dashboard" -X DELETE "$address/api/dashboards/uid/watcher"
expect 403 "The default admin password reads the settings" -u admin:admin "$address/api/admin/settings"
expect 400 "The default admin password signs in" -H "$json" -d '{"user":"admin","password":"admin"}' "$address/login"

if [[ -n $push ]]; then
	step "Check that a sample from after the deployment has reached Grafana Cloud"
	status='no answer'
	wait_for 30 "a new sample in Grafana Cloud (the local checks passed; see kubectl logs deployment/prometheus)" \
		read_cloud "timestamp(up{job=\"watcher\"}) > $deployed"
	status=
	echo "Grafana Cloud has a sample from after the deployment"
	step "PASSED"
else
	step "PASSED, with the push to Grafana Cloud off"
fi
