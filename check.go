package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// runChecks checks the watched site at once and then on every interval. It runs
// the checks one after another, so they never overlap.
func runChecks(ctx context.Context, s settings, results *results, logger *slog.Logger) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		r := check(ctx, s)
		results.add(r)
		logger.LogAttrs(ctx, slog.LevelInfo, "check", r.logAttrs()...)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// check visits the watched site once.
func check(ctx context.Context, s settings) result {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	r := result{StartedAt: time.Now()}
	if err := fetch(ctx, s.siteURL); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("timed out after %v", s.timeout)
		}
		r.Reason = "page: " + err.Error()
		return r
	}
	loadTime := time.Since(r.StartedAt).Milliseconds()
	r.LoadTimeMs = &loadTime
	r.Up = true
	return r
}

// fetch reads the whole of a successful response from url.
func fetch(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("status %s", resp.Status)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}
