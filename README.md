# gym-tracker-watcher

[![CI](https://github.com/jmadkins99/gym-tracker-watcher/actions/workflows/ci.yml/badge.svg)](https://github.com/jmadkins99/gym-tracker-watcher/actions/workflows/ci.yml)

A small Go service that checks once a minute whether
[gym-tracker](https://jmadkins99.github.io/gym-tracker/) is up and how long its
page takes to load, shows the results on a public dashboard, and emails when
something is wrong.

**[Live dashboard](https://spryfireplace2692.grafana.net/public-dashboards/45e2ce6fa37d428481dd8ed7d324dec7)**

![The dashboard: the seven-day objective, the allowed failure left, checks counted, the age of the last check, whether the watcher is reachable, uptime and page load time](docs/dashboard.png)

The watcher, Prometheus and a local Grafana run on a Kubernetes (kind) cluster
on one PC. The dashboard above and the alerts are hosted in Grafana Cloud,
which Prometheus pushes the watcher's metrics to. The objective is that 99% of
checks succeed over 7 days, counting only the checks that ran.

A successful check proves that the page and its main script load, not that
gym-tracker works in a browser.

```mermaid
flowchart LR
    site[gym-tracker site]
    actions[GitHub Actions]
    registry[(GitHub container registry)]
    subgraph cluster[kind cluster in WSL, on the PC]
        watcher[watcher]
        prometheus[(Prometheus)]
        grafana[local Grafana]
    end
    subgraph cloud[Grafana Cloud]
        metrics[(metrics)]
        dashboard[public dashboard]
        alerts[alert rules]
    end
    email[email alerts]
    actions -- publishes the image on each merge to main --> registry
    registry -- image --> watcher
    watcher -- checks once a minute --> site
    prometheus -- scrapes /metrics --> watcher
    grafana -- queries --> prometheus
    prometheus -- pushes the watcher's metrics --> metrics
    dashboard -- queries --> metrics
    alerts -- query --> metrics
    alerts --> email
```

## Alerts

| Alert | Sent when |
| --- | --- |
| Site down | Every check has failed for about 5 minutes |
| Failing too often | More than 10% of both the last hour's and the last 15 minutes' checks have failed, and at least 5 in the hour |
| Watcher broken | No check has finished for about 5 minutes while Prometheus is running |
| Everything quiet | Grafana Cloud has received nothing for 72 hours |

While an alert lasts, its email says what happened, what it means and where to
look first, and repeats once a day. Another says when it ends. The watcher can't
tell a site outage from a fault on the PC's own network.

## Run it locally

This needs no account.

1. Install Ubuntu on WSL with Docker, git, curl, kubectl and kind, and put your
   user in the `docker` group.
2. Clone the repo and, from its root, run:

   ```sh
   ./scripts/cluster.sh
   ```

   It deploys to a kind cluster, creating or starting it if needed, and checks
   that it works. Commits not on `main` have no published image, so there,
   [choose another](docs/setup.md#choose-the-image).
3. Forward the local dashboard's port, then open http://localhost:3000:

   ```sh
   kubectl --context kind-gym-tracker-watcher port-forward service/grafana 3000:3000
   ```

## More

- [Setup](docs/setup.md): operating notes, Grafana Cloud, Terraform, images and
  settings.
- [Design decisions](docs/design-decisions.md)

The badge shows the latest pull request run of CI, not the state of `main`,
whose tests run in the Publish workflow.
