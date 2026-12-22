package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/converter"
)

// converter implements /converter: the HTML page, and with cfg=json or cfg=xml
// the JSON and XML APIs.
func (s *Server) converter(w http.ResponseWriter, r *http.Request) {
	// The "/converter/" subtree pattern also catches bogus paths such as
	// /converter/csv0"XOR(...) — typically SQL-injection or vulnerability
	// probes that miss the exact /converter/csv route. Only the bare
	// endpoint and its trailing-slash form are valid here; reject anything
	// else with 400 rather than falling through to the cfg check below,
	// which would otherwise answer 501.
	if r.URL.Path != "/converter" && r.URL.Path != "/converter/" {
		httpx.WritePlainError(w, model.BadRequest("Not a valid converter request: %s", r.URL.Path))
		return
	}
	r = withAmpersands(r)
	q := r.URL.Query()
	// strict=1 keeps the historical behavior of rejecting a value with
	// trailing whitespace outright; every other request tolerates it,
	// matching the rest of the API surfaces.
	if q.Get("strict") != "1" {
		jsutil.TrimTrailingWhitespace(q)
	}
	cfg := q.Get("cfg")
	if cfg != "" {
		httpx.SetCORS(w)
	}
	switch r.Method {
	case http.MethodOptions:
		httpx.CORSPreflight(w, "GET, POST")
		return
	case http.MethodGet, http.MethodPost, http.MethodHead:
		// POST is accepted but any request body is ignored;
		// conversion parameters come from the URL only
	default:
		httpx.MethodNotAllowed(w, r.Method, "GET, POST, HEAD, OPTIONS")
		return
	}
	switch {
	case cfg == "json", cfg == "xml":
	case isDownloadHost(r):
		// the page belongs to www, whose links and assets it uses
		writeUnsupportedCfg(w, r, "")
		return
	case cfg == "", cfg == "html":
		s.converterPage(w, r, q)
		return
	default:
		httpx.WritePlainError(w, model.BadRequest("Invalid cfg parameter"))
		return
	}
	now := s.Now()
	p, err := converter.ParseQuery(q, now)
	// A GET request that omits every date parameter (bare /converter, or
	// h2g=1/g2h=1 with no hy/hm/hd or gy/gm/gd) resolves against "today" and
	// so must not be cached under a stable URL. Redirect to an equivalent
	// request that pins the date explicitly, with a short private
	// Cache-Control.
	//
	// HEAD redirects alongside GET: RFC 9110 §9.3.2 makes HEAD identical to
	// GET but for the content, so answering 200 here while GET answers 302
	// would misreport the resource to any client that probes with HEAD.
	// POST instead renders "today" directly, since a POST is not the
	// cacheable, followable request the redirect exists to fix.
	if err == nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && p.NoCache {
		redirectConverterNoCache(w, q, cfg, now)
		return
	}
	lg := q.Get("lg")
	if lg == "" {
		lg = "s"
	}
	if err != nil {
		writeConverterError(w, cfg, err)
		return
	}
	if p.IsRange && cfg != "json" {
		writeConverterError(w, cfg, model.BadRequest(converter.RangeRequiresCfgJSON))
		return
	}
	if !p.NoCache {
		etag := httpx.MakeETag(r, "")
		w.Header().Set("ETag", etag)
		// RFC 7232 §4.1: a 304 SHOULD carry the same Cache-Control
		// it would have sent on a 200
		w.Header().Set("Cache-Control", httpx.CacheControl1Year)
		if httpx.CheckFresh(r, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if cfg == "xml" {
		w.Header().Set("Content-Type", httpx.ContentTypeXML)
		w.Write(converter.RenderXML(p, q, lg))
		return
	}
	var body []byte
	if p.IsRange {
		body = converter.RenderRangeJSON(p, q, lg)
	} else {
		body = converter.RenderSingleJSON(p, q, lg)
	}
	w.Header().Set("Content-Type", httpx.ContentTypeJSON)
	if cb := converter.StripCallback(q.Get("callback")); cb != "" {
		w.Write([]byte(cb + "("))
		w.Write(body)
		w.Write([]byte(")\n"))
		return
	}
	w.Write(body)
}

// writeConverterError emits an error response in the format matching cfg.
func writeConverterError(w http.ResponseWriter, cfg string, err error) {
	if cfg == "xml" {
		w.Header().Set("Content-Type", httpx.ContentTypeXML)
		w.WriteHeader(model.StatusOf(err))
		fmt.Fprintf(w, "<error message=\"%s\" />\n", jsutil.XMLEscape(err.Error()))
		return
	}
	httpx.WriteJSONError(w, err)
}

// redirectConverterNoCache 302s a date-less API request to an equivalent URL
// with gd/gm/gy pinned to today, keeping cfg and lg. The API does not look up
// the caller's location, so today is New York's civil date and the redirect
// never carries gs=on or i=on, which depend on where the caller is.
func redirectConverterNoCache(w http.ResponseWriter, q url.Values, cfg string, gd model.GregDate) {
	redirectConverter(w, converter.GregorianQuery(gd, false, false)+"&cfg="+cfg+lgParam(q))
}

// lgParam repeats the request's lg in a redirect's query string.
func lgParam(q url.Values) string {
	if v := q.Get("lg"); v != "" {
		return "&lg=" + url.QueryEscape(v)
	}
	return ""
}

// redirectConverter sends a request for today's date to /converter with the
// given query, which names it. The answer depends on the time and perhaps on
// the caller, so it is private and short-lived.
func redirectConverter(w http.ResponseWriter, query string) {
	location := "https://www.hebcal.com/converter?" + query
	w.Header().Set("Cache-Control", "private, max-age=1200")
	w.Header().Set("Location", location)
	w.Header().Set("Content-Type", httpx.ContentTypeText)
	w.WriteHeader(http.StatusFound)
	fmt.Fprintf(w, "Redirecting to %s\n", location)
}

// withAmpersands returns r with ';' between query parameters, as old links to
// the site have it, replaced by '&'. The request itself is left alone for the
// access log.
func withAmpersands(r *http.Request) *http.Request {
	if !strings.Contains(r.URL.RawQuery, ";") {
		return r
	}
	r2, u := *r, *r.URL
	u.RawQuery = strings.ReplaceAll(u.RawQuery, ";", "&")
	r2.URL = &u
	return &r2
}

// converterCSV implements the /converter/csv download.
func (s *Server) converterCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD")
		return
	}
	r = withAmpersands(r)
	q := r.URL.Query()
	if q.Get("strict") != "1" {
		jsutil.TrimTrailingWhitespace(q)
	}
	if q.Get("cfg") != "" {
		httpx.SetCORS(w)
	}
	p, err := converter.ParseQuery(q, s.Now())
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	if p.IsRange {
		httpx.WritePlainError(w,
			model.BadRequest("Date range conversion is not supported for CSV download"))
		return
	}
	// The CSV lists the anniversaries of one named date. A request that
	// names none (no hd/hm/hy, gd/gm/gy or date) would otherwise resolve
	// against today, which no link ever asks for, so it is a 400.
	if p.NoCache {
		httpx.WritePlainError(w,
			model.BadRequest("CSV download requires a date (hd, hm, hy or gd, gm, gy)"))
		return
	}
	w.Header().Set("Cache-Control", httpx.CacheControl7Days)
	etag := httpx.MakeETag(r, "")
	w.Header().Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=%q", converter.CSVFilename(p.HD)))
	w.Header().Set("Content-Type", httpx.ContentTypeCSV)
	w.Write(converter.RenderCSV(p.HD))
}
