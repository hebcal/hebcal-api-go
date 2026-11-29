package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	csvsvc "github.com/hebcal/hebcal-api-go/internal/service/csv"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/hebcalapi"
	"github.com/hebcal/hebcal-api-go/internal/service/ical"
	"github.com/hebcal/hebcal-api-go/internal/service/rssfeed"
)

// cacheControl9Hours is the Cache-Control of a JSON calendar for "this
// year", which changes when the year does.
const cacheControl9Hours = "public, max-age=32400, s-maxage=32400"

// cacheControl6Hours is the same for an iCalendar feed.
const cacheControl6Hours = "public, max-age=21600, s-maxage=21600"

// maxHebcalICSEvents is the most events a /hebcal iCalendar feed holds.
const maxHebcalICSEvents = ical.MaxSubscriptionEvents + 1

// hebcalFormats are the cfg values /hebcal serves. Every other one -- the
// HTML page among them -- is 501.
var hebcalFormats = map[string]bool{"json": true, "fc": true, "e": true, "e2": true,
	"csv": true, "ics": true, "rss": true}

// hebcal implements GET /hebcal: the website's calendar as classic-API JSON
// (cfg=json), FullCalendar.io events (fc), an iCalendar file (ics), an
// Outlook CSV file (csv), an RSS feed (rss), or one of two old embeddable
// scripts (e, e2).
//
// Every format reads the query the same way (hebcalapi.Parse). JSON and fc
// errors are JSON, the rest plain text; none is cached.
func (s *Server) hebcal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	httpx.SetCORS(w)
	switch r.Method {
	case http.MethodOptions:
		httpx.CORSPreflight(w, "GET")
		return
	case http.MethodGet, http.MethodHead:
	default:
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD, OPTIONS")
		return
	}
	cfg := q.Get("cfg")
	if !hebcalFormats[cfg] {
		writeUnsupportedCfg(w, r, "Only cfg=json, fc, ics, csv, rss, e and e2 are supported by this endpoint")
		return
	}
	writeError := httpx.WritePlainError
	if cfg == "json" || cfg == "fc" {
		w.Header().Set("Content-Type", httpx.ContentTypeJSON)
		writeError = httpx.WriteJSONError
	}
	if s.DB == nil {
		writeError(w, dbUnavailable())
		return
	}
	now := model.NowNewYork()
	req, err := hebcalapi.Parse(q, s.DB, now)
	if err != nil {
		writeError(w, err)
		return
	}
	switch cfg {
	case "fc":
		if !req.StartEnd {
			writeError(w, model.BadRequest("Please specify required parameter 'start'"))
			return
		}
	case "e", "e2":
		if !req.StartEnd {
			req.Opts.NumYears = hebcalapi.LegacyJSYears
		}
		fallthrough
	case "ics", "rss":
		if req.OutOfRange() {
			writeError(w, &model.HTTPError{Status: http.StatusGone,
				Message: "No calendar for year " + strconv.Itoa(req.Opts.Year)})
			return
		}
	}

	h := w.Header()
	switch {
	case req.LongCache() || cfg == "fc":
		h.Set("Cache-Control", httpx.CacheControl7Days)
	case cfg == "ics":
		h.Set("Cache-Control", cacheControl6Hours)
	default:
		h.Set("Cache-Control", cacheControl9Hours)
	}
	// A calendar for "this year" depends on the date as well as the URL.
	etagExtra := ""
	if !req.LongCache() {
		etagExtra = "year=" + now.Format("2006-01-02")
	}
	etag := httpx.MakeETag(r, etagExtra)
	h.Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	switch cfg {
	case "ics":
		s.hebcalICS(w, r, req)
	case "csv":
		s.hebcalCSV(w, r, req)
	case "rss":
		s.hebcalRSS(w, r, req, now)
	default:
		s.hebcalItems(w, r, req, cfg, writeError)
	}
}

// hebcalItems answers the formats rendered here from the events: JSON,
// FullCalendar and the two scripts.
func (s *Server) hebcalItems(w http.ResponseWriter, r *http.Request, req *hebcalapi.Request,
	cfg string, writeError func(http.ResponseWriter, error)) {
	ctx := r.Context()
	events, err := req.Generate()
	if err != nil {
		writeError(w, err)
		return
	}
	learning, err := s.hebcalLearning(ctx, req)
	if err != nil {
		writeError(w, err)
		return
	}
	switch cfg {
	case "json":
		var leyning map[string][]readings.Item
		if req.Leyning {
			if start, end, ok := hebcalapi.LeyningRange(events); ok {
				leyning, err = s.Readings.Leyning(ctx, start, end, req.Opts.IL)
				if err != nil {
					s.Logger.Warn("leyning lookup failed: " + err.Error())
					writeError(w, model.Unavailable("Torah reading service is not available"))
					return
				}
			}
		}
		writeShabbatBody(w, r.URL.Query(), hebcalapi.Response(req, events, learning, leyning, time.Now()))
	case "fc":
		memos, err := s.ICS.TorahMemos(ctx, events, req.Opts.IL)
		if err != nil {
			s.Logger.Warn("torah memo lookup failed: " + err.Error())
			writeError(w, model.Unavailable("Torah reading service is not available"))
			return
		}
		w.Write(jsutil.Marshal(hebcalapi.FullCalendar(req, events, learning, memos.For)))
	case "e", "e2":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(hebcalapi.LegacyJS(req, cfg, events, learning, time.Now()))
	}
}

// hebcalLearning fetches the daily-learning rows readings-svc supplies for
// the series hebcal-go has no schedule for.
func (s *Server) hebcalLearning(ctx context.Context, req *hebcalapi.Request) ([]readings.Item, error) {
	if len(req.Fallback) == 0 {
		return nil, nil
	}
	start, end := req.LearningRange()
	items, err := download.NewLearningFetcher(s.Readings).FetchItems(ctx, req.Fallback, req.LG, start, end)
	if err != nil {
		s.Logger.Warn("learning lookup failed: " + err.Error())
		return nil, model.Unavailable("Daily learning service is not available")
	}
	return items, nil
}

// hebcalICS answers cfg=ics with the holiday feed's renderer, saved as a
// file and cut to maxHebcalICSEvents events.
func (s *Server) hebcalICS(w http.ResponseWriter, r *http.Request, req *hebcalapi.Request) {
	h := w.Header()
	feedReq := &ical.Request{
		Params:  req.DownloadParams(),
		Query:   download.NewICSQuery(req.Query),
		Missing: req.Fallback,
		GeoPos:  req.Location != nil && req.Location.Geo == "pos",
	}
	feed, err := s.ICS.Generate(r.Context(), feedReq)
	if err != nil {
		h.Del("ETag")
		h.Del("Cache-Control")
		writeDownloadError(w, err)
		return
	}
	feed.Truncate(maxHebcalICSEvents)
	res, err := s.ICS.Marshal(feed, s.Zones, r.RequestURI)
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	if res.Empty {
		h.Del("ETag")
		h.Set("Cache-Control", "max-age=86400")
	}
	h.Set("Content-Type", "text/calendar; charset=utf-8")
	h.Set("Content-Disposition", attachment(req.DownloadFilename()+".ics"))
	w.Write(res.Body)
}

// hebcalCSV answers cfg=csv with the download CSV's renderer.
func (s *Server) hebcalCSV(w http.ResponseWriter, r *http.Request, req *hebcalapi.Request) {
	h := w.Header()
	cal, err := s.CSV.Generate(r.Context(), req.DownloadParams(), req.Fallback)
	if err != nil {
		h.Del("ETag")
		h.Del("Cache-Control")
		writeDownloadError(w, err)
		return
	}
	h.Set("Content-Type", "text/x-csv; charset=utf-8")
	h.Set("Content-Disposition", attachment(req.DownloadFilename()+".csv"))
	w.Write(csvsvc.Render(cal))
}

// hebcalRSS answers cfg=rss: the calendar as an RSS feed whose items link to
// their pages, or to the calendar page for that day.
func (s *Server) hebcalRSS(w http.ResponseWriter, r *http.Request, req *hebcalapi.Request, now time.Time) {
	ctx := r.Context()
	events, err := req.Generate()
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	learning, err := s.hebcalLearning(ctx, req)
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	memos, err := s.ICS.TorahMemos(ctx, events, req.Opts.IL)
	if err != nil {
		s.Logger.Warn("torah memo lookup failed: " + err.Error())
		httpx.WritePlainError(w, model.Unavailable("Torah reading service is not available"))
		return
	}
	page, self := req.PageURLs(r.URL.RawQuery)
	feed := &rssfeed.Feed{
		Locale:       req.Locale,
		Location:     req.Location,
		IL:           req.Opts.IL,
		Clock:        req.Clock,
		MainURL:      page,
		Source:       "api",
		EventPubDate: true,
		BuildDate:    now,
		TorahMemos:   memos,
	}
	ch := feed.Channel(req.Title(events), "", self, rssfeed.Language(req.Locale), feed.Items(events, learning))
	writeRSS(w, ch)
}
