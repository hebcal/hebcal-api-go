package handler

import (
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/rssfeed"
	"github.com/hebcal/hebcal-api-go/internal/service/shabbat"
	"github.com/hebcal/hebcal-api-go/pkg/rss"
)

// feedDay reads the day a dated feed is for: the dt (or gy/gm/gd) the query
// names, else today in New York. build is when the feed says it was made:
// now for today, else that day's midnight. A day that cannot be read is a 400.
func feedDay(w http.ResponseWriter, r *http.Request) (day model.GregDate, build time.Time, ok bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD")
		return day, build, false
	}
	dt, isToday, err := shabbat.QueryDate(r.URL.Query())
	if err != nil {
		httpx.WritePlainError(w, err)
		return day, build, false
	}
	now := model.NowNewYork()
	if isToday {
		return model.GregDateOf(now), now, true
	}
	return dt, dt.Midnight(now.Location()), true
}

// feedLang is the language a feed's file name ends in -- "fr" in
// index-fr.xml, "ashkenazi_romanian" in hdate-ashkenazi_romanian.xml -- or
// English when it names none.
func feedLang(p string) (string, error) {
	bn := path.Base(p)
	dash := strings.IndexByte(bn, '-')
	if dash < 0 {
		return "en", nil
	}
	lang, _, _ := strings.Cut(bn[dash+1:], ".")
	if !model.LocaleSupported(lang) {
		return "", &model.HTTPError{Status: http.StatusNotFound, Message: "Unknown locale: " + lang}
	}
	return lang, nil
}

// writeFeed sends a feed that describes the day ending at expires, unless
// the client's copy, tagged for that day, is still fresh.
func writeFeed(w http.ResponseWriter, r *http.Request, etagDay string, expires time.Time, ch func() (*rss.Channel, error)) {
	h := w.Header()
	h.Set("Expires", expires.UTC().Format(http.TimeFormat))
	etag := httpx.MakeETag(r, "day="+etagDay)
	h.Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	feed, err := ch()
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	writeRSS(w, feed)
}

// writeRSS sends a feed as the 200's body.
func writeRSS(w http.ResponseWriter, ch *rss.Channel) {
	h := w.Header()
	h.Set("Content-Type", rss.ContentType)
	w.Write(rss.Marshal(ch))
}

// sedrotRss serves the weekly Torah reading feeds, /sedrot/index[-<lang>].xml
// for the Diaspora and /sedrot/israel[-<lang>].xml for Israel, good until
// the week's Shabbat is over. The rest of /sedrot/ is the website's.
func (s *Server) sedrotRss(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, ".xml") {
		s.notFound(w, r)
		return
	}
	day, build, ok := feedDay(w, r)
	if !ok {
		return
	}
	lang, err := feedLang(r.URL.Path)
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	il := strings.HasPrefix(path.Base(r.URL.Path), "israel")
	ny := build.Location()
	t := day.Midnight(ny)
	saturday := t.AddDate(0, 0, int(time.Saturday-t.Weekday()))
	writeFeed(w, r, model.GregDateOf(saturday).String(), saturday.AddDate(0, 0, 1), func() (*rss.Channel, error) {
		start, end, err := shabbat.WeekRange(day, false, ny.String(), build)
		if err != nil {
			return nil, err
		}
		events, err := rssfeed.SedrotEvents(start, end, il)
		if err != nil {
			return nil, model.BadRequest("%s", err.Error())
		}
		memos, err := s.ICS.TorahMemos(r.Context(), events, il)
		if err != nil {
			s.Logger.Warn("torah memo lookup failed: " + err.Error())
			return nil, model.Unavailable("Torah reading service is not available")
		}
		return rssfeed.Sedrot(events, memos, il, lang, rssfeed.Site+r.URL.Path, build), nil
	})
}

// etcRss serves today's Hebrew date (/etc/hdate-<lang>.xml) and today's
// Daf Yomi or Mishna Yomi (/etc/dafyomi-<lang>.xml, /etc/myomi-<lang>.xml),
// good until midnight. Pages anywhere may read them, so they carry CORS and
// answer a preflight. The rest of /etc/ is the website's.
func (s *Server) etcRss(w http.ResponseWriter, r *http.Request) {
	bn := path.Base(r.URL.Path)
	kind, _, _ := strings.Cut(bn, "-")
	if !strings.HasSuffix(bn, ".xml") || (kind != "hdate" && kind != "dafyomi" && kind != "myomi") {
		s.notFound(w, r)
		return
	}
	httpx.SetCORS(w)
	if r.Method == http.MethodOptions {
		httpx.CORSPreflight(w, "GET")
		return
	}
	day, build, ok := feedDay(w, r)
	if !ok {
		return
	}
	lang, err := feedLang(r.URL.Path)
	if err != nil {
		httpx.WritePlainError(w, err)
		return
	}
	self := rssfeed.Site + r.URL.Path
	expires := day.Midnight(build.Location()).AddDate(0, 0, 1)
	writeFeed(w, r, day.String(), expires, func() (*rss.Channel, error) {
		if kind == "hdate" {
			return rssfeed.HebrewDate(day.HDate(), lang, self, build), nil
		}
		ch, ok := rssfeed.Learning(kind == "dafyomi", day, lang, self, build)
		if !ok {
			return nil, model.BadRequest("No reading for %s", day)
		}
		return ch, nil
	})
}
