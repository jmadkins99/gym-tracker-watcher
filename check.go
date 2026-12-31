package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

// runChecks checks the watched site at once and then on every interval. It runs
// the checks one after another, so they never overlap. It returns when ctx ends.
func runChecks(ctx context.Context, s settings, results *results, metrics *metrics, logger *slog.Logger) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		r := check(ctx, s)
		// A check that was cut short by stopping says nothing about the site.
		if ctx.Err() != nil {
			return
		}
		results.add(r)
		metrics.add(r)
		logger.LogAttrs(ctx, slog.LevelInfo, "check", r.logAttrs()...)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// check visits the watched site once: its page, then the main script the page
// lists. The timeout covers both.
func check(ctx context.Context, s settings) result {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	r := result{StartedAt: time.Now()}
	failed := func(what string, err error) result {
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("timed out after %v", s.timeout)
		}
		r.Reason = what + ": " + err.Error()
		return r
	}

	page, address, err := fetch(ctx, s.siteURL)
	if err != nil {
		return failed("page", err)
	}
	loadTime := time.Since(r.StartedAt).Milliseconds()
	r.LoadTimeMs = &loadTime

	script, ok := findScript(page, address, s.scriptPath)
	if !ok {
		r.Reason = "page doesn't list the main script " + s.scriptPath.String()
		return r
	}
	if _, _, err := fetch(ctx, script); err != nil {
		return failed("main script", err)
	}
	r.Up = true
	return r
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	scriptSrc   = regexp.MustCompile(`(?i)<script\b[^>]*?\ssrc\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// findScript returns the address of the script on the page whose path, without
// its query, is scriptPath. Both are resolved against the page's address, so a
// script that only ends the same way doesn't match.
func findScript(page []byte, address, scriptPath *url.URL) (*url.URL, bool) {
	want := address.ResolveReference(scriptPath)
	for _, tag := range scriptSrc.FindAllSubmatch(htmlComment.ReplaceAll(page, nil), -1) {
		src, err := url.Parse(html.UnescapeString(string(tag[1]) + string(tag[2])))
		if err != nil {
			continue
		}
		script := address.ResolveReference(src)
		if script.Scheme == want.Scheme && script.Host == want.Host && script.Path == want.Path {
			return script, true
		}
	}
	return nil, false
}

// fetch reads the whole of a successful response from address. It also returns
// where the response came from, which differs from address after a redirect.
func fetch(ctx context.Context, address *url.URL) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, nil, fmt.Errorf("status %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	return body, resp.Request.URL, err
}
