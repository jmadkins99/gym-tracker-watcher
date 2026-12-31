package main

import (
	"encoding/json"
	"net/http"
)

func handler(results *results) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(results.list())
	})
	return mux
}
