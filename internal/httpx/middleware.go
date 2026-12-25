package httpx

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/hebcal/hebcal-api-go/internal/logger"
	"github.com/hebcal/hebcal-api-go/internal/reqlog"
)

var httpRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "http_requests_total",
	Help: "Total number of HTTP requests",
}, []string{"method", "status"})

// httpRequestDuration records handler-to-last-byte time per route. The buckets
// are dense below 200ms, where nearly every response lands: the JSON routes sit
// under a millisecond, and a third of the calendar downloads land in 10-20ms.
// The tail to 10s is mostly the download limiter: a request refused after its
// 5s queue wait is recorded just past 5s, so the 5-10s bucket is shed traffic,
// not slow renders.
// route is one of the groups in routeGroups (or "other"), never the URL, so its
// cardinality is bounded.
var httpRequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "http_request_duration_seconds",
	Help:    "HTTP request latency in seconds, by route",
	Buckets: []float64{0.0005, 0.001, 0.0025, 0.005, 0.01, 0.015, 0.02, 0.03, 0.05, 0.075, 0.1, 0.15, 0.2, 0.3, 0.5, 0.75, 1, 2.5, 5, 10},
}, []string{"route"})

// routeGroups buckets URL paths into the route label of the latency histogram.
// A prefix matches a whole path segment ("/s" matches "/s/5786" but not
// "/shabbat"), and the longest matching prefix wins, so "/converter/csv" is
// not counted as "/converter" and "/v2/y" is not counted as "/v2/h". The
// "cal" group is never a label itself: routeLabel splits it by format.
var routeGroups = []struct{ label, prefix string }{
	{"complete", "/complete"},
	{"complete", "/complete.php"},
	{"complete", "/geo"},
	{"leyning", "/leyning"},
	{"redir", "/h"},
	{"redir", "/o"},
	{"redir", "/s"},
	{"cal", "/v2/h"},
	{"cal", "/export"},
	{"cal", "/hebcal/index.cgi"},
	{"cal", "/v4"},
	{"hebcal-api", "/hebcal"},
	{"yahrzeit", "/v3"},
	{"yahrzeit", "/v2/y"},
	{"yahrzeit", "/yahrzeit/yahrzeit.cgi"},
	{"mcp", "/mcp"},
	{"holiday-pdf", "/holidays"},
	{"converter-html", "/converter"},
	{"converter-csv", "/converter/csv"},
	{"shabbat-json", "/shabbat"},
	{"shabbat-fridge", "/shabbat/fridge.cgi"},
	{"rss", "/sedrot"},
	{"rss", "/etc"},
	{"zmanim", "/zmanim"},
	{"zmanim", "/zmanim2"},
	{"zmanim", "/sunrs"},
	{"static", "/ical"},
	{"static", "/favicon.ico"},
	{"static", "/robots.txt"},
}

// routeLabel names the group r's URL path belongs to, so the histogram has a
// fixed, small set of label values whatever the URL. A path outside every
// group (including "/ping", which the caller skips) is "other". A calendar
// download is labelled by its extension -- "cal-csv", "cal-ics" or "cal-pdf",
// the same suffixes the download handler dispatches on -- and one with any
// other extension, which that handler answers 404, is "other". The calendar
// API is "hebcal-api" whatever its format, and on any path beginning /hebcal
// that no other group claims (/hebcal/v3/, /hebcal.ics), as it is served.
// /shabbat's RSS feed (cfg=r) is "shabbat-rss", and its widgets (cfg=i, i2,
// j and j2) "shabbat-widget", apart from its JSON. /converter's JSON and XML
// (cfg=json, cfg=xml) are "converter-api"; everything else there, a request
// with an unknown cfg included, is "converter-html".
func routeLabel(r *http.Request) string {
	path := r.URL.Path
	label, best := "other", 0
	for _, g := range routeGroups {
		n := len(g.prefix)
		if n <= best || !strings.HasPrefix(path, g.prefix) {
			continue
		}
		if len(path) == n || path[n] == '/' {
			label, best = g.label, n
		}
	}
	if label == "cal" {
		switch {
		case strings.HasSuffix(path, ".csv"):
			return "cal-csv"
		case strings.HasSuffix(path, ".ics"):
			return "cal-ics"
		case strings.HasSuffix(path, ".pdf"):
			return "cal-pdf"
		default:
			return "other"
		}
	}
	if label == "other" && strings.HasPrefix(path, "/hebcal") {
		return "hebcal-api"
	}
	if label == "shabbat-json" {
		switch r.URL.Query().Get("cfg") {
		case "r":
			return "shabbat-rss"
		case "i", "i2", "j", "j2":
			return "shabbat-widget"
		}
	}
	if label == "converter-html" {
		switch converterCfg(r) {
		case "json", "xml":
			return "converter-api"
		}
	}
	return label
}

// converterCfg reads cfg from a /converter request as its handler does: ';'
// separates parameters as well as '&', and trailing whitespace is ignored.
func converterCfg(r *http.Request) string {
	// An error means some malformed pair was dropped; the rest still parse.
	q, _ := url.ParseQuery(strings.ReplaceAll(r.URL.RawQuery, ";", "&"))
	return strings.TrimRightFunc(q.Get("cfg"), unicode.IsSpace)
}

// bufWriter buffers the response so the middleware can compress it, set
// Content-Length, and log the final status/size. It also carries the request's
// reqlog.Collector, so an error helper handed this writer can record the error
// value it renders for the access log's "msg" field (see RecordError).
type bufWriter struct {
	header http.Header
	buf    bytes.Buffer
	status int
	calls  *reqlog.Collector
}

func newBufWriter(calls *reqlog.Collector) *bufWriter {
	return &bufWriter{header: make(http.Header), status: 200, calls: calls}
}

func (w *bufWriter) Header() http.Header { return w.header }

func (w *bufWriter) WriteHeader(status int) { w.status = status }

func (w *bufWriter) Write(p []byte) (int, error) { return w.buf.Write(p) }

// CompressThreshold was chosen empirically: response bodies just above it
// (multi-day batches, XML with several events) shrink 40-60% under
// gzip/brotli, while typical single-date JSON below it saves almost nothing
// over the header overhead. See TestThresholdExperiment.
const CompressThreshold = 512

// brotliQuality 6 matches the setting used by www.hebcal.com.
const brotliQuality = 6

// gzipWriters holds gzip.Writers for reuse. A new one allocates about 800 KB
// of compressor state, which dwarfs a typical body; Reset keeps that state.
var gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

// Brotli window sizes, in bits. brotliMaxLGWin is the library's default, so a
// large body compresses exactly as an unsized writer would. At 16 bits and
// below brotli switches to a weaker match finder, which costs a few percent on
// small bodies, so windows start at 17 (128 KB).
const (
	brotliMinLGWin = 17
	brotliMaxLGWin = 22
)

// brotliWriters holds brotli.Writers for reuse, one pool per window size,
// since a writer's window is fixed when it is created.
var brotliWriters [brotliMaxLGWin + 1]sync.Pool

func init() {
	for lg := brotliMinLGWin; lg <= brotliMaxLGWin; lg++ {
		opts := brotli.WriterOptions{Quality: brotliQuality, LGWin: lg}
		brotliWriters[lg].New = func() any { return brotli.NewWriterOptions(nil, opts) }
	}
}

// brotliLGWin returns the smallest window that holds a body of n bytes, so a
// short response does not need a writer with the default 4 MB ring buffer.
// Brotli reserves 16 bytes of each window. Only the stream header differs from
// a default-window encoding.
func brotliLGWin(n int) int {
	lg := brotliMinLGWin
	for lg < brotliMaxLGWin && (1<<lg)-16 < n {
		lg++
	}
	return lg
}

// compress encodes body with enc ("zstd", "br" or "gzip").
func compress(enc string, body []byte) []byte {
	if enc == "zstd" {
		return zstdEncoder.EncodeAll(body, nil)
	}
	// JSON, XML and CSV compress to well under half, so this sizes the buffer
	// without regrowing it in the common case.
	zbuf := bytes.NewBuffer(make([]byte, 0, len(body)/2))
	if enc == "br" {
		pool := &brotliWriters[brotliLGWin(len(body))]
		zw := pool.Get().(*brotli.Writer)
		zw.Reset(zbuf)
		zw.Write(body)
		zw.Close()
		zw.Reset(nil)
		pool.Put(zw)
	} else {
		zw := gzipWriters.Get().(*gzip.Writer)
		zw.Reset(zbuf)
		zw.Write(body)
		zw.Close()
		zw.Reset(nil)
		gzipWriters.Put(zw)
	}
	return zbuf.Bytes()
}

// zstdEncoder compresses whole buffered bodies with EncodeAll, which is safe
// for concurrent use. The default level is comparable to gzip -6 in speed and
// beats it on size.
var zstdEncoder, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))

// negotiateEncoding picks the response encoding from Accept-Encoding,
// preferring zstd, then brotli, with the same simple substring matching the
// ETag classing uses.
func negotiateEncoding(r *http.Request) string {
	ae := r.Header.Get("Accept-Encoding")
	if strings.Contains(ae, "zstd") {
		return "zstd"
	}
	if strings.Contains(ae, "br") {
		return "br"
	}
	if strings.Contains(ae, "gzip") {
		return "gzip"
	}
	return ""
}

func compressibleType(contentType string) bool {
	return strings.HasPrefix(contentType, "text/") ||
		strings.HasPrefix(contentType, "application/json") ||
		strings.HasPrefix(contentType, "application/xml") ||
		strings.HasPrefix(contentType, "application/rss+xml")
}

// Middleware wraps route handlers with the response processing every route
// shares.
type Middleware struct {
	Logger *logger.AccessLogger
}

// callHandler runs h and recovers a panic into a 500, so a bug in one handler
// answers one request rather than taking down the process. h writes into bw
// rather than the real ResponseWriter, so a recovered panic can still discard
// a partial body and set a clean status; that would not be safe against the
// real http.ResponseWriter, which may already have flushed a header.
func (m *Middleware) callHandler(bw *bufWriter, r *http.Request, h http.HandlerFunc, calls *reqlog.Collector) {
	defer func() {
		if rec := recover(); rec != nil {
			m.Logger.Write(logger.LevelError, []logger.KV{
				{K: "panic", V: logger.String(fmt.Sprint(rec))},
				{K: "stack", V: logger.String(string(debug.Stack()))},
				{K: "url", V: logger.String(r.URL.RequestURI())},
			})
			bw.buf.Reset()
			bw.header = make(http.Header)
			bw.status = http.StatusInternalServerError
			calls.SetError(fmt.Errorf("panic: %v", rec))
			http.Error(bw, "Internal Server Error", http.StatusInternalServerError)
		}
	}()
	h(bw, r)
}

// Serve runs the handler with buffering, then applies zstd/brotli/gzip compression,
// response-time and length headers, Prometheus metrics, and access logging.
func (m *Middleware) Serve(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		// Seed a per-request collector so backend calls made deep in the handler
		// (readings-svc) can be folded into this request's single log line.
		ctx, calls := reqlog.NewContext(r.Context())
		bw := newBufWriter(calls)
		r = r.WithContext(ctx)
		m.callHandler(bw, r, h, calls)

		body := bw.buf.Bytes()
		uncompressedLen := len(body)
		contentType := bw.header.Get("Content-Type")
		if compressibleType(contentType) && bw.header.Get("Content-Encoding") == "" {
			enc := negotiateEncoding(r)
			// Only a body over the threshold is ever compressed, so only it varies
			// with Accept-Encoding. A smaller one is identical for every client and
			// is sent without Vary so a shared cache keeps a single copy. The test is
			// on size, not on this client's Accept-Encoding, so a large body sent
			// plain to a client with no Accept-Encoding is still marked.
			if uncompressedLen > CompressThreshold {
				if enc != "" {
					body = compress(enc, body)
					bw.header.Set("Content-Encoding", enc)
				}
				// Added, not set: a handler may already vary on something else.
				bw.header.Add("Vary", "Accept-Encoding")
			}
		}

		hdr := w.Header()
		for k, vv := range bw.header {
			for _, v := range vv {
				hdr.Add(k, v)
			}
		}
		durMs := float64(time.Since(start).Nanoseconds()) / 1e6
		hdr.Set("X-Response-Time", strconv.FormatFloat(durMs, 'f', 3, 64)+"ms")
		if bw.status != 304 && bw.status != 204 {
			hdr.Set("Content-Length", strconv.Itoa(len(body)))
		}
		w.WriteHeader(bw.status)
		if r.Method != http.MethodHead && bw.status != 304 && bw.status != 204 {
			w.Write(body)
		}

		httpRequestsTotal.WithLabelValues(r.Method, strconv.Itoa(bw.status)).Inc()
		// Health probes arrive every few seconds and answer in microseconds, which
		// would drag every aggregate percentile toward zero.
		if r.URL.Path != "/ping" {
			httpRequestDuration.WithLabelValues(routeLabel(r)).Observe(durMs / 1000)
		}
		m.logAccess(r, bw, uncompressedLen, start, calls)
	}
}

// logAccess writes one access-log line.
func (m *Middleware) logAccess(r *http.Request, bw *bufWriter, length int, start time.Time, calls *reqlog.Collector) {
	fields := []logger.KV{
		{K: "status", V: logger.Int(bw.status)},
	}
	// On a 4xx/5xx, log the error the response is rendering (e.g. the
	// OutOfRangeError's "No calendar for year 38") under "msg". The error
	// helpers record the value into the request's collector (see RecordError);
	// we render it here and place it right after status. A response written
	// without recording one falls back on its own body (see bodyMessage).
	if err := calls.Err(); err != nil {
		fields = append(fields, logger.KV{K: "msg", V: logger.String(err.Error())})
	} else if bw.status >= 400 {
		if msg := bodyMessage(bw); msg != "" {
			fields = append(fields, logger.KV{K: "msg", V: logger.String(msg)})
		}
	}
	if length > 0 {
		fields = append(fields, logger.KV{K: "length", V: logger.Int(length)})
	}
	fields = append(fields,
		logger.KV{K: "duration", V: logger.Millis(time.Since(start))},
		logger.KV{K: "ip", V: logger.String(ClientIP(r))},
		logger.KV{K: "method", V: logger.String(r.Method)},
		logger.KV{K: "host", V: logger.String(r.Host)},
		logger.KV{K: "url", V: logger.String(r.URL.RequestURI())},
		logger.KV{K: "ua", V: logger.String(r.Header.Get("User-Agent"))},
	)
	// A base64 PDF download URL (the /v4/ protobuf or the /v2/h/ query string) is
	// opaque in the logged url; the handler records the query string it decodes
	// to, which reproduces the request.
	if qs := calls.Query(); qs != "" {
		fields = append(fields, logger.KV{K: "qs", V: logger.String(qs)})
	}
	// The JSON-RPC body of a `POST /mcp` request, recorded by the mcp handler,
	// so the log shows which tool was called with what arguments.
	if pb := encodePostBody(calls.PostBody()); pb != nil {
		fields = append(fields, logger.KV{K: "postBody", V: pb})
	}
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		fields = append(fields, logger.KV{K: "inm", V: logger.String(inm)})
	}
	if ims := r.Header.Get("If-Modified-Since"); ims != "" {
		fields = append(fields, logger.KV{K: "ims", V: logger.String(ims)})
	}
	// The response's Last-Modified, beside the request's If-Modified-Since, so
	// a 304 or 200 to a conditional request can be checked against the file's
	// date from the log alone.
	if lm := bw.header.Get("Last-Modified"); lm != "" {
		fields = append(fields, logger.KV{K: "lm", V: logger.String(lm)})
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		fields = append(fields, logger.KV{K: "ref", V: logger.String(ref)})
	}
	if enc := bw.header.Get("Content-Encoding"); enc != "" {
		fields = append(fields, logger.KV{K: "enc", V: logger.String(enc)})
	}
	// A PDF request answered with the daily-learning fallback header records
	// which series were involved, so those requests can be found in the log.
	if un := bw.header.Get("X-Unsupported-Series"); un != "" {
		fields = append(fields, logger.KV{K: "unsupported", V: logger.String(un)})
	}
	// Fold any backend sub-requests this request made into a nested field: one
	// object for a single call, an array if the handler made several.
	if rs := encodeSubrequests(calls.Calls()); rs != nil {
		fields = append(fields, logger.KV{K: "subreq", V: rs})
	}
	level := logger.LevelInfo
	if bw.status >= 400 && bw.status != 404 {
		level = logger.LevelWarn
	}
	m.Logger.Write(level, fields)
}

// maxLoggedPostBody caps the postBody log field. JSON-RPC calls to /mcp are
// small (a method name plus a handful of arguments); the cap only guards
// against an oversized or pathological body bloating the log line.
const maxLoggedPostBody = 8192

// encodePostBody renders the recorded request body as the "postBody" log value.
// Valid JSON (the normal JSON-RPC case) is compacted so it embeds as a nested
// object on the single log line, exactly as the client sent it; anything else,
// or an over-cap body, is emitted as a bounded JSON string so the log line
// stays valid JSON either way. nil raw (no body recorded) omits the field.
func encodePostBody(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	if json.Valid(raw) {
		var compact bytes.Buffer
		if json.Compact(&compact, raw) == nil && compact.Len() <= maxLoggedPostBody {
			return compact.Bytes()
		}
	}
	if len(raw) > maxLoggedPostBody {
		raw = raw[:maxLoggedPostBody]
	}
	return logger.String(string(raw))
}

// encodeSubrequests renders the backend sub-requests as the log field value: a
// single {status,url,duration,length} object for one call, a JSON array for
// several, and nil (the field is omitted) for none. Duration is in
// milliseconds to the microsecond, as for the request's own duration.
func encodeSubrequests(calls []reqlog.Call) []byte {
	if len(calls) == 0 {
		return nil
	}
	var b bytes.Buffer
	if len(calls) > 1 {
		b.WriteByte('[')
	}
	for i, c := range calls {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"status":`)
		b.Write(logger.Int(c.Status))
		b.WriteString(`,"url":`)
		b.Write(logger.String(c.URL))
		b.WriteString(`,"duration":`)
		b.Write(logger.Millis(c.Duration))
		b.WriteString(`,"length":`)
		b.Write(logger.Int(c.Length))
		b.WriteByte('}')
	}
	if len(calls) > 1 {
		b.WriteByte(']')
	}
	return b.Bytes()
}

// maxBodyMessage caps the length of a "msg" taken from a response body.
const maxBodyMessage = 200

// bodyMessage derives an access-log "msg" from an error response whose
// handler recorded no error: the first line of a text/plain body, or the
// "error" member of a JSON body -- a string, or the "message" of a JSON-RPC
// error object. A message that only restates the status ("Not Found" on a
// 404) says nothing the status field does not, so it yields "", as does any
// other body.
func bodyMessage(bw *bufWriter) string {
	body := bw.buf.Bytes()
	var msg string
	ctype := bw.header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ctype, "text/plain"):
		line, _, _ := bytes.Cut(body, []byte("\n"))
		msg = string(line)
	case strings.HasPrefix(ctype, "application/json"):
		var v struct {
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(body, &v) != nil || len(v.Error) == 0 {
			return ""
		}
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(v.Error, &msg) != nil && json.Unmarshal(v.Error, &obj) == nil {
			msg = obj.Message
		}
	}
	msg = strings.TrimSpace(msg)
	if strings.EqualFold(msg, http.StatusText(bw.status)) {
		return ""
	}
	if len(msg) > maxBodyMessage {
		msg = strings.ToValidUTF8(msg[:maxBodyMessage], "")
	}
	return msg
}
