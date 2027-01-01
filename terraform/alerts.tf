# The alerts Grafana Cloud emails. Each condition is a recording rule in
# prometheus/rules.yml; the rules here only read it, wait and notify.

resource "grafana_folder" "watcher" {
  title = "Watcher"
}

resource "grafana_rule_group" "watcher" {
  name             = "watcher"
  folder_uid       = grafana_folder.watcher.uid
  interval_seconds = 60

  rule {
    name      = "Site down"
    condition = "firing"
    # The recording rule looks back 3 minutes, so this makes about 5. It also
    # outlasts what is left of a 1 after an internet outage at home: until the
    # first successful check, which comes within about 95 seconds of the
    # connection returning, the watcher has only seen failures.
    for = "2m"
    # Missing data, as when the PC is off, must neither start this alert nor end
    # it. Grafana's "no data" states can't do that: KeepLast turns a pending
    # alert into a firing one once "for" has passed, and OK resolves a firing
    # one. So the query below never comes back empty. Without a fresh result it
    # answers with another series, which leaves this alert's own series missing:
    # Grafana doesn't move a pending one on, and holds a firing one open. It
    # gives up on a missing series only after this many evaluations, 14 days of
    # them.
    missing_series_evals_to_resolve = 14 * 24 * 60
    no_data_state                   = "KeepLast"
    # A failed query says nothing about the site either.
    exec_err_state = "KeepLast"

    data {
      ref_id         = "down"
      datasource_uid = data.grafana_data_source.prometheus.uid
      relative_time_range {
        from = 600
        to   = 0
      }
      model = jsonencode({
        refId   = "down"
        instant = true
        # Only a result recorded in the last 90 seconds. An instant query takes
        # the newest sample of the last 5 minutes, and while Prometheus sends
        # what it recorded during an internet outage, the newest to have arrived
        # is an old one. 90 is less than "for", so the last result before the
        # data stops can't start the alert by being read again and again.
        # Otherwise the answer is the other series, whose 0 alerts nobody.
        expr = <<-EOT
          (watcher:site_down and time() - timestamp(watcher:site_down) < 90)
          or on() label_replace(vector(0), "data", "none", "", "")
        EOT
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
        expression = "down"
        conditions = [{ evaluator = { type = "gt", params = [0] } }]
      })
    }

    # What the email says.
    annotations = {
      happened = "Every check of the watched site has failed for about 5 minutes."
      meaning  = "The site is probably down. The watcher can't tell that from a fault on its own network, so it may instead be the PC's internet connection or DNS."
      look     = "Look first: open the site on a phone with Wi-Fi off. If it loads there, check the PC's network. Each failed check's reason is in: kubectl --context kind-gym-tracker-watcher logs deployment/watcher"
      resolved = "A check of the watched site has succeeded again. If the PC was off after the alert, nothing was watched in that time, so the site may have recovered well before now."
    }
  }
}

resource "grafana_contact_point" "email" {
  name = "Email"

  # Grafana sends a message when an alert is resolved too.
  email {
    addresses = [var.alert_email]
    subject   = "{{ if .Alerts.Firing }}{{ .CommonLabels.alertname }}{{ else }}Resolved: {{ .CommonLabels.alertname }}{{ end }}"
    message   = <<-EOT
      {{ range .Alerts.Firing }}{{ .Annotations.happened }}

      {{ .Annotations.meaning }}

      {{ .Annotations.look }}

      While this is open, turning the PC off does not close it.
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
