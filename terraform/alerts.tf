# The alerts Grafana Cloud emails. Each condition but the last is a recording
# rule in prometheus/rules.yml; the rules here only read it, wait and notify.
# "Everything quiet" is judged here, as the local Prometheus is what has
# stopped.

resource "grafana_folder" "watcher" {
  title = "Watcher"
}

locals {
  # "resolved" has to be true however the alert ends, including because the data
  # stopped.
  alerts = [
    {
      name = "Site down"
      # Only a result recorded in the last 90 seconds, here and in the two
      # queries below. An instant query takes the newest sample of the last 5
      # minutes, and while Prometheus sends what it recorded during an internet
      # outage, the newest to have arrived is an old one.
      query = "watcher:site_down and time() - timestamp(watcher:site_down) < 90"
      # The recording rule looks back 3 minutes, so this makes about 5. It also
      # outlasts what is left of a 1 after an internet outage at home: until the
      # first successful check, which comes within about 95 seconds of the
      # connection returning, the watcher has only seen failures. And 90 is less
      # than this, so the last result before the data stops can't start the
      # alert by being read again and again.
      for      = "2m"
      happened = "Every check of the watched site has failed for about 5 minutes."
      meaning  = "The site is probably down. The watcher can't tell that from a fault on its own network, so it may instead be the PC's internet connection or DNS."
      look     = "Look first: open the site on a phone with Wi-Fi off. If it loads there, check the PC's network. Each failed check's reason is in: kubectl --context kind-gym-tracker-watcher logs deployment/watcher"
      resolved = "This alert has ended. Usually a check of the watched site succeeded again, but it also ends when results stop arriving, for example with the PC off. The dashboard shows which."
    },
    {
      name  = "Failing too often"
      query = "watcher:failing_too_often and time() - timestamp(watcher:failing_too_often) < 90"
      # Only to outlast the 90 seconds, as above. The recording rules do the
      # judging.
      for      = "2m"
      happened = "Checks of the watched site are failing often: more than 10% of an hour's checks, and at least 5."
      meaning  = "The 1% of failures the 7-day objective allows is being used up at least 10 times too fast. The site may be flaky or down, or the fault may be the PC's own internet connection or DNS. An outage of more than a few minutes sends this as well as Site down."
      look     = "Look first: the dashboard's uptime graph shows when checks failed. Each failed check's reason is in: kubectl --context kind-gym-tracker-watcher logs deployment/watcher"
      resolved = "This alert has ended: the watcher no longer reports failures that frequent, or its results stopped arriving, for example with the PC off. This alone doesn't show that the site has recovered; the dashboard does."
    },
    {
      name  = "Watcher broken"
      query = "watcher:broken and time() - timestamp(watcher:broken) < 90"
      # The recording rule waits for 3 minutes without a check, so this makes
      # about 5.
      for      = "2m"
      happened = "Prometheus has seen the watcher finish no check for about 5 minutes."
      meaning  = "The watched site isn't being watched: Prometheus can't scrape the watcher, or the watcher has stopped finishing checks."
      look     = "Look first: kubectl --context kind-gym-tracker-watcher get pods, then kubectl --context kind-gym-tracker-watcher logs deployment/watcher"
      resolved = "This alert has ended. Usually the watcher is finishing checks again, but it also ends when results stop arriving, for example with the PC off. The dashboard shows when the last check ran."
    },
    {
      name = "Everything quiet"
      # The one alert that treats missing data as a problem: this gives 1 when
      # there is no sample of "up" in the whole time, and nothing otherwise. "up"
      # is there whether or not the watcher answers. A weekend with the PC off is
      # well within 72 hours.
      query = "absent_over_time(up{job=\"watcher\"}[${var.quiet_after}])"
      # The query already covers the wait.
      for      = "0s"
      happened = "Grafana Cloud has received nothing from the watcher's Prometheus for ${var.quiet_after}."
      meaning  = "The PC, Ubuntu, the cluster or Prometheus is off, or can't reach Grafana Cloud. While that lasts, the other alerts can't tell you anything."
      look     = "Look first: is the PC on with Ubuntu running? Then: kubectl --context kind-gym-tracker-watcher get pods, and for a failing push, kubectl --context kind-gym-tracker-watcher logs deployment/prometheus"
      resolved = "This alert has ended. Usually data from the watcher's Prometheus arrived again, but it also ends if the alert's rule is changed, for example to wait longer. The dashboard shows whether data is arriving."
    },
  ]
}

resource "grafana_rule_group" "watcher" {
  name             = "watcher"
  folder_uid       = grafana_folder.watcher.uid
  interval_seconds = 60

  dynamic "rule" {
    for_each = local.alerts
    content {
      name      = rule.value.name
      condition = "firing"
      for       = rule.value.for
      # An empty result, as when all is well or the PC is off, counts as normal:
      # a pending alert is dropped, and a firing one ends.
      no_data_state = "OK"
      # A failed query says nothing either way, so it changes nothing.
      exec_err_state = "KeepLast"

      data {
        ref_id         = "result"
        datasource_uid = data.grafana_data_source.prometheus.uid
        relative_time_range {
          from = 600
          to   = 0
        }
        model = jsonencode({
          refId   = "result"
          instant = true
          expr    = rule.value.query
        })
      }

      data {
        ref_id         = "firing"
        datasource_uid = "__expr__"
        relative_time_range {
          from = 0
          to   = 0
        }
        model = jsonencode({
          refId      = "firing"
          type       = "threshold"
          expression = "result"
          conditions = [{ evaluator = { type = "gt", params = [0] } }]
        })
      }

      # What the email says.
      annotations = {
        happened = rule.value.happened
        meaning  = rule.value.meaning
        look     = rule.value.look
        resolved = rule.value.resolved
      }
    }
  }
}

resource "grafana_contact_point" "email" {
  name = "Email"

  # Grafana sends a message when an alert is resolved too. "Ended" rather than
  # "Resolved", as an alert also ends when its data stops.
  email {
    addresses = [var.alert_email]
    subject   = "{{ if .Alerts.Firing }}{{ .CommonLabels.alertname }}{{ else }}Ended: {{ .CommonLabels.alertname }}{{ end }}"
    message   = <<-EOT
      {{ range .Alerts.Firing }}{{ .Annotations.happened }}

      {{ .Annotations.meaning }}

      {{ .Annotations.look }}
      {{ end }}{{ range .Alerts.Resolved }}{{ .Annotations.resolved }}
      {{ end }}
    EOT
  }
}

# This replaces the stack's whole notification policy tree, which is fine because
# the stack is used only for this.
resource "grafana_notification_policy" "all" {
  contact_point = grafana_contact_point.email.name
  group_by      = ["alertname"]
  # A problem that lasts is repeated once a day, not every 4 hours.
  repeat_interval = "1d"
}
