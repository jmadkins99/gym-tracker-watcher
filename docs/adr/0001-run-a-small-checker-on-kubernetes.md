# Run a small checker on Kubernetes

One small checker needs neither Kubernetes nor custom code: the Prometheus
Blackbox Exporter or a hosted uptime service would do the job. We write our own
in Go and run it on Kubernetes anyway, because the project exists to learn both.
The README says so plainly, so nobody should simplify the cluster away.
