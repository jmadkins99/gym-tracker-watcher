# Design decisions

Settled with Josh on 2026-12-29.

## Stage 1: Go and Kubernetes

- **Checks:** whether the live gym-tracker page loads, how long it takes, and
  whether its main script loads. Sign-in and Firestore are left out, and
  gym-tracker itself is not changed.
- **Results:** each check is logged. `/status` serves recent results as JSON
  from memory, so a restart loses them. There is no database, dashboard or
  alert.
- **Defaults:** one check a minute, a 10-second timeout and the last 100
  results. All three are settings.
- **Cluster:** a local kind cluster inside WSL.
- **Kubernetes files:** plain YAML for a Deployment, a Service, a ConfigMap,
  health probes, and CPU and memory limits. It runs one copy, because each copy
  would keep its own results.
- **CI:** GitHub Actions runs the Go tests and `go vet` on each pull request.
  It does not deploy.

Stage 1 has five parts, each with its own lesson, and a mixed review at the end:

1. The Go checker
2. The web service and `/status`
3. The container image
4. The Deployment, Service and ConfigMap
5. Health probes, limits and fixing failures

## Stage 2: Prometheus, Grafana and one service level objective

Runs on the same local cluster, with the watcher publishing its results as
metrics. The spec holds its details.

## How it is built

Agents build the code in one implement-spec run, on one integration branch with
one pull request. Lessons come after the code and never hold up a pull request.

## Left out

- Any cloud provider, and so Terraform.
- Helm, Argo CD and service mesh.
- A Kubernetes operator that lets you declare a site to watch. It is a possible
  stage 3, once the basics are learned.

## Before the cluster can run

WSL can't start on Josh's PC yet. Virtualization is on in the firmware, but the
Windows feature Virtual Machine Platform looks to be off. Turning it on needs an
administrator command and a restart.
