// Command gym-tracker-watcher checks whether the watched site is up and how
// fast its page loads.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	settings, err := loadSettings(os.Getenv)
	if err != nil {
		logger.Error("invalid setting", "error", err.Error())
		os.Exit(1)
	}

	// A stop signal ends ctx, which also cancels a check in progress.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	results := newResults(settings.resultsKept)
	metrics := newMetrics()
	checksStopped := make(chan struct{})
	go func() {
		defer close(checksStopped)
		runChecks(ctx, settings, results, metrics, logger)
	}()

	server := &http.Server{
		Addr:         ":" + settings.port,
		Handler:      handler(results, metrics),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}
	serveFailed := make(chan error, 1)
	go func() { serveFailed <- server.ListenAndServe() }()
	select {
	case err := <-serveFailed:
		logger.Error("web server stopped", "error", err.Error())
		os.Exit(1)
	case <-ctx.Done():
	}

	// Kubernetes waits 30 seconds by default before it kills the pod.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("web server did not shut down cleanly", "error", err.Error())
		os.Exit(1)
	}
	<-checksStopped
}
