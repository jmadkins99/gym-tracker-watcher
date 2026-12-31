package main

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// metrics counts what the checks found, for Prometheus to collect.
type metrics struct {
	registry *prometheus.Registry
	checks   *prometheus.CounterVec
	loadTime prometheus.Histogram
}

func newMetrics() *metrics {
	m := &metrics{
		registry: prometheus.NewRegistry(),
		checks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "watcher_checks_total",
			Help: "Finished checks of the watched site.",
		}, []string{"result"}),
		loadTime: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "watcher_page_load_time_seconds",
			Help: "Time to load the watched site's page, for each page that loaded.",
			// The page usually takes 0.05 to 0.5 seconds, and the default
			// timeout is 10.
			Buckets: []float64{.05, .1, .15, .2, .3, .4, .5, .75, 1, 2.5, 5, 10},
		}),
	}
	m.registry.MustRegister(m.checks, m.loadTime)
	// A series that appears only at its first failure hides that failure from
	// Prometheus's increase, so both exist from the start.
	m.checks.WithLabelValues("succeeded")
	m.checks.WithLabelValues("failed")
	return m
}

func (m *metrics) add(r result) {
	outcome := "failed"
	if r.Up {
		outcome = "succeeded"
	}
	m.checks.WithLabelValues(outcome).Inc()
	if r.LoadTimeMs != nil {
		m.loadTime.Observe(float64(*r.LoadTimeMs) / 1000)
	}
}

func (m *metrics) handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
