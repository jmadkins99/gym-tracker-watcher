package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The tests run the whole watcher as its own process: the test binary starts
// itself again and runs main, so -race covers the watcher too.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_WATCHER") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// output collects what the watcher writes while the test reads it.
type output struct {
	mu   sync.Mutex
	text strings.Builder
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

type watcher struct {
	url            string
	stdout, stderr output
}

// startWatcher runs a watcher against the fake site with only the given
// settings, and waits until it answers over HTTP.
func startWatcher(t *testing.T, site *httptest.Server, settings ...string) *watcher {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	listener.Close()

	w := &watcher{url: "http://127.0.0.1:" + port}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append([]string{"RUN_WATCHER=1", "SITE_URL=" + site.URL, "PORT=" + port}, settings...)
	cmd.Stdout, cmd.Stderr = &w.stdout, &w.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if errs := w.stderr.String(); errs != "" {
			t.Errorf("watcher wrote to stderr:\n%s", errs)
		}
	})
	waitFor(t, "the watcher to answer", func() bool {
		resp, err := http.Get(w.url + "/status")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	})
	return w
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type shownResult struct {
	StartedAt  time.Time `json:"startedAt"`
	Up         bool      `json:"up"`
	LoadTimeMs *int64    `json:"loadTimeMs"`
	Reason     string    `json:"reason"`
}

// status reads /status and returns the body with the results in it.
func (w *watcher) status(t *testing.T) (string, []shownResult) {
	t.Helper()
	resp, err := http.Get(w.url + "/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("/status answered %s as %q", resp.Status, resp.Header.Get("Content-Type"))
	}
	var results []shownResult
	if err := json.Unmarshal(body, &results); err != nil {
		t.Fatalf("/status returned %q: %v", body, err)
	}
	return strings.TrimSpace(string(body)), results
}

// waitForResults waits until /status holds at least n results.
func (w *watcher) waitForResults(t *testing.T, n int) []shownResult {
	t.Helper()
	var results []shownResult
	waitFor(t, "results", func() bool {
		_, results = w.status(t)
		return len(results) >= n
	})
	return results
}

func fakeSite(t *testing.T, page http.HandlerFunc) *httptest.Server {
	t.Helper()
	site := httptest.NewServer(page)
	t.Cleanup(site.Close)
	return site
}

func healthy(rw http.ResponseWriter, _ *http.Request) {
	io.WriteString(rw, "<html>Gym Tracker</html>")
}

func TestStatusIsAnEmptyListBeforeTheFirstCheckFinishes(t *testing.T) {
	requested := make(chan struct{})
	site := fakeSite(t, func(_ http.ResponseWriter, r *http.Request) {
		close(requested)
		<-r.Context().Done()
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=1h", "CHECK_TIMEOUT=30m")

	select {
	case <-requested:
	case <-time.After(5 * time.Second):
		t.Fatal("no check ran at startup")
	}
	if body, _ := w.status(t); body != "[]" {
		t.Errorf("/status = %s, want []", body)
	}
}

func TestAHealthySiteGivesASuccessfulResult(t *testing.T) {
	site := fakeSite(t, healthy)
	before := time.Now()
	w := startWatcher(t, site, "CHECK_INTERVAL=1h")

	got := w.waitForResults(t, 1)[0]
	if !got.Up || got.Reason != "" || got.LoadTimeMs == nil {
		t.Errorf("result = %+v, want up with a load time and no reason", got)
	}
	if got.StartedAt.Before(before) || got.StartedAt.After(time.Now()) {
		t.Errorf("startedAt = %v, want the time of the check", got.StartedAt)
	}
}

func TestAPageThatReturnsAnErrorGivesAFailedResultAndCheckingContinues(t *testing.T) {
	site := fakeSite(t, func(rw http.ResponseWriter, _ *http.Request) {
		http.Error(rw, "broken", http.StatusInternalServerError)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=50ms", "CHECK_TIMEOUT=40ms")

	for _, got := range w.waitForResults(t, 3) {
		if got.Up || got.LoadTimeMs != nil || !strings.Contains(got.Reason, "500") {
			t.Errorf("result = %+v, want down, no load time and the status as the reason", got)
		}
	}
}

func TestAPageThatHangsPastTheTimeoutGivesAFailedResultAndCheckingContinues(t *testing.T) {
	// The page starts to arrive and then stalls, so it never finishes loading.
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		io.WriteString(rw, "<html>")
		rw.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=200ms", "CHECK_TIMEOUT=100ms")

	for _, got := range w.waitForResults(t, 2) {
		if got.Up || got.LoadTimeMs != nil || got.Reason != "page: timed out after 100ms" {
			t.Errorf("result = %+v, want down, no load time and a timeout as the reason", got)
		}
	}
}

func TestLoadTimeCoversReadingTheWholePage(t *testing.T) {
	site := fakeSite(t, func(rw http.ResponseWriter, _ *http.Request) {
		io.WriteString(rw, "<html>")
		rw.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond) // how slow the fake page is
		io.WriteString(rw, "</html>")
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=1h")

	got := w.waitForResults(t, 1)[0]
	if !got.Up || got.LoadTimeMs == nil || *got.LoadTimeMs < 300 || *got.LoadTimeMs > 5000 {
		t.Errorf("result = %+v, want up with a load time of at least 300 ms", got)
	}
}

// requests records when the fake site was asked for its page.
type requests struct {
	mu    sync.Mutex
	times []time.Time
}

func (rs *requests) record() {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.times = append(rs.times, time.Now())
}

func (rs *requests) all() []time.Time {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return slices.Clone(rs.times)
}

func TestLaterChecksFollowTheInterval(t *testing.T) {
	var seen requests
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		seen.record()
		healthy(rw, r)
	})
	startWatcher(t, site, "CHECK_INTERVAL=300ms", "CHECK_TIMEOUT=200ms")

	waitFor(t, "four checks", func() bool { return len(seen.all()) >= 4 })
	times := seen.all()
	// Three intervals, with room for a slow machine.
	if took := times[3].Sub(times[0]); took < 800*time.Millisecond || took > 3*time.Second {
		t.Errorf("four checks took %v, want about 900ms", took)
	}
}

func TestChecksNeverOverlap(t *testing.T) {
	var inFlight, overlaps, finished atomic.Int32
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		if inFlight.Add(1) > 1 {
			overlaps.Add(1)
		}
		time.Sleep(150 * time.Millisecond) // longer than the interval
		inFlight.Add(-1)
		finished.Add(1)
		healthy(rw, r)
	})
	startWatcher(t, site, "CHECK_INTERVAL=50ms", "CHECK_TIMEOUT=5s")

	waitFor(t, "three checks", func() bool { return finished.Load() >= 3 })
	if n := overlaps.Load(); n != 0 {
		t.Errorf("%d checks started while another was running", n)
	}
}

func TestStatusKeepsOnlyTheNewestResults(t *testing.T) {
	var seen requests
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		seen.record()
		healthy(rw, r)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=20ms", "CHECK_TIMEOUT=15ms", "RESULTS_KEPT=3")

	waitFor(t, "six checks", func() bool { return len(seen.all()) >= 6 })
	sixth := seen.all()[5]
	_, got := w.status(t)
	if len(got) != 3 {
		t.Fatalf("/status holds %d results, want 3", len(got))
	}
	if !got[0].StartedAt.After(got[1].StartedAt) || !got[1].StartedAt.After(got[2].StartedAt) {
		t.Errorf("results are not newest first: %+v", got)
	}
	// The sixth check may still be running, so the newest is the fifth or later.
	if age := sixth.Sub(got[0].StartedAt); age > 200*time.Millisecond {
		t.Errorf("newest result started %v before the sixth check", age)
	}
}

func TestOneHundredResultsAreKeptByDefault(t *testing.T) {
	var seen requests
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		seen.record()
		healthy(rw, r)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=5ms", "CHECK_TIMEOUT=4ms")

	waitFor(t, "more than 100 checks", func() bool { return len(seen.all()) >= 110 })
	if _, got := w.status(t); len(got) != 100 {
		t.Errorf("/status holds %d results, want 100", len(got))
	}
}

func TestACheckTimesOutAfterTenSecondsByDefault(t *testing.T) {
	site := fakeSite(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	w := startWatcher(t, site)

	got := w.waitForResults(t, 1)[0]
	if got.Reason != "page: timed out after 10s" {
		t.Errorf("reason = %q, want a 10s timeout", got.Reason)
	}
}

func TestEachCheckWritesOneStructuredLogLine(t *testing.T) {
	var seen requests
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		seen.record()
		if len(seen.all()) == 1 {
			healthy(rw, r)
			return
		}
		http.NotFound(rw, r)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=300ms", "CHECK_TIMEOUT=200ms")

	w.waitForResults(t, 2)
	waitFor(t, "two log lines", func() bool { return strings.Count(w.stdout.String(), "\n") >= 2 })
	_, results := w.status(t)
	lines := strings.Split(strings.TrimSpace(w.stdout.String()), "\n")
	if len(lines) != len(results) {
		t.Fatalf("%d log lines for %d checks:\n%s", len(lines), len(results), w.stdout.String())
	}
	for i, line := range lines {
		var logged struct {
			Msg string `json:"msg"`
			shownResult
		}
		if err := json.Unmarshal([]byte(line), &logged); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		want := results[len(results)-1-i]
		if logged.Msg != "check" || !logged.StartedAt.Equal(want.StartedAt) || logged.Up != want.Up ||
			logged.Reason != want.Reason || (logged.LoadTimeMs == nil) != (want.LoadTimeMs == nil) {
			t.Errorf("log line %q does not match the result %+v", line, want)
		}
	}
}
