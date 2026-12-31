package main

import (
	"encoding/json"
	"net/http"
)

func handler(results *results, metrics *metrics) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(results.list())
	})
	mux.Handle("GET /metrics", metrics.handler())
	// Liveness and readiness say only that the watcher can answer. Neither looks
	// at the results, so a watched site that is down never restarts the watcher.
	ok := func(http.ResponseWriter, *http.Request) {}
	mux.HandleFunc("GET /livez", ok)
	mux.HandleFunc("GET /readyz", ok)
	return mux
}
