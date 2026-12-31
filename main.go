// Command gym-tracker-watcher checks whether the watched site is up and how
// fast its page loads.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	settings, err := loadSettings(os.Getenv)
	if err != nil {
		logger.Error("invalid setting", "error", err.Error())
		os.Exit(1)
	}

	results := newResults(settings.resultsKept)
	go runChecks(context.Background(), settings, results, logger)

	server := &http.Server{
		Addr:         ":" + settings.port,
		Handler:      handler(results),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}
	logger.Error("web server stopped", "error", server.ListenAndServe().Error())
	os.Exit(1)
}
