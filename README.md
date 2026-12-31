# gym-tracker-watcher

A small Go service, running on Kubernetes, that checks whether
[gym-tracker](https://jmadkins99.github.io/gym-tracker/) is up and how fast it
loads.

**Status:** stage 1 is built, and so is the first part of stage 2: the watcher
runs on the cluster and Prometheus collects its metrics. Grafana and the
objective are not built.

## What it will do

Once a minute, it checks that the live page and its main script load, and how
long the page takes. It logs every check and serves the recent results as JSON
at `/status`.

## Run it

In Ubuntu on WSL, with Docker, kubectl and kind installed and your user in the
`docker` group, run this from the repo:

```sh
./scripts/cluster.sh
```

It creates the kind cluster `gym-tracker-watcher` if needed, or starts it if it
is stopped. It then builds the image, deploys the watcher and Prometheus, and
checks that they work, which includes deleting each one's pod once.

To read `/status`, forward a port and open <http://localhost:8080/status>:

```sh
kubectl --context kind-gym-tracker-watcher port-forward service/watcher 8080:8080
```

To open Prometheus, forward its port and open <http://localhost:9090>:

```sh
kubectl --context kind-gym-tracker-watcher port-forward service/prometheus 9090:9090
```

It keeps 15 days of history, which survives its pod being replaced. Deleting the
cluster deletes the history.

The settings are in [k8s/configmap.yaml](k8s/configmap.yaml). After changing
one, apply it and restart the watcher, which also empties `/status`:

```sh
kubectl --context kind-gym-tracker-watcher apply -f k8s/configmap.yaml
kubectl --context kind-gym-tracker-watcher rollout restart deployment/watcher
```

WSL stops Ubuntu, and the cluster with it, soon after its last terminal closes,
so keep one open for as long as the watcher should check.

To delete the cluster:

```sh
kind delete cluster --name gym-tracker-watcher
```

## Why Kubernetes?

One small checker doesn't need Kubernetes. This project exists to learn how to
run a Go service on it. In production, an existing tool such as the Prometheus
Blackbox Exporter would be the better choice.

It runs on a local [kind](https://kind.sigs.k8s.io/) cluster, so it only
watches while that PC is on, and its history has gaps.

## Plan

1. Go and Kubernetes: the checker, `/status`, and the files to run it.
2. Prometheus, Grafana and one service level objective.

See [the design decisions](docs/design-decisions.md) for the details.
