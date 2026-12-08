package handler

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	"github.com/hebcal/hebcal-api-go/internal/service/rssfeed"
	"github.com/hebcal/hebcal-api-go/internal/service/shabbat"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// shabbat implements GET /shabbat: the week's candle-lighting, Havdalah,
// portion and holidays as classic-API JSON (cfg=json), an RSS feed (cfg=r),
// or one of the widgets other sites embed (cfg=i, i2, j, j2). All of them
// read the query and cache the same way; JSON errors are JSON, cfg=j2's a
// script that logs them, the others' plain text.
func (s *Server) shabbat(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	jsutil.TrimTrailingWhitespace(q)
	httpx.SetCORS(w)
	switch r.Method {
	case http.MethodOptions:
		httpx.CORSPreflight(w, "GET")
		return
	case http.MethodGet, http.MethodHead:
		// handled below
	default:
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD, OPTIONS")
		return
	}
	// Scope gate: the HTML page is not ours (421 on download.hebcal.com).
	cfg := q.Get("cfg")
	widget := shabbat.IsWidget(cfg)
	if cfg != "json" && cfg != "r" && !widget {
		writeUnsupportedCfg(w, r, "Only cfg=json, r, i, i2, j and j2 are supported by this endpoint")
		return
	}
	writeError := httpx.WritePlainError
	switch cfg {
	case "json":
		writeError = httpx.WriteJSONError
		w.Header().Set("Content-Type", httpx.ContentTypeJSON)
	case shabbat.WidgetInsert:
		writeError = httpx.WriteScriptError
	}
	leyningParam := q.Get("leyning")
	leyningOff := leyningParam == "off" || leyningParam == "0"
	if s.DB == nil {
		writeError(w, dbUnavailable())
		return
	}

	loc, err := location.FromQuery(s.DB, q)
	if err != nil {
		writeError(w, err)
		return
	}
	if loc == nil {
		// Default to New York when no location is given.
		loc = s.DB.LookupLegacyCity("New York")
		if loc == nil {
			loc = s.DB.LookupGeoname(5128581)
		}
		if loc == nil {
			writeError(w, model.BadRequest("Location is required"))
			return
		}
	}

	dt, isToday, err := shabbat.QueryDate(q)
	if err != nil {
		writeError(w, err)
		return
	}
	// A calendar is only served for years the PDF routes would serve; an
	// explicit date outside that Gregorian range is a 400 here, not an empty
	// week. "Today" is always in range, so only a requested date is checked.
	if !isToday && !model.YearIsSupported(dt.Year, false) {
		writeError(w, model.BadRequest("Gregorian year %d out of range", dt.Year))
		return
	}
	// One clock reading picks the week; Expires is then derived from that
	// week (see ExpiresAfterWeek).
	now := time.Now()
	start, end, err := shabbat.WeekRange(dt, isToday, loc.TimeZoneID, now)
	if err != nil {
		writeError(w, err)
		return
	}

	// i=on puts a Diaspora location on the Israel schedule. The candle-lighting
	// custom still follows the location itself.
	il := loc.IsIsrael() || jsutil.IsOn(q.Get("i"))
	lg := shabbat.QueryLang(q)
	// /shabbat validates the locale and rejects an unknown name; the other
	// JSON routes accept any lg and quietly fall back to English.
	if !model.LocaleSupported(lg) {
		writeError(w, model.BadRequest("Locale '%s' not found", lg))
		return
	}
	locale := model.AliasLocale(lg)
	opts := shabbat.Options(loc, il, start, end, q)
	events, err := hebcal.HebrewCalendar(&opts)
	if err != nil {
		writeError(w, model.BadRequest("%s", err.Error()))
		return
	}
	if len(events) == 0 {
		writeError(w, model.BadRequest("Bad request: no events"))
		return
	}
	// Deliberately after the empty check: asking for Yom Tov only in a week
	// that has none is a fair question with an empty answer, so it returns
	// 200 and no items. Production filters before its own check and answers
	// 400 there.
	if jsutil.IsOn(q.Get("yto")) {
		events = shabbat.FilterYomTovOnly(events)
	}

	// Caching: an explicit date is cacheable for 7 days; the rolling "today"
	// window expires at the end of Saturday in the location's timezone.
	if !isToday {
		w.Header().Set("Cache-Control", httpx.CacheControl7Days)
	} else {
		// Expires follows the week in the body, not the clock.
		expires := shabbat.ExpiresAfterWeek(loc.TimeZoneID, start)
		w.Header().Set("Last-Modified", now.UTC().Format(http.TimeFormat))
		w.Header().Set("Expires", expires.UTC().Format(http.TimeFormat))
	}
	// The URL alone does not identify a dateless response: the same URL means
	// a different week after Saturday midnight. Without the week in the tag, a
	// cache revalidating last week's copy with If-None-Match got a 304 and kept
	// serving the old Shabbat indefinitely (Varnish revalidates objects in its
	// keep window exactly this way).
	etagExtra := ""
	if isToday {
		etagExtra = "week=" + start.String()
	}
	etag := httpx.MakeETag(r, etagExtra)
	w.Header().Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if cfg == "r" {
		s.shabbatRSS(w, r, q, events, loc, il, locale, &opts)
		return
	}
	if widget {
		s.shabbatWidget(w, r, q, cfg, events, loc, il, locale, &opts, writeError)
		return
	}

	// Torah readings come from the readings-svc sidecar, fetched only once a
	// body is actually going out. They are part of that body, so a failure
	// there is a failure of this request rather than something to paper over
	// with a partial answer.
	var leyningByDate map[string][]readings.Item
	if !leyningOff {
		leyningByDate, err = s.Readings.Leyning(r.Context(), start, end, il)
		if err != nil {
			s.Logger.Warn("leyning lookup failed: " + err.Error())
			// WriteJSONError drops the validators and freshness set above,
			// which describe the body we are no longer sending.
			writeError(w, model.Unavailable("Torah reading service is not available"))
			return
		}
	}

	hdp := q.Get("hdp") == "1"
	body := shabbat.Response(events, loc, il, locale, lg, hdp, queryClock(q), leyningByDate)
	writeShabbatBody(w, q, body)
}

// shabbatRSS answers cfg=r: the week as an RSS feed. Each item is dated by
// its event unless pubDate=0, the form the page's own feed link takes.
func (s *Server) shabbatRSS(w http.ResponseWriter, r *http.Request, q url.Values,
	events []event.CalEvent, loc *geodb.Location, il bool, locale string, opts *hebcal.Options) {
	memos, err := s.ICS.TorahMemos(r.Context(), events, il)
	if err != nil {
		s.Logger.Warn("torah memo lookup failed: " + err.Error())
		httpx.WritePlainError(w, model.Unavailable("Torah reading service is not available"))
		return
	}
	page := shabbat.PageQuery(loc, q, opts)
	feed := &rssfeed.Feed{
		Locale:       locale,
		Location:     loc,
		IL:           il,
		Clock:        queryClock(q),
		MainURL:      shabbat.PageURL + "?" + page,
		EventPubDate: !pubDateOff(q),
		BuildDate:    model.NowNewYork(),
		TorahMemos:   memos,
	}
	ch := feed.Channel(shabbat.FeedTitle(loc, locale), "",
		shabbat.PageURL+"?cfg=r&"+page+"&pubDate=0", rssfeed.Language(locale), feed.Items(events, nil))
	writeRSS(w, ch)
}

// widgetCSP is the Content-Security-Policy of the iframe widget, a document
// whose only resource is its inline <style>.
const widgetCSP = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"

// shabbatWidget answers cfg=i, i2, j and j2: the week as a list for another
// site to embed. Its links credit the embedding site (the Referer) or else
// shabbat1c.
func (s *Server) shabbatWidget(w http.ResponseWriter, r *http.Request, q url.Values, cfg string,
	events []event.CalEvent, loc *geodb.Location, il bool, locale string, opts *hebcal.Options,
	writeError func(http.ResponseWriter, error)) {
	target := "_top"
	if v, ok := q["tgt"]; ok && len(v) > 0 {
		target = v[0]
	}
	source := utmSourceFromRef(r.Header.Get("Referer"))
	if source == "" {
		source = "shabbat1c"
	}
	wg := &shabbat.Widget{
		Cfg:      cfg,
		Events:   events,
		Location: loc,
		IL:       il,
		Locale:   locale,
		Clock:    queryClock(q),
		Target:   target,
		Source:   source,
		PageURL:  shabbat.PageURL + "?" + shabbat.PageQuery(loc, q, opts),
	}
	body, err := wg.Render()
	if err != nil {
		writeError(w, err)
		return
	}
	switch {
	case shabbat.IsScript(cfg):
		w.Header().Set("Content-Type", httpx.ContentTypeJS)
	case cfg == shabbat.WidgetIframe:
		w.Header().Set("Content-Security-Policy", widgetCSP)
		fallthrough
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	w.Write(body)
}

// pubDateOff reads pubDate as a number, the way a loose comparison with 0
// does: present and empty, or zero.
func pubDateOff(q url.Values) bool {
	v, ok := q["pubDate"]
	if !ok || len(v) == 0 {
		return false
	}
	s := strings.TrimSpace(v[0])
	if s == "" {
		return true
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && f == 0
}

// queryClock reads the h12 override, or event.ClockAuto when the request does
// not ask. h12=0 and h12=off both mean 24-hour; anything else present means
// 12-hour.
func queryClock(q url.Values) event.ClockFormat {
	switch q.Get("h12") {
	case "":
		return event.ClockAuto
	case "off", "0":
		return event.Clock24
	}
	return event.Clock12
}

const jsonpCallbackMaxLen = 128

var jsonpCallbackRe = regexp.MustCompile(`^[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*$`)

// writeShabbatBody writes the response, wrapping it in a JSONP callback when
// one is requested. A callback that is too long or not a plain dotted
// identifier is ignored rather than sanitized, so a bad one still yields
// ordinary JSON.
func writeShabbatBody(w http.ResponseWriter, q url.Values, body interface{}) {
	callback := q.Get("callback")
	if len(callback) == 0 || len(callback) > jsonpCallbackMaxLen || !jsonpCallbackRe.MatchString(callback) {
		w.Write(jsutil.Marshal(body))
		return
	}
	w.Header().Set("Content-Type", httpx.ContentTypeJSONP)
	w.Write([]byte(callback + "("))
	w.Write(jsutil.Marshal(body))
	w.Write([]byte(")\n"))
}
