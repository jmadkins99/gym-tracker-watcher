# Run a small checker on Kubernetes

One small checker needs neither Kubernetes nor custom code: the Prometheus
Blackbox Exporter or a hosted uptime service would do the job. We write our own
in Go and run it on Kubernetes anyway, because the aim is to build and operate
the whole path: a Go service, its cluster, its metrics and its objective.
Nobody should simplify the service or the cluster away.
