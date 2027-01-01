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
| Failing too often | More than 10% of an hour's checks, and at least 5, have failed, as have more than 10% of the last 15 minutes' checks |
| Watcher broken | No check has finished for about 5 minutes while Prometheus is running |
| Everything quiet | Grafana Cloud has received nothing for 72 hours |

Each email says what happened, what it means and where to look first, and
another follows when the alert ends. A lasting problem is repeated once a day.
The watcher can't tell a site outage from a fault on the PC's own network. The
conditions are in [prometheus/rules.yml](prometheus/rules.yml) and
[terraform/alerts.tf](terraform/alerts.tf).

## Run it locally

This needs no account. You need Ubuntu on WSL with Docker, git, curl, kubectl
and kind, and your user in the `docker` group. Run every command here from the
repo.

```sh
./scripts/cluster.sh
```

It tests the recording rules, creates the kind cluster `gym-tracker-watcher` if
needed or starts it if it is stopped, deploys everything and checks that it
works. The checks include deleting the watcher's and Prometheus's pods once.
Without a `grafana-cloud.env` file, nothing is sent to Grafana Cloud.

The watcher runs the image published for the checked-out commit, which only
commits on `main` have. Elsewhere, [choose another image](#choose-the-image).

Things to know while it runs:

- It only checks while the PC and Ubuntu are running. Ubuntu has to be started
  after each PC restart.
- A network problem on the PC counts as a failed check, as can the first check
  just after the cluster starts, before its DNS is ready.
- The local Prometheus keeps 15 days of history. It survives pod restarts, but
  not deleting the cluster.

By default WSL stops an idle Ubuntu, and the cluster with it. To keep it
running, put this in `.wslconfig` in your Windows user folder, then apply it
with `wsl --shutdown`:

```ini
[general]
instanceIdleTimeout=-1

[wsl2]
vmIdleTimeout=-1
```

Each local page is reached by forwarding a port, in a terminal of its own:

```sh
kubectl --context kind-gym-tracker-watcher port-forward service/grafana 3000:3000     # http://localhost:3000, the dashboard
kubectl --context kind-gym-tracker-watcher port-forward service/watcher 8080:8080     # http://localhost:8080/status
kubectl --context kind-gym-tracker-watcher port-forward service/prometheus 9090:9090  # http://localhost:9090
```

The local dashboard needs no sign-in and is read-only. To change it, edit
[grafana/dashboard.json](grafana/dashboard.json) and run the script again.

To remove the cluster and its local history:

```sh
kind delete cluster --name gym-tracker-watcher
```

The hosted dashboard and alerts stay in Grafana Cloud, so "Everything quiet"
emails 72 hours later.

## Add Grafana Cloud

The free plan is enough. It keeps 14 days of metrics.

1. Create a Grafana Cloud account, which comes with a stack.
2. Copy the example file, which git ignores under its new name:

   ```sh
   cp grafana-cloud.env.example grafana-cloud.env
   ```

3. In the Cloud Portal, open Details on the stack's Prometheus card. Put the
   remote write URL (it ends in `/api/prom/push`), the query URL (it ends in
   `/api/prom`, with no slash after it) and the username (instance ID) in the
   file.
4. In the stack, under Administration > Cloud access policies, create two
   policies, each with its realm limited to this one stack, and add a token to
   each:

   | Policy | Only scope | Its token goes in |
   | --- | --- | --- |
   | `watcher-push` | `metrics:write` | `GRAFANA_CLOUD_PUSH_TOKEN` |
   | `watcher-read` | `metrics:read` | `GRAFANA_CLOUD_READ_TOKEN` |

5. Run `./scripts/cluster.sh` again. It also checks that a new sample has
   arrived in Grafana Cloud.

Only the push token goes into the cluster. If Grafana Cloud can't be
reached, checks and the local dashboard carry on.

## Create the dashboard and alerts

[Terraform](terraform) creates the hosted dashboard from the same file the
local one uses, its public link, the four alerts and the email destination.
Use a stack that is only for this: Terraform replaces its whole notification
policy tree.

1. In the stack, under Administration > Users and access > Service accounts,
   add a service account with the role **Admin**, and add a token to it. The
   Editor role can't create the public link.
2. Copy the example file, which git ignores under its new name:

   ```sh
   cp terraform/terraform.tfvars.example terraform/terraform.tfvars
   ```

3. Fill in the stack's address, that token, and the email address for the
   alerts. Grafana Cloud's free plan only sends to users of the stack, such as
   the address you sign in with.
4. Run Terraform in its container. The first line defines it for the current
   terminal:

   ```sh
   terraform() { docker run --rm --interactive --user "$(id -u):$(id -g)" --volume "$PWD:/repo" --workdir /repo/terraform hashicorp/terraform:1.17.3 "$@"; }
   terraform init
   terraform apply
   ```

`terraform apply` shows what it will change, asks before doing it, and prints
the public link as `public_url`. Run again with nothing changed, it changes
nothing. Keep `terraform/terraform.tfstate`: git ignores it, it can hold
secrets, and it is how the link stays the same. CI checks the formatting and
validity of these files but never applies them.

## Choose the image

Each merge to `main` publishes the watcher's image, once its tests pass, as
`ghcr.io/jmadkins99/gym-tracker-watcher`, labelled with the full commit ID. It
can be pulled without an account.

```sh
./scripts/cluster.sh                                                     # the checked-out commit's image
./scripts/cluster.sh --version 0d4371b258cfa0c3a63960bfb7b248c62d66de16  # another, here the first published
./scripts/cluster.sh --local                                             # one built from the working tree
```

Only the watcher's image is chosen this way. The Kubernetes files, rules and
dashboard always come from the working tree. Nothing deploys by itself after a
merge.

## `/status`

The watcher logs every check and serves the recent results as JSON, newest
first. A failed check also has a `reason`.

```json
[
  {"startedAt":"2026-12-31T01:56:14.497298659Z","up":true,"loadTimeMs":40},
  {"startedAt":"2026-12-31T01:55:14.496807096Z","up":true,"loadTimeMs":16}
]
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

The badge shows the latest pull request run of CI, not the state of `main`,
whose tests run in the Publish workflow.
