# gym-tracker-watcher

[![CI](https://github.com/jmadkins99/gym-tracker-watcher/actions/workflows/ci.yml/badge.svg)](https://github.com/jmadkins99/gym-tracker-watcher/actions/workflows/ci.yml)

A small Go service, running on Kubernetes, that checks once a minute whether
[gym-tracker](https://jmadkins99.github.io/gym-tracker/) is up and how long its
page takes to load. Prometheus keeps the history, and a Grafana dashboard shows
uptime, load time and an objective: 99% of checks succeed over 7 days.

A successful check proves that the page and its main script load, not that
gym-tracker works in a browser.

The badge shows the latest pull request run of CI, not the state of `main`,
whose tests run in the Publish workflow.

```mermaid
flowchart LR
    site[gym-tracker site]
    subgraph cluster[kind cluster in WSL]
        watcher[watcher]
        prometheus[(Prometheus)]
        grafana[Grafana]
    end
    watcher -- checks once a minute --> site
    prometheus -- scrapes /metrics --> watcher
    grafana -- queries --> prometheus
```

![The dashboard: the seven-day objective, the allowed failure left, checks counted, the age of the last check, whether the watcher is reachable, uptime and page load time](docs/dashboard.png)

## `/status`

The watcher logs every check and serves the recent results as JSON, newest
first. A failed check also has a `reason`.

```json
[
  {"startedAt":"2026-12-31T01:56:14.497298659Z","up":true,"loadTimeMs":40},
  {"startedAt":"2026-12-31T01:55:14.496807096Z","up":true,"loadTimeMs":16}
]
```

## Run it

In Ubuntu on WSL, with Docker, kubectl and kind installed and your user in the
`docker` group, run this from the repo:

```sh
./scripts/cluster.sh
```

It tests the objective's queries, creates the kind cluster
`gym-tracker-watcher` if needed or starts it if it is stopped, deploys
everything and checks that it works. The checks include deleting the watcher's
and Prometheus's pods once.

By default WSL stops an idle Ubuntu, and the cluster with it. To keep it
running, put this in `.wslconfig` in your Windows user folder, then apply it
with `wsl --shutdown`:

```ini
[general]
instanceIdleTimeout=-1

[wsl2]
vmIdleTimeout=-1
```

Each page is reached by forwarding a port, in a terminal of its own:

```sh
k="kubectl --context kind-gym-tracker-watcher"
$k port-forward service/grafana 3000:3000     # http://localhost:3000, the dashboard
$k port-forward service/watcher 8080:8080     # http://localhost:8080/status
$k port-forward service/prometheus 9090:9090  # http://localhost:9090
```

The dashboard needs no sign-in and is read-only. It has no accounts, so to
change it, edit [grafana/dashboard.json](grafana/dashboard.json) and run the
script again.

To remove everything, including the history:

```sh
kind delete cluster --name gym-tracker-watcher
```

## Settings

They are in [k8s/configmap.yaml](k8s/configmap.yaml). Run the script again
after changing one, which also empties `/status`.

| Setting | Default | Meaning |
| --- | --- | --- |
| `SITE_URL` | `https://jmadkins99.github.io/gym-tracker/` | The page to check |
| `SCRIPT_PATH` | `js/components/App.jsx` | The main script the page must list |
| `CHECK_INTERVAL` | `1m` | Time between checks |
| `CHECK_TIMEOUT` | `10s` | Time allowed for a whole check; less than the interval |
| `RESULTS_KEPT` | `100` | Results `/status` holds |
| `PORT` | `8080` | Port the watcher listens on; change `containerPort` too |

## Known limits

- It only checks while the PC and Ubuntu are running. Ubuntu has to be started
  after each PC restart.
- A network problem on the PC counts as a failed check, as can the first check
  just after the cluster starts, before its DNS is ready.
- Prometheus keeps 15 days of history. It survives pod restarts, but not
  deleting the cluster.
- The seven-day numbers are estimates. Prometheus can miss a check made just
  before the watcher restarts, or a new watcher's first one.
- The uptime and load time graphs can show a gap for the first check after a
  restart, even if it failed.
- There are no alerts.

## Why Kubernetes?

One small checker doesn't need Kubernetes. This project exists to learn how to
run a Go service on it. In production, an existing tool such as the Prometheus
Blackbox Exporter would be the better choice.
