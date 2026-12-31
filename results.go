package main

import (
	"log/slog"
	"slices"
	"sync"
	"time"
)

// result is what one check found.
type result struct {
	StartedAt time.Time `json:"startedAt"`
	Up        bool      `json:"up"`
	// LoadTimeMs is nil when the page never loaded.
	LoadTimeMs *int64 `json:"loadTimeMs,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// logAttrs gives the result's log line the same fields as its JSON.
func (r result) logAttrs() []slog.Attr {
	attrs := []slog.Attr{slog.Time("startedAt", r.StartedAt), slog.Bool("up", r.Up)}
	if r.LoadTimeMs != nil {
		attrs = append(attrs, slog.Int64("loadTimeMs", *r.LoadTimeMs))
	}
	if r.Reason != "" {
		attrs = append(attrs, slog.String("reason", r.Reason))
	}
	return attrs
}

// results holds the most recent results, newest first. The checker writes them
// while the web server reads them.
type results struct {
	mu     sync.Mutex
	kept   int
	newest []result
}

func newResults(kept int) *results {
	return &results{kept: kept, newest: []result{}}
}

func (rs *results) add(r result) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.newest = slices.Insert(rs.newest, 0, r)
	if len(rs.newest) > rs.kept {
		rs.newest = rs.newest[:rs.kept]
	}
}

func (rs *results) list() []result {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return slices.Clone(rs.newest)
}
