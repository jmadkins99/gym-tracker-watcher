# Design decisions

Stages 1 and 2 were settled with Josh on 2026-12-29, and stage 3 on 2026-12-31
([#12](https://github.com/jmadkins99/gym-tracker-watcher/issues/12)).

## Stage 1: Go and Kubernetes

- **Checks:** whether the live gym-tracker page loads, how long it takes, and
  whether its main script loads. Sign-in and Firestore are left out, and
  gym-tracker itself is not changed.
- **Results:** each check is logged. `/status` serves recent results as JSON
  from memory, so a restart loses them. There is no database. Stage 2 adds the
  dashboard, and stage 3 the alerts.
- **Defaults:** one check a minute, a 10-second timeout and the last 100
  results. All three are settings.
- **Cluster:** a local kind cluster inside WSL.
- **Kubernetes files:** plain YAML for a Deployment, a Service, a ConfigMap,
  health probes, and CPU and memory limits. It runs one copy, because each copy
  would keep its own results.
- **CI:** GitHub Actions runs the Go tests with the race detector and
  `go vet` on each pull request. It does not deploy.

## Stage 2: Prometheus, Grafana and one service level objective

Runs on the same local cluster, with the watcher publishing its results as
metrics.

- **Install:** Prometheus and Grafana run from plain YAML files.
- **Dashboard:** one Grafana dashboard shows uptime, load time and the service
  level objective.
- **Objective:** 99% of checks succeed over 7 days, counting only the checks
  that ran.
- **Alerts:** none in this stage.

## Stage 3: public dashboard, email alerts and published images

- **Hosting:** the watcher, Prometheus and the local Grafana stay on the kind
  cluster. Grafana Cloud's free plan holds the public dashboard and the alerts,
  so nothing costs money and nothing connects in to the PC.
- **Metrics:** Prometheus pushes only the series the dashboard and alerts read.
  The local system works without a Grafana Cloud account.
- **Dashboard:** one file serves both Grafanas. Anyone with the link can view
  the hosted one, without signing in.
- **Alerts:** four, by email: the site is down, it fails too often, the watcher
  is broken, and nothing has arrived for 72 hours. The first three are judged
  by Prometheus recording rules, which have tests. Only the last treats missing
  data as a problem, so turning the PC off for a weekend raises no alert,
  though one already firing ends and emails that it has.
- **Terraform:** it creates the hosted dashboard, its public link and the
  alerts. It is run by hand, and its state stays on the PC.
- **Images:** each merge to `main` publishes the watcher's image, labelled with
  the commit, once the tests pass. The cluster script deploys it, or a local
  build, only when run.
- **CI:** pull requests also test the recording rules and check the Terraform
  files, with no credentials. CI never applies them.

## Left out

- Paid cloud hosting, a managed Kubernetes service and any server outside the
  PC.
- Deploying to the cluster automatically after a merge.
- A slow-page alert, and chat, text message or paging alerts.
- Logs and traces in Grafana Cloud.
- Helm, Argo CD and service mesh.
- A Kubernetes operator that lets you declare a site to watch. It is a possible
  later stage.
