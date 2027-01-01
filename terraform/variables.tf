variable "grafana_url" {
  description = "The stack's address, such as https://example.grafana.net."
  type        = string

  validation {
    condition     = startswith(var.grafana_url, "http")
    error_message = "Set grafana_url to the stack's address, starting with https://."
  }
}

variable "grafana_token" {
  description = "A token of a service account in the stack."
  type        = string
  sensitive   = true

  validation {
    condition     = var.grafana_token != ""
    error_message = "Set grafana_token to a service account token of the stack."
  }
}

variable "prometheus_datasource_uid" {
  description = "The UID of the stack's own Prometheus data source."
  type        = string
  default     = "grafanacloud-prom"
}

variable "alert_email" {
  description = "Where the alerts go: the email address of a user of the stack."
  type        = string
  sensitive   = true

  validation {
    condition     = strcontains(var.alert_email, "@")
    error_message = "Set alert_email to the email address of a user of the stack."
  }
}

variable "quiet_after" {
  description = "How long Grafana Cloud waits with no data before \"Everything quiet\". Shorten it only to set that alert off on purpose, with -var."
  type        = string
  default     = "72h"

  validation {
    condition     = can(regex("^[1-9][0-9]*[mh]$", var.quiet_after))
    error_message = "Set quiet_after to a number of minutes or hours, such as 72h."
  }
}
