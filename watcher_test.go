package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	cmd            *exec.Cmd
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
	w.cmd = cmd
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

// fakeSite serves page at the site's address, and a main script that works.
func fakeSite(t *testing.T, page http.HandlerFunc) *httptest.Server {
	t.Helper()
	return fakeSiteWithScript(t, page, script)
}

func fakeSiteWithScript(t *testing.T, page, script http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/{$}", page)
	mux.Handle("/js/components/App.jsx", script)
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	return site
}

// page is the fake site's page, listing each script as the live page does.
func page(scripts ...string) string {
	html := "<html><head><title>Gym Tracker</title></head><body>"
	for _, src := range scripts {
		html += `<script type="text/babel" src="` + src + `"></script>`
	}
	return html + "</body></html>"
}

const mainScript = "js/components/App.jsx?v=89"

func healthy(rw http.ResponseWriter, _ *http.Request) {
	io.WriteString(rw, page(mainScript))
}

func script(rw http.ResponseWriter, _ *http.Request) {
	io.WriteString(rw, "function App() {}")
}

func TestStatusIsAnEmptyListBeforeTheFirstCheckFinishes(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
		io.WriteString(rw, page(mainScript))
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
	t.Parallel()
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

func TestTheMainScriptIsFetchedFromTheExactAddressThePageLists(t *testing.T) {
	t.Parallel()
	var asked atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/gym-tracker/{$}", func(rw http.ResponseWriter, _ *http.Request) {
		io.WriteString(rw, page("js/config.js?v=89", "js/components/App.jsx?v=89&amp;build=2"))
	})
	mux.HandleFunc("/gym-tracker/js/components/App.jsx", func(rw http.ResponseWriter, r *http.Request) {
		asked.Store(r.URL.String())
		script(rw, r)
	})
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	// The site redirects to add the slash, so the script's address is relative
	// to where the page ended up.
	w := startWatcher(t, site, "SITE_URL="+site.URL+"/gym-tracker", "CHECK_INTERVAL=1h")

	if got := w.waitForResults(t, 1)[0]; !got.Up {
		t.Errorf("result = %+v, want up", got)
	}
	if want := "/gym-tracker/js/components/App.jsx?v=89&build=2"; asked.Load() != want {
		t.Errorf("the script was asked for at %v, want %s", asked.Load(), want)
	}
}

func TestAPageThatDoesNotListTheMainScriptGivesAFailedResult(t *testing.T) {
	t.Parallel()
	// Each of these looks like the main script and would load, but isn't it.
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(rw http.ResponseWriter, _ *http.Request) {
		io.WriteString(rw, page("js/components/MyApp.jsx?v=89", "vendor/js/components/App.jsx",
			"js/components/App.jsx.map", "js/other.js?from=js/components/App.jsx")+
			`<!-- <script src="js/components/App.jsx?v=88"></script> -->`)
	})
	mux.HandleFunc("/", script)
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	w := startWatcher(t, site, "CHECK_INTERVAL=1h")

	got := w.waitForResults(t, 1)[0]
	want := "page doesn't list the main script js/components/App.jsx"
	if got.Up || got.Reason != want || got.LoadTimeMs == nil {
		t.Errorf("result = %+v, want down with a load time and %q as the reason", got, want)
	}
}

func TestTheMainScriptPathIsASetting(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(rw http.ResponseWriter, _ *http.Request) {
		io.WriteString(rw, page("js/Main.jsx?v=1"))
	})
	mux.HandleFunc("/js/Main.jsx", script)
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	w := startWatcher(t, site, "SCRIPT_PATH=js/Main.jsx", "CHECK_INTERVAL=1h")

	if got := w.waitForResults(t, 1)[0]; !got.Up {
		t.Errorf("result = %+v, want up", got)
	}
}

func TestAMainScriptThatReturnsAnErrorGivesAFailedResult(t *testing.T) {
	t.Parallel()
	site := fakeSiteWithScript(t, healthy, http.NotFound)
	w := startWatcher(t, site, "CHECK_INTERVAL=1h")

	got := w.waitForResults(t, 1)[0]
	if got.Up || got.Reason != "main script: status 404 Not Found" || got.LoadTimeMs == nil {
		t.Errorf("result = %+v, want down with a load time and the script's status as the reason", got)
	}
}

func TestAMainScriptThatStallsPartWayGivesAFailedResult(t *testing.T) {
	t.Parallel()
	site := fakeSiteWithScript(t, healthy, func(rw http.ResponseWriter, r *http.Request) {
		io.WriteString(rw, "function")
		rw.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=1h", "CHECK_TIMEOUT=500ms")

	got := w.waitForResults(t, 1)[0]
	if got.Up || got.Reason != "main script: timed out after 500ms" {
		t.Errorf("result = %+v, want down and a timeout on the script as the reason", got)
	}
}

func TestTheTimeoutCoversThePageAndTheMainScriptTogether(t *testing.T) {
	t.Parallel()
	// Each is within the timeout by itself, and the two together are not.
	slow := func(next http.HandlerFunc) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			time.Sleep(600 * time.Millisecond) // how slow the fake site is
			next(rw, r)
		}
	}
	site := fakeSiteWithScript(t, slow(healthy), slow(script))
	w := startWatcher(t, site, "CHECK_INTERVAL=1h", "CHECK_TIMEOUT=1s")

	got := w.waitForResults(t, 1)[0]
	if got.Up || got.Reason != "main script: timed out after 1s" {
		t.Errorf("result = %+v, want down and a timeout on the script as the reason", got)
	}
}

func TestLoadTimeLeavesOutTheMainScript(t *testing.T) {
	site := fakeSiteWithScript(t, healthy, func(rw http.ResponseWriter, r *http.Request) {
		time.Sleep(time.Second) // how slow the fake script is
		script(rw, r)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=1h")

	got := w.waitForResults(t, 1)[0]
	if !got.Up || got.LoadTimeMs == nil || *got.LoadTimeMs >= 1000 {
		t.Errorf("result = %+v, want up with a load time under the script's 1000 ms", got)
	}
}

func TestANewScriptVersionDoesNotCauseAFailure(t *testing.T) {
	var version atomic.Int32
	site := fakeSiteWithScript(t,
		func(rw http.ResponseWriter, _ *http.Request) {
			io.WriteString(rw, page(fmt.Sprintf("js/components/App.jsx?v=%d", version.Add(1))))
		},
		// Only the version the page now lists can be loaded.
		func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("v") != fmt.Sprint(version.Load()) {
				http.NotFound(rw, r)
				return
			}
			script(rw, r)
		})
	w := startWatcher(t, site, "CHECK_INTERVAL=300ms", "CHECK_TIMEOUT=250ms")

	for _, got := range w.waitForResults(t, 3) {
		if !got.Up {
			t.Errorf("result = %+v, want up", got)
		}
	}
}

func TestARecoveredSiteGivesASuccessfulResult(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(rw, "broken", http.StatusInternalServerError)
			return
		}
		healthy(rw, r)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=100ms", "CHECK_TIMEOUT=90ms")

	if got := w.waitForResults(t, 1)[0]; got.Up {
		t.Fatalf("result = %+v, want down", got)
	}
	down.Store(false)
	waitFor(t, "a successful result", func() bool {
		_, results := w.status(t)
		return results[0].Up && results[0].Reason == ""
	})
}

func TestAnInvalidSettingStopsStartupWithAMessageNamingIt(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, settings string }{
		{"SITE_URL", "SITE_URL=http://[::1"},
		{"SITE_URL", "SITE_URL=jmadkins99.github.io/gym-tracker/"},
		{"SITE_URL", "SITE_URL=ftp://example.com/"},
		{"SITE_URL", "SITE_URL=https:///gym-tracker/"},
		{"SCRIPT_PATH", "SCRIPT_PATH=js/%zz.jsx"},
		{"SCRIPT_PATH", "SCRIPT_PATH=js/components/App.jsx?v=89"},
		{"SCRIPT_PATH", "SCRIPT_PATH=https://example.com/App.jsx"},
		{"CHECK_INTERVAL", "CHECK_INTERVAL=soon"},
		{"CHECK_INTERVAL", "CHECK_INTERVAL=0s"},
		{"CHECK_INTERVAL", "CHECK_INTERVAL=-1m"},
		{"CHECK_TIMEOUT", "CHECK_TIMEOUT=10"},
		{"CHECK_TIMEOUT", "CHECK_TIMEOUT=0s"},
		{"CHECK_TIMEOUT", "CHECK_TIMEOUT=-10s"},
		{"CHECK_TIMEOUT", "CHECK_TIMEOUT=1m"},
		{"CHECK_TIMEOUT", "CHECK_INTERVAL=5s"},
		{"RESULTS_KEPT", "RESULTS_KEPT=many"},
		{"RESULTS_KEPT", "RESULTS_KEPT=0"},
		{"RESULTS_KEPT", "RESULTS_KEPT=-1"},
		{"PORT", "PORT=http"},
		{"PORT", "PORT=0"},
		{"PORT", "PORT=65536"},
	} {
		t.Run(test.settings, func(t *testing.T) {
			t.Parallel()
			// A watcher that accepts the setting keeps running, so give up on it.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0])
			// The site address is unreachable, so nothing contacts the live site.
			cmd.Env = []string{"RUN_WATCHER=1", "SITE_URL=http://127.0.0.1:1/", "PORT=18080", test.settings}
			out, err := cmd.Output()

			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("watcher ended with %v, want exit status 1; it wrote:\n%s", err, out)
			}
			var logged struct{ Msg, Error string }
			if err := json.Unmarshal(out, &logged); err != nil {
				t.Fatalf("startup message %q: %v", out, err)
			}
			if logged.Msg != "invalid setting" || !strings.HasPrefix(logged.Error, test.name+": ") {
				t.Errorf("startup message = %q, want an invalid setting message naming %s", out, test.name)
			}
		})
	}
}

func TestTheHealthAddressesStayHealthyWhileTheWatchedSiteIsDown(t *testing.T) {
	t.Parallel()
	site := fakeSite(t, func(rw http.ResponseWriter, _ *http.Request) {
		http.Error(rw, "broken", http.StatusInternalServerError)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=1h")

	if got := w.waitForResults(t, 1)[0]; got.Up {
		t.Fatalf("result = %+v, want down", got)
	}
	for _, path := range []string{"/livez", "/readyz"} {
		resp, err := http.Get(w.url + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s answered %s, want 200 OK", path, resp.Status)
		}
	}
}

// expectCleanExit waits for a watcher that was asked to stop.
func (w *watcher) expectCleanExit(t *testing.T) {
	t.Helper()
	exited := make(chan error, 1)
	go func() { exited <- w.cmd.Wait() }()
	select {
	case err := <-exited:
		if err != nil {
			t.Errorf("watcher ended with %v, want exit status 0; it wrote:\n%s", err, w.stdout.String())
		}
	case <-time.After(5 * time.Second):
		w.cmd.Process.Kill()
		<-exited
		t.Fatal("the watcher did not stop")
	}
}

func TestAStopSignalCancelsTheCheckInProgressWithoutRecordingIt(t *testing.T) {
	t.Parallel()
	for _, stop := range []os.Signal{syscall.SIGTERM, os.Interrupt} {
		t.Run(stop.String(), func(t *testing.T) {
			t.Parallel()
			requested := make(chan struct{})
			site := fakeSiteWithScript(t, healthy, func(_ http.ResponseWriter, r *http.Request) {
				close(requested)
				<-r.Context().Done()
			})
			w := startWatcher(t, site, "CHECK_INTERVAL=1h", "CHECK_TIMEOUT=30m")
			select {
			case <-requested:
			case <-time.After(5 * time.Second):
				t.Fatal("no check ran at startup")
			}

			if err := w.cmd.Process.Signal(stop); err != nil {
				t.Fatal(err)
			}
			w.expectCleanExit(t)
			if logged := w.stdout.String(); logged != "" {
				t.Errorf("the watcher logged %q, want nothing for a cancelled check", logged)
			}
		})
	}
}

func TestAStopSignalLetsARequestInProgressFinish(t *testing.T) {
	t.Parallel()
	w := startWatcher(t, fakeSite(t, healthy), "CHECK_INTERVAL=1h")
	w.waitForResults(t, 1)
	address := strings.TrimPrefix(w.url, "http://")

	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	// The answer is held back until the whole request has arrived.
	io.WriteString(conn, "GET /status HTTP/1.1\r\nHost: watcher\r\nContent-Length: 1\r\n\r\n")
	// The server takes connections in order, so an answer on a later one means
	// it has taken this one.
	later := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := later.Get(w.url + "/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if err := w.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the watcher to stop listening", func() bool {
		c, err := net.Dial("tcp", address)
		if err != nil {
			return true
		}
		c.Close()
		return false
	})
	io.WriteString(conn, "x")
	resp, err = http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("the request in progress got no answer: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("the request in progress got %s, want 200 OK", resp.Status)
	}
	w.expectCleanExit(t)
}

// metrics reads /metrics and returns the value of each series.
func (w *watcher) metrics(t *testing.T) map[string]float64 {
	t.Helper()
	resp, err := http.Get(w.url + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("/metrics answered %s as %q", resp.Status, resp.Header.Get("Content-Type"))
	}
	series := map[string]float64{}
	for line := range strings.Lines(string(body)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		name, text, _ := strings.Cut(strings.TrimSpace(line), " ")
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatalf("metrics line %q: %v", line, err)
		}
		series[name] = value
	}
	return series
}

const (
	succeededChecks = `watcher_checks_total{result="succeeded"}`
	failedChecks    = `watcher_checks_total{result="failed"}`
	loadTimeCount   = "watcher_page_load_time_seconds_count"
	loadTimeSum     = "watcher_page_load_time_seconds_sum"
)

func TestBothCheckCountersStartAtZero(t *testing.T) {
	t.Parallel()
	site := fakeSite(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	w := startWatcher(t, site, "CHECK_INTERVAL=1h", "CHECK_TIMEOUT=30m")

	got := w.metrics(t)
	for _, name := range []string{succeededChecks, failedChecks, loadTimeCount} {
		if value, ok := got[name]; !ok || value != 0 {
			t.Errorf("%s = %v (present: %v), want 0 before any check finishes", name, value, ok)
		}
	}
}

func TestTheMetricsMatchTheResults(t *testing.T) {
	// In turn: a page that doesn't load, a page that loads but counts as a
	// failure, and then a healthy page.
	var seen requests
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		seen.record()
		switch len(seen.all()) {
		case 1:
			http.Error(rw, "broken", http.StatusInternalServerError)
		case 2:
			io.WriteString(rw, page())
		default:
			time.Sleep(100 * time.Millisecond) // long enough to add up in the sum
			healthy(rw, r)
		}
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=400ms", "CHECK_TIMEOUT=300ms")
	w.waitForResults(t, 4)

	// Read the metrics between two readings of /status that agree, so that no
	// check finished in between.
	var results []shownResult
	var got map[string]float64
	waitFor(t, "a reading between checks", func() bool {
		before, _ := w.status(t)
		got = w.metrics(t)
		var after string
		after, results = w.status(t)
		return before == after
	})

	var succeeded, failed, loaded, seconds float64
	for _, r := range results {
		if r.Up {
			succeeded++
		} else {
			failed++
		}
		if r.LoadTimeMs != nil {
			loaded++
			seconds += float64(*r.LoadTimeMs) / 1000
		}
	}
	for name, want := range map[string]float64{
		succeededChecks: succeeded, failedChecks: failed, loadTimeCount: loaded, loadTimeSum: seconds,
	} {
		if diff := got[name] - want; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("%s = %v, want %v for the results %+v", name, got[name], want, results)
		}
	}
}

const lastCheckFinished = "watcher_last_check_finished_timestamp_seconds"

// unixSeconds is a time as the metrics give it.
func unixSeconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func TestNoLastCheckTimeIsPublishedBeforeTheFirstCheckFinishes(t *testing.T) {
	t.Parallel()
	site := fakeSite(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	w := startWatcher(t, site, "CHECK_INTERVAL=1h", "CHECK_TIMEOUT=30m")

	// A zero would show on the dashboard as a check in 1970.
	if value, ok := w.metrics(t)[lastCheckFinished]; ok {
		t.Errorf("%s = %v, want no series before any check finishes", lastCheckFinished, value)
	}
}

func TestTheLastCheckTimeIsWhenTheNewestCheckFinished(t *testing.T) {
	var seen requests
	site := fakeSite(t, func(rw http.ResponseWriter, r *http.Request) {
		seen.record()
		time.Sleep(300 * time.Millisecond) // how slow the fake page is
		http.Error(rw, "broken", http.StatusInternalServerError)
	})
	w := startWatcher(t, site, "CHECK_INTERVAL=600ms", "CHECK_TIMEOUT=500ms")

	// A failed check finishes too, and each one moves the time on.
	for n := 1; n <= 2; n++ {
		w.waitForResults(t, n)
		started := seen.all()[n-1]
		got := w.metrics(t)[lastCheckFinished]
		if got < unixSeconds(started.Add(300*time.Millisecond)) || got > unixSeconds(time.Now()) {
			t.Errorf("after check %d, %s = %f, want when it finished, after %f", n, lastCheckFinished, got, unixSeconds(started))
		}
	}
}
