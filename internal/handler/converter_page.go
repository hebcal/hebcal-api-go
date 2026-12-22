package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/config"
	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/converter"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	"github.com/hebcal/hebcal-api-go/internal/service/zmanim"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// siteCSP builds the Content-Security-Policy of a page of the website. Only
// scripts with the response's nonce, and those they load, run; the
// advertisement needs the wide style, image and frame sources.
func siteCSP(nonce string) string {
	return "script-src 'nonce-" + nonce + "' 'strict-dynamic' 'report-sample' https: 'unsafe-inline';" +
		" style-src 'self' https: data: 'unsafe-inline';" +
		" frame-ancestors https: data:;" +
		" frame-src https: data: blob:;" +
		" img-src 'self' https: data: blob:;" +
		" font-src 'self' data: https://fonts.gstatic.com/;" +
		" object-src 'none';" +
		" base-uri 'none'"
}

// hebrewFontPreload has the browser fetch the font of the large Hebrew date
// along with the page.
const hebrewFontPreload = `</i/adobehebrew-regular.woff2>; rel=preload; as=font; type="font/woff2"; crossorigin`

// converterPage serves the HTML form of /converter. A request that names a
// date is cacheable for a week. One that names none is redirected to today's
// date where the caller is. A bad request gets the page too, with a 400: the
// error above today's date and the forms to try again.
func (s *Server) converterPage(w http.ResponseWriter, r *http.Request, q url.Values) {
	today := s.Now()
	p, refused := converter.ParsePageQuery(q, today)
	if refused == nil && p.NoCache && r.Method != http.MethodPost {
		s.redirectConverterToday(w, r, q)
		return
	}
	h := w.Header()
	status := http.StatusOK
	switch {
	case refused != nil:
		httpx.RecordError(w, refused)
		status = model.StatusOf(refused)
		p = converter.G2H(today, false, true)
	case !p.NoCache:
		// Unlike a download's, the tag changes with the release: the page
		// names versioned stylesheets, and a cache that revalidated an old
		// copy by URL alone would keep it for good. The year is there for
		// what the page says relative to today.
		etag := httpx.MakeETag(r, "page "+config.APIVersion+" "+strconv.Itoa(today.HDate().Year()))
		h.Set("ETag", etag)
		h.Set("Cache-Control", httpx.CacheControl7Days)
		if httpx.CheckFresh(r, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	nonce := httpx.NewNonce()
	body, err := converter.RenderPage(p, q, today, refused, nonce)
	if err != nil {
		httpx.WritePlainError(w, model.Internal("%s", err.Error()))
		return
	}
	httpx.SetHTMLSecurity(w, siteCSP(nonce))
	h.Set("Link", hebrewFontPreload)
	h.Set("Content-Type", httpx.ContentTypeHTML)
	w.WriteHeader(status)
	w.Write(body)
}

// redirectConverterToday redirects to the page for the current date, which
// after sunset is the next Hebrew day's. The bare /converter goes by the
// caller's own location; a request with any other parameter by New York. A
// visitor who followed a link from another site keeps it as utm_source.
func (s *Server) redirectConverterToday(w http.ResponseWriter, r *http.Request, q url.Values) {
	loc := &newYork
	if r.URL.RawQuery == "" {
		loc = s.visitorLocation(r)
	}
	now := time.Now
	if s.Clock != nil {
		now = s.Clock
	}
	date, afterSunset := zmanim.DateAndSunset(now(), loc)
	query := converter.GregorianQuery(date, afterSunset, loc.IsIsrael()) + lgParam(q)
	if src := utmSourceFromRef(r.Header.Get("Referer")); src != "" {
		query += "&utm_source=" + url.QueryEscape(src)
	}
	redirectConverter(w, query)
}

// newYork is the location of a visitor about whom nothing is known.
var newYork = geodb.Location{
	CC: "US", Latitude: 40.71427, Longitude: -74.00597, TimeZoneID: "America/New_York",
}

// visitorLocation is where the caller probably is: the place saved in the
// site's preferences cookie, else the place nearest their IP address, else
// New York.
func (s *Server) visitorLocation(r *http.Request) *geodb.Location {
	if s.DB == nil {
		return &newYork
	}
	if c, err := r.Cookie("C"); err == nil {
		prefs, _ := url.ParseQuery(c.Value)
		if loc, err := location.FromQuery(s.DB, prefs); err == nil && loc != nil {
			return loc
		}
	}
	if pt, err := s.GeoIP.LookupPoint(r.Context(), httpx.ClientIP(r)); err == nil {
		if near, err := s.DB.Nearest(pt.Latitude, pt.Longitude, 1); err == nil && len(near) > 0 {
			return near[0].Location
		}
	}
	return &newYork
}
