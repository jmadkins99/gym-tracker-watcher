package main

import (
	"fmt"
	"strconv"
	"time"
)

type settings struct {
	siteURL     string
	interval    time.Duration
	timeout     time.Duration
	resultsKept int
	port        string
}

// loadSettings reads the settings from environment variables, using the default
// for each one that is unset.
func loadSettings(getenv func(string) string) (settings, error) {
	get := func(name, fallback string) string {
		if value := getenv(name); value != "" {
			return value
		}
		return fallback
	}

	s := settings{
		siteURL: get("SITE_URL", "https://jmadkins99.github.io/gym-tracker/"),
		port:    get("PORT", "8080"),
	}
	var err error
	if s.interval, err = time.ParseDuration(get("CHECK_INTERVAL", "1m")); err != nil {
		return s, fmt.Errorf("CHECK_INTERVAL: %w", err)
	}
	if s.timeout, err = time.ParseDuration(get("CHECK_TIMEOUT", "10s")); err != nil {
		return s, fmt.Errorf("CHECK_TIMEOUT: %w", err)
	}
	if s.resultsKept, err = strconv.Atoi(get("RESULTS_KEPT", "100")); err != nil {
		return s, fmt.Errorf("RESULTS_KEPT: %w", err)
	}
	return s, nil
}
