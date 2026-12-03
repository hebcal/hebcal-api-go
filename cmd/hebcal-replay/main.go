// Command hebcal-replay replays hebcal-api's access log against a test
// instance, with the original timing, to reproduce production load.
//
// Each log line becomes one request, sent when it originally started (the
// logged time, which is when the response finished, less its duration),
// compressed or sped up by -speed. Requests are fired open-loop: a slow
// response never delays the next send, so a flood arrives as a flood and the
// server's queueing shows up in the latencies, as it did in production. The
// headers that change what the server does are sent as logged: Host (routing,
// the 421 for download.hebcal.com), User-Agent (the Yahrzeit routes vary on
// it), the client IP as X-Client-IP, If-None-Match and If-Modified-Since (so
// a logged 304 is a 304 again, not a render), and the response's
// Content-Encoding as Accept-Encoding (so compression costs what it did).
// POST /mcp bodies are replayed from postBody when -methods includes POST.
//
// The log is ordered by finish time, so lines are reordered by start time in
// a sliding window (-window) as they are read; the whole log is never held in
// memory, and gzipped logs are read directly.
//
// At the end it prints, per route group, the replayed latencies beside the
// ones the log recorded for the same requests, the status codes that came out
// differently, and how far the sender fell behind its schedule (if that lag is
// large, the load generator, not the server, was the bottleneck). -out writes
// one JSON line per request for closer analysis.
//
// Run it from a different machine from the server under test: on a one-CPU
// box, a co-located load generator takes the CPU the measurement is about.
//
//	hebcal-replay -target http://10.0.0.5:8082 \
//	    -from 2026-12-03T11:50:00Z -to 2026-12-03T12:45:00Z \
//	    -out results.jsonl api.log.1.gz
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"container/heap"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// entry is the part of an access-log line a replay needs.
type entry struct {
	Time     float64         `json:"time"`     // unix ms, when the response finished
	Duration float64         `json:"duration"` // ms
	Status   int             `json:"status"`
	Method   string          `json:"method"`
	Host     string          `json:"host"`
	URL      string          `json:"url"`
	UA       string          `json:"ua"`
	IP       string          `json:"ip"`
	Enc      string          `json:"enc"`
	INM      string          `json:"inm"`
	IMS      string          `json:"ims"`
	PostBody json.RawMessage `json:"postBody"`

	start float64 // unix ms, Time - Duration
}

// result is one replayed request, as written to -out.
type result struct {
	Offset    float64 `json:"offset"` // s since the first request, in log time
	Lag       float64 `json:"lag"`    // ms the send was late against its schedule
	Method    string  `json:"method"`
	Host      string  `json:"host"`
	URL       string  `json:"url"`
	Group     string  `json:"group"`
	OrigMs    float64 `json:"origMs"`
	OrigCode  int     `json:"origStatus"`
	Ms        float64 `json:"ms"`
	Code      int     `json:"status"`
	Bytes     int64   `json:"bytes"`
	Err       string  `json:"err,omitempty"`
	XRespTime string  `json:"xResponseTime,omitempty"`
}

func main() {
	var (
		target      = flag.String("target", "", "base URL of the server under test, e.g. http://10.0.0.5:8082 (required)")
		speed       = flag.Float64("speed", 1, "replay speed: 2 sends the same requests in half the time")
		fromFlag    = flag.String("from", "", "replay requests that started at or after this time (RFC 3339 or unix ms)")
		toFlag      = flag.String("to", "", "replay requests that started before this time (RFC 3339 or unix ms)")
		methods     = flag.String("methods", "GET,HEAD", "methods to replay; POST is replayed only from a logged postBody (POST /mcp)")
		match       = flag.String("match", "", "replay only URLs matching this regexp, e.g. '\\.csv'")
		skip        = flag.String("skip", "^/ping$", "skip URLs matching this regexp")
		limit       = flag.Int("limit", 0, "stop after this many requests (0: no limit)")
		maxInflight = flag.Int("max-inflight", 5000, "drop (and count) a request rather than exceed this many outstanding")
		timeout     = flag.Duration("timeout", 60*time.Second, "per-request timeout")
		window      = flag.Duration("window", 2*time.Minute, "reorder window: longer than the slowest logged request")
		outFile     = flag.String("out", "", "write one JSON line per request to this file")
		dryRun      = flag.Bool("dry-run", false, "read and schedule, but send nothing: prints what would be replayed")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: hebcal-replay -target URL [flags] [access.log ...]\n"+
			"Reads stdin when no log is named; .gz logs are decompressed.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *target == "" && !*dryRun {
		flag.Usage()
		os.Exit(2)
	}
	if *speed <= 0 {
		fatalf("-speed must be positive")
	}
	base, err := url.Parse(strings.TrimRight(*target, "/"))
	if *target != "" && (err != nil || base.Scheme == "" || base.Host == "") {
		fatalf("-target %q is not an absolute URL", *target)
	}
	from, err := parseTime(*fromFlag, math.Inf(-1))
	if err != nil {
		fatalf("-from: %v", err)
	}
	to, err := parseTime(*toFlag, math.Inf(1))
	if err != nil {
		fatalf("-to: %v", err)
	}
	var matchRE, skipRE *regexp.Regexp
	if *match != "" {
		matchRE = regexp.MustCompile(*match)
	}
	if *skip != "" {
		skipRE = regexp.MustCompile(*skip)
	}
	allowed := map[string]bool{}
	for _, m := range strings.Split(*methods, ",") {
		if m = strings.ToUpper(strings.TrimSpace(m)); m != "" {
			allowed[m] = true
		}
	}
	keep := func(e *entry) bool {
		if e.URL == "" || !allowed[e.Method] || e.start < from || e.start >= to {
			return false
		}
		if e.Method == http.MethodPost && len(e.PostBody) == 0 {
			return false
		}
		if skipRE != nil && skipRE.MatchString(e.URL) {
			return false
		}
		return matchRE == nil || matchRE.MatchString(e.URL)
	}

	var out *json.Encoder
	if *outFile != "" {
		f, err := os.Create(*outFile)
		if err != nil {
			fatalf("%v", err)
		}
		defer f.Close()
		bw := bufio.NewWriterSize(f, 1<<20)
		defer bw.Flush()
		out = json.NewEncoder(bw)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	entries := make(chan *entry, 4096)
	readErr := make(chan error, 1)
	var stats readStats
	go func() {
		readErr <- readLogs(flag.Args(), *window, keep, entries, &stats)
		close(entries)
	}()

	client := &http.Client{
		Timeout: *timeout,
		Transport: &http.Transport{
			Proxy:               nil, // the server under test, never a proxy
			DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns:        0,
			MaxIdleConnsPerHost: 1024,
			IdleConnTimeout:     90 * time.Second,
			DisableCompression:  true, // Accept-Encoding is set per request; bodies are discarded
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	var (
		wg       sync.WaitGroup
		inflight atomic.Int64
		dropped  atomic.Int64
		mu       sync.Mutex
		results  []result
		t0       float64
		wall0    time.Time
		sent     int
		progress = time.NewTicker(10 * time.Second)
	)
	defer progress.Stop()

loop:
	for e := range entries {
		if ctx.Err() != nil {
			break
		}
		if sent == 0 {
			t0, wall0 = e.start, time.Now()
		}
		offset := (e.start - t0) / 1000 // s of log time
		due := wall0.Add(time.Duration(offset / *speed * float64(time.Second)))
		if d := time.Until(due); d > 0 {
			timer := time.NewTimer(d)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				break loop
			}
		}
		select {
		case <-progress.C:
			fmt.Fprintf(os.Stderr, "%s  sent %d, in flight %d, dropped %d\n",
				time.Now().Format("15:04:05"), sent, inflight.Load(), dropped.Load())
		default:
		}
		sent++
		if *dryRun {
			mu.Lock()
			results = append(results, result{Offset: offset, Method: e.Method, Host: e.Host, URL: e.URL,
				Group: group(e.URL), OrigMs: e.Duration, OrigCode: e.Status})
			mu.Unlock()
		} else if inflight.Load() >= int64(*maxInflight) {
			dropped.Add(1)
		} else {
			lag := float64(time.Since(due).Microseconds()) / 1000
			inflight.Add(1)
			wg.Add(1)
			go func(e *entry) {
				defer wg.Done()
				defer inflight.Add(-1)
				// Not ctx: an interrupt stops new sends, and the requests
				// already out finish (or time out) and are counted.
				r := send(context.Background(), client, base, e)
				r.Offset, r.Lag = offset, lag
				mu.Lock()
				results = append(results, r)
				if out != nil {
					out.Encode(&r)
				}
				mu.Unlock()
			}(e)
		}
		if *limit > 0 && sent >= *limit {
			break
		}
	}
	interrupted := ctx.Err() != nil
	stop() // a second ^C now kills the process
	if interrupted {
		fmt.Fprintf(os.Stderr, "interrupted: waiting for %d requests in flight (^C again to quit)\n", inflight.Load())
	}
	wg.Wait()
	// Drain the reader so its goroutine ends, then report how it went.
	for range entries {
	}
	if err := <-readErr; err != nil && !interrupted {
		fmt.Fprintln(os.Stderr, "reading log:", err)
	}

	elapsed := time.Since(wall0)
	fmt.Printf("read %d lines (%d unparsable, %d filtered out, %d arrived after the reorder window)\n",
		stats.lines, stats.bad, stats.filtered, stats.late)
	if sent == 0 {
		fmt.Println("nothing to replay")
		return
	}
	if *dryRun {
		fmt.Printf("would replay %d requests spanning %.0fs of log time (%.0fs at -speed %g)\n",
			sent, results[len(results)-1].Offset, results[len(results)-1].Offset / *speed, *speed)
	} else {
		fmt.Printf("replayed %d requests in %s (%d dropped at -max-inflight %d)%s\n",
			sent, elapsed.Round(time.Millisecond), dropped.Load(), *maxInflight,
			map[bool]string{true: ", interrupted", false: ""}[interrupted])
	}
	summarize(os.Stdout, results, *dryRun)
}

// send issues one replayed request and reads the whole body, so the timing
// covers the transfer as a client sees it.
func send(ctx context.Context, client *http.Client, base *url.URL, e *entry) result {
	r := result{Method: e.Method, Host: e.Host, URL: e.URL, Group: group(e.URL),
		OrigMs: e.Duration, OrigCode: e.Status}
	var body io.Reader
	if e.Method == http.MethodPost {
		body = bytes.NewReader(postBody(e.PostBody))
	}
	req, err := http.NewRequestWithContext(ctx, e.Method, base.String()+e.URL, body)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	if e.Host != "" {
		req.Host = e.Host
	}
	ua := e.UA
	if ua == "" {
		ua = "hebcal-replay"
	}
	req.Header.Set("User-Agent", ua)
	if e.IP != "" {
		req.Header.Set("X-Client-IP", e.IP)
	}
	enc := e.Enc
	if enc == "" {
		enc = "identity"
	}
	req.Header.Set("Accept-Encoding", enc)
	if e.INM != "" {
		req.Header.Set("If-None-Match", e.INM)
	}
	if e.IMS != "" {
		req.Header.Set("If-Modified-Since", e.IMS)
	}
	if e.Method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		r.Ms = msSince(start)
		r.Err = err.Error()
		return r
	}
	r.Bytes, err = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	r.Ms = msSince(start)
	r.Code = resp.StatusCode
	r.XRespTime = resp.Header.Get("X-Response-Time")
	if err != nil {
		r.Err = err.Error()
	}
	return r
}

// postBody turns a logged postBody back into the bytes sent: a JSON body is
// logged as itself, anything else as a JSON string.
func postBody(raw json.RawMessage) []byte {
	var s string
	if len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &s) == nil {
		return []byte(s)
	}
	return raw
}

func msSince(t time.Time) float64 {
	return float64(time.Since(t).Microseconds()) / 1000
}

// group names a request's route for the summary: the extension of a
// download or feed, else the first path segment.
func group(u string) string {
	p := u
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	switch ext := path.Ext(p); ext {
	case ".csv", ".ics", ".pdf", ".xml":
		return ext[1:]
	}
	seg := strings.TrimPrefix(p, "/")
	if i := strings.IndexByte(seg, '/'); i >= 0 {
		seg = seg[:i]
	}
	if seg == "" {
		return "/"
	}
	return seg
}

// parseTime reads an RFC 3339 time or unix milliseconds; empty is def.
func parseTime(s string, def float64) (float64, error) {
	if s == "" {
		return def, nil
	}
	if ms, err := strconv.ParseFloat(s, 64); err == nil {
		return ms, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return 0, err
	}
	return float64(t.UnixMilli()), nil
}

type readStats struct {
	lines, bad, filtered, late int
}

// readLogs parses each log in turn (stdin when none is named), keeps the
// entries keep accepts, and sends them on in order of start time, reordering
// within window.
func readLogs(names []string, window time.Duration, keep func(*entry) bool, out chan<- *entry, st *readStats) error {
	if len(names) == 0 {
		names = []string{"-"}
	}
	var (
		h       startHeap
		maxEnd  float64
		emitted = math.Inf(-1)
		winMs   = float64(window.Milliseconds())
	)
	for _, name := range names {
		r, closeFn, err := openLog(name)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			st.lines++
			e := new(entry)
			if err := json.Unmarshal(sc.Bytes(), e); err != nil || e.Time == 0 {
				st.bad++
				continue
			}
			e.start = e.Time - e.Duration
			if !keep(e) {
				st.filtered++
				continue
			}
			if e.start < emitted {
				st.late++ // its turn has passed: send it now rather than never
			}
			heap.Push(&h, e)
			maxEnd = max(maxEnd, e.Time)
			for h.Len() > 0 && h[0].start < maxEnd-winMs {
				e := heap.Pop(&h).(*entry)
				emitted = max(emitted, e.start)
				out <- e
			}
		}
		closeFn()
		if err := sc.Err(); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	for h.Len() > 0 {
		out <- heap.Pop(&h).(*entry)
	}
	return nil
}

func openLog(name string) (io.Reader, func(), error) {
	if name == "-" {
		return os.Stdin, func() {}, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, nil, err
	}
	if !strings.HasSuffix(name, ".gz") {
		return f, func() { f.Close() }, nil
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	return gz, func() { gz.Close(); f.Close() }, nil
}

// startHeap is a min-heap of entries by start time.
type startHeap []*entry

func (h startHeap) Len() int           { return len(h) }
func (h startHeap) Less(i, j int) bool { return h[i].start < h[j].start }
func (h startHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *startHeap) Push(x any)        { *h = append(*h, x.(*entry)) }
func (h *startHeap) Pop() any {
	old := *h
	e := old[len(old)-1]
	*h = old[:len(old)-1]
	return e
}

// summarize prints latency percentiles per route group, replayed beside
// logged, then the status codes that changed and the sender's lag.
func summarize(w io.Writer, results []result, dryRun bool) {
	byGroup := map[string][]result{}
	for _, r := range results {
		byGroup[r.Group] = append(byGroup[r.Group], r)
		byGroup["ALL"] = append(byGroup["ALL"], r)
	}
	groups := make([]string, 0, len(byGroup))
	for g := range byGroup {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i] == "ALL" || groups[j] == "ALL" {
			return groups[j] == "ALL"
		}
		return len(byGroup[groups[i]]) > len(byGroup[groups[j]])
	})

	fmt.Fprintln(w)
	if dryRun {
		fmt.Fprintf(w, "%-16s %8s   %s\n", "group", "count", "logged ms p50/p90/p99/max")
	} else {
		fmt.Fprintf(w, "%-16s %8s %6s   %-31s   %s\n", "group", "count", "errors",
			"replayed ms p50/p90/p99/max", "logged ms p50/p90/p99/max")
	}
	for _, g := range groups {
		rs := byGroup[g]
		orig := make([]float64, len(rs))
		got := make([]float64, 0, len(rs))
		errs := 0
		for i, r := range rs {
			orig[i] = r.OrigMs
			if r.Err != "" {
				errs++
			} else {
				got = append(got, r.Ms)
			}
		}
		if dryRun {
			fmt.Fprintf(w, "%-16s %8d   %s\n", g, len(rs), pct(orig))
		} else {
			fmt.Fprintf(w, "%-16s %8d %6d   %-31s   %s\n", g, len(rs), errs, pct(got), pct(orig))
		}
	}
	if dryRun {
		return
	}

	changed := map[string]int{}
	errSamples := map[string]int{}
	lags := make([]float64, 0, len(results))
	for _, r := range results {
		lags = append(lags, r.Lag)
		if r.Err != "" {
			errSamples[trimErr(r.Err)]++
		} else if r.Code != r.OrigCode {
			changed[fmt.Sprintf("%d -> %d", r.OrigCode, r.Code)]++
		}
	}
	printCounts(w, "status changed (logged -> replayed)", changed)
	printCounts(w, "errors", errSamples)
	fmt.Fprintf(w, "\nsender lag ms p50/p90/p99/max: %s\n", pct(lags))
	slices.Sort(lags)
	if len(lags) > 0 && quantile(lags, 0.99) > 50 {
		fmt.Fprintln(w, "warning: the sender fell behind its schedule; the load generator may be the bottleneck")
	}
}

// trimErr drops the per-request part of a client error ("Get \"http://...\": ")
// so identical failures count together.
func trimErr(s string) string {
	if i := strings.LastIndex(s, "\": "); i >= 0 {
		return s[i+3:]
	}
	return s
}

func printCounts(w io.Writer, title string, m map[string]int) {
	if len(m) == 0 {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
	fmt.Fprintf(w, "\n%s:\n", title)
	for i, k := range keys {
		if i == 10 {
			fmt.Fprintf(w, "  ... %d more\n", len(keys)-10)
			break
		}
		fmt.Fprintf(w, "  %7d  %s\n", m[k], k)
	}
}

func pct(xs []float64) string {
	if len(xs) == 0 {
		return "-"
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	return fmt.Sprintf("%.0f / %.0f / %.0f / %.0f",
		quantile(s, 0.5), quantile(s, 0.9), quantile(s, 0.99), s[len(s)-1])
}

// quantile of sorted xs, nearest rank.
func quantile(sorted []float64, q float64) float64 {
	i := int(math.Ceil(q*float64(len(sorted)))) - 1
	return sorted[max(i, 0)]
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "hebcal-replay: "+format+"\n", args...)
	os.Exit(2)
}
