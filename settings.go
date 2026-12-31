package main

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

type settings struct {
	siteURL     *url.URL
	scriptPath  *url.URL
	interval    time.Duration
	timeout     time.Duration
	resultsKept int
	port        string
}

// loadSettings reads the settings from environment variables, using the default
// for each one that is unset. Its error starts with the name of the setting that
// can't work.
func loadSettings(getenv func(string) string) (settings, error) {
	get := func(name, fallback string) string {
		if value := getenv(name); value != "" {
			return value
		}
		return fallback
	}

	var s settings
	var err error
	if s.siteURL, err = url.Parse(get("SITE_URL", "https://jmadkins99.github.io/gym-tracker/")); err != nil {
		return s, fmt.Errorf("SITE_URL: %w", err)
	}
	if (s.siteURL.Scheme != "http" && s.siteURL.Scheme != "https") || s.siteURL.Host == "" {
		return s, errors.New("SITE_URL: must be an absolute http or https address")
	}
	if s.scriptPath, err = url.Parse(get("SCRIPT_PATH", "js/components/App.jsx")); err != nil {
		return s, fmt.Errorf("SCRIPT_PATH: %w", err)
	}
	// Anything more than a path could never match a script, or would ignore part
	// of the setting.
	if *s.scriptPath != (url.URL{Path: s.scriptPath.Path, RawPath: s.scriptPath.RawPath}) || s.scriptPath.Path == "" {
		return s, errors.New("SCRIPT_PATH: must be only a path, with no address or query")
	}
	if s.interval, err = positiveDuration(get("CHECK_INTERVAL", "1m")); err != nil {
		return s, fmt.Errorf("CHECK_INTERVAL: %w", err)
	}
	if s.timeout, err = positiveDuration(get("CHECK_TIMEOUT", "10s")); err != nil {
		return s, fmt.Errorf("CHECK_TIMEOUT: %w", err)
	}
	if s.timeout >= s.interval {
		return s, fmt.Errorf("CHECK_TIMEOUT: %v is not shorter than CHECK_INTERVAL, %v", s.timeout, s.interval)
	}
	if s.resultsKept, err = strconv.Atoi(get("RESULTS_KEPT", "100")); err != nil {
		return s, fmt.Errorf("RESULTS_KEPT: %w", err)
	}
	if s.resultsKept <= 0 {
		return s, errors.New("RESULTS_KEPT: must be more than zero")
	}
	s.port = get("PORT", "8080")
	if port, err := strconv.ParseUint(s.port, 10, 16); err != nil || port == 0 {
		return s, fmt.Errorf("PORT: %q is not a port from 1 to 65535", s.port)
	}
	return s, nil
}

func positiveDuration(value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err == nil && d <= 0 {
		err = errors.New("must be more than zero")
	}
	return d, err
}
