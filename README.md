# gym-tracker-watcher

A small Go service, running on Kubernetes, that checks whether
[gym-tracker](https://jmadkins99.github.io/gym-tracker/) is up and how fast it
loads.

**Status:** planned. Nothing is built yet.

## What it will do

Once a minute, it checks that the live page and its main script load, and how
long the page takes. It logs every check and serves the recent results as JSON
at `/status`.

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
