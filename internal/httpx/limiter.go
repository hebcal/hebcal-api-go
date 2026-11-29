package httpx

import (
	"errors"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// downloadShedTotal counts download requests (PDF, CSV and iCalendar) refused because the
// service was already at its concurrency limit, so an operator can see load-shedding happening in
// /metrics rather than inferring it from latency.
var downloadShedTotal = promauto.NewCounter(prometheus.CounterOpts{
	Name: "download_shed_total",
	Help: "Download (PDF, CSV and iCalendar) requests rejected with 429 because the concurrency limit was reached",
})

// downloadInflight is the number of download requests holding a slot right now. It is
// the signal for tuning -download-max-concurrency: watch it against the cap, and
// against go_memstats_heap_inuse_bytes, to see how close a flood drives the pool
// to its limit before it starts shedding. A gauge, not a log line -- per-request
// heap cannot be attributed under concurrency, and ReadMemStats stops the world.
var downloadInflight = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "download_inflight",
	Help: "Download requests (PDF, CSV and iCalendar) currently holding a concurrency slot",
})

// Limiter bounds how many wrapped handlers run at once and sheds the overflow
// with 429 rather than letting it queue.
//
// The PDF calendars are the reason it exists. Each render is only ~50ms of CPU
// but churns tens of MiB of transient heap, so on a small box an unbounded
// flood of simultaneous renders grows the heap past physical RAM and the
// machine starts swapping -- which is what turned a 50ms request into the 10-25s
// durations seen in production. Capping concurrency bounds the peak working set
// (roughly max * per-render footprint) and keeps each render running at full
// speed instead of thrashing.
//
// A request that cannot get a slot waits up to Wait for one, then is refused
// with 429 + Retry-After. Shedding beats queueing here: a request left waiting
// only ties up memory, and the client is told when to come back.
type Limiter struct {
	sem  chan struct{}
	wait time.Duration
}

// NewLimiter returns a Limiter allowing max concurrent handlers, refusing a
// waiting request after wait. A max of zero (or less) disables limiting, in
// which case Wrap returns the handler unchanged.
func NewLimiter(max int, wait time.Duration) *Limiter {
	if max <= 0 {
		return nil
	}
	return &Limiter{sem: make(chan struct{}, max), wait: wait}
}

// Wrap gates h behind the limiter. A nil Limiter (max <= 0) is a no-op, so the
// feature can be turned off by configuration without a second code path.
func (l *Limiter) Wrap(h http.HandlerFunc) http.HandlerFunc {
	if l == nil {
		return h
	}
	return func(w http.ResponseWriter, r *http.Request) {
		// Fast path: a free slot, taken without arming a timer.
		select {
		case l.sem <- struct{}{}:
			defer l.release()
			downloadInflight.Inc()
			h(w, r)
			return
		default:
		}
		// Saturated: wait a bounded time for a slot, but give up early if the
		// client has already gone away (no point rendering for a closed socket).
		timer := time.NewTimer(l.wait)
		defer timer.Stop()
		select {
		case l.sem <- struct{}{}:
			defer l.release()
			downloadInflight.Inc()
			h(w, r)
		case <-r.Context().Done():
			downloadShedTotal.Inc()
			err := errors.New("client closed request")
			RecordError(w, err)
			http.Error(w, err.Error(), 499)
		case <-timer.C:
			downloadShedTotal.Inc()
			// A shed response must not be cached: it says "busy now", not
			// "this calendar does not exist". http.Error sets no Cache-Control,
			// and the handler that would have set the 14-day one never runs.
			w.Header().Set("Retry-After", "10")
			err := errors.New("server is busy; please retry")
			RecordError(w, err)
			http.Error(w, err.Error(), http.StatusTooManyRequests)
		}
	}
}

// release frees a slot and updates the in-flight gauge. Paired with the Inc()
// that follows each successful acquire.
func (l *Limiter) release() {
	<-l.sem
	downloadInflight.Dec()
}
