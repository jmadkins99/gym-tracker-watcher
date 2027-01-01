# The dashboard in Grafana Cloud and its public link. The alerts are in
# alerts.tf. Run by hand, never by CI.

terraform {
  required_version = "~> 1.17"
  required_providers {
    grafana = {
      source  = "grafana/grafana"
      version = "~> 5.3"
    }
  }
}

provider "grafana" {
  url  = var.grafana_url
  auth = var.grafana_token
}

# Looked up so that a wrong UID stops the plan, not just empties the panels.
data "grafana_data_source" "prometheus" {
  uid = var.prometheus_datasource_uid
}

locals {
  # The file the local Grafana shows, with its panels pointed at the hosted data
  # source.
  local_dashboard = jsondecode(file("${path.module}/../grafana/dashboard.json"))
  hosted_dashboard = merge(local.local_dashboard, {
    panels = [for panel in local.local_dashboard.panels : merge(panel, {
      for key, value in panel : key => {
        type = "prometheus"
        uid  = data.grafana_data_source.prometheus.uid
      } if key == "datasource"
    })]
  })
}

resource "grafana_dashboard" "watcher" {
  config_json = jsonencode(local.hosted_dashboard)
}

# The "Anyone with the link" sharing. Its link stays the same for as long as this
# resource is in the state.
resource "grafana_dashboard_public" "watcher" {
  dashboard_uid = grafana_dashboard.watcher.uid
  share         = "public"
  is_enabled    = true
}

output "public_url" {
  description = "Where anyone can see the dashboard."
  value       = "${trimsuffix(var.grafana_url, "/")}/public-dashboards/${grafana_dashboard_public.watcher.access_token}"
}
