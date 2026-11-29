package handler

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings/readingstest"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// miketzMemo is the one Torah reading the stub readings-svc knows.
var miketzMemo = readings.TorahMemo{Date: "2026-12-12", Desc: "Parashat Miketz",
	Memo: "Torah: Genesis 41:1-44:17; Numbers 7:54-8:4\nHaftarah: I Kings 7:40-50 | Chanukah Day 8 (on Shabbat)"}

// rssServer serves the feeds with the test location database and a
// readings-svc that has miketzMemo, or none at all when down is set.
func rssServer(t *testing.T, down bool) *httptest.Server {
	t.Helper()
	// "today" and the feeds' Expires are New York's, as in production
	if err := model.LoadNewYork(); err != nil {
		t.Fatal(err)
	}
	app, _ := testServer(t)
	db, err := geodb.New("testdata/zips.sqlite3", "testdata/geonames.sqlite3")
	if err != nil {
		t.Fatalf("geodb.New: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	app.DB = db
	app.ICS.Readings = readingstest.Serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		rows := []readings.TorahMemo{}
		q := r.URL.Query()
		if q.Get("i") == "" && q.Get("start") <= miketzMemo.Date && miketzMemo.Date <= q.Get("end") {
			rows = append(rows, miketzMemo)
		}
		json.NewEncoder(w).Encode(rows)
	}))
	return httptest.NewServer(app.Routes())
}

type feedItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	Category    string `xml:"category"`
	PubDate     string `xml:"pubDate"`
	Lat         string `xml:"http://www.w3.org/2003/01/geo/wgs84_pos# lat"`
}

type rssDoc struct {
	Title         string     `xml:"channel>title"`
	Links         []string   `xml:"channel>link"` // and the empty atom:link
	Language      string     `xml:"channel>language"`
	LastBuildDate string     `xml:"channel>lastBuildDate"`
	Items         []feedItem `xml:"channel>item"`
	Link          string     `xml:"-"`
}

// getRSS fetches a feed that must be a 200 RSS document.
func getRSS(t *testing.T, srv *httptest.Server, path string) (*http.Response, rssDoc) {
	t.Helper()
	resp, body := get(t, srv, path)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: status = %d: %s", path, resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/rss+xml; charset=utf-8" {
		t.Errorf("%s: Content-Type = %q", path, ct)
	}
	var f rssDoc
	if err := xml.Unmarshal([]byte(body), &f); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, body)
	}
	if len(f.Links) > 0 {
		f.Link = f.Links[0]
	}
	return resp, f
}

func (f rssDoc) item(t *testing.T, title string) feedItem {
	t.Helper()
	for _, it := range f.Items {
		if strings.HasPrefix(it.Title, title) {
			return it
		}
	}
	t.Fatalf("no item %q in %+v", title, f.Items)
	return feedItem{}
}

// Expected values below are hebcal-web's for the same URLs.
func TestShabbatRSS(t *testing.T) {
	srv := rssServer(t, false)
	resp, f := getRSS(t, srv, "/shabbat?cfg=r&geonameid=5128581&M=on&lg=s&dt=2026-12-11")
	if cc := resp.Header.Get("Cache-Control"); cc != httpx.CacheControl7Days {
		t.Errorf("Cache-Control = %q", cc)
	}
	// (the test database's name for New York)
	if f.Title != "Shabbat Times for New York, USA - Hebcal" || f.Language != "en-US" ||
		f.Link != "https://www.hebcal.com/shabbat?geonameid=5128581&ue=off&td=8.5&lg=s&utm_source=shabbat1c&utm_medium=rss" {
		t.Errorf("channel = %+v", f)
	}
	candles := f.item(t, "Candle lighting")
	want := feedItem{
		Title:       "Candle lighting: 4:10pm",
		Link:        "https://www.hebcal.com/shabbat?geonameid=5128581&ue=off&td=8.5&lg=s&dt=2026-12-11&utm_source=shabbat1c&utm_medium=rss#20261211-candle-lighting",
		GUID:        "https://www.hebcal.com/shabbat?geonameid=5128581&ue=off&td=8.5&lg=s&dt=2026-12-11#20261211-candle-lighting",
		Description: "Friday, December 11, 2026",
		Category:    "candles",
		PubDate:     "Fri, 11 Dec 2026 21:10:00 GMT",
		Lat:         "40.71427",
	}
	if candles != want {
		t.Errorf("candles = %+v\nwant      %+v", candles, want)
	}
	// Chanukah's candles have no time in their title, and their own page.
	if it := f.item(t, "Chanukah: 8 Candles"); it.Title != "Chanukah: 8 Candles" ||
		it.GUID != "https://www.hebcal.com/holidays/chanukah-2026#20261211-chanukah-8-candles" ||
		it.Link != "https://hebcal.com/h/chanukah-2026?us=shabbat1c&um=rss" {
		t.Errorf("chanukah = %+v", it)
	}
	parsha := f.item(t, "Parashat Miketz")
	if !strings.HasPrefix(parsha.Description, "Mikketz (“After”) follows Joseph") ||
		!strings.HasSuffix(parsha.Description, "\n\n"+miketzMemo.Memo) ||
		parsha.PubDate != "Sat, 12 Dec 2026 00:00:00 GMT" || parsha.Lat != "" {
		t.Errorf("parsha = %+v", parsha)
	}

	// The week of 15 Kislev has the last night for Kiddush Levana.
	_, f = getRSS(t, srv, "/shabbat?cfg=r&geonameid=5128581&dt=2026-11-20")
	if it := f.item(t, "Latest Kiddush Levana"); it.Category != "zmanim" {
		t.Errorf("kiddush levana = %+v", it)
	}

	// pubDate=0, the page's own feed link: every item is dated by the build.
	_, f = getRSS(t, srv, "/shabbat?cfg=r&geonameid=5128581&lg=s&dt=2026-12-11&pubDate=0")
	for _, it := range f.Items {
		if it.PubDate != f.LastBuildDate {
			t.Errorf("pubDate=0: %s dated %s, built %s", it.Title, it.PubDate, f.LastBuildDate)
		}
	}
}

func TestShabbatRSSErrors(t *testing.T) {
	srv := rssServer(t, true)
	for path, status := range map[string]int{
		"/shabbat?cfg=r&geonameid=5128581&dt=2026-12-11": http.StatusServiceUnavailable, // readings-svc down
		"/shabbat?cfg=r&geonameid=99999999":              http.StatusNotFound,
		"/shabbat?cfg=r&geonameid=5128581&lg=xx":         http.StatusBadRequest,
	} {
		resp, body := get(t, srv, path)
		if resp.StatusCode != status {
			t.Errorf("%s: status = %d, want %d (%s)", path, resp.StatusCode, status, body)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
			t.Errorf("%s: Content-Type = %q, want plain text", path, ct)
		}
		for _, h := range []string{"Cache-Control", "ETag", "Expires"} {
			if v := resp.Header.Get(h); v != "" {
				t.Errorf("%s: %s = %q on an error", path, h, v)
			}
		}
	}
}

func TestHebcalRSS(t *testing.T) {
	srv := rssServer(t, false)
	_, f := getRSS(t, srv, "/hebcal?v=1&cfg=rss&start=2026-11-27&end=2026-11-28&c=on&geonameid=281184")
	const page = "https://www.hebcal.com/hebcal?v=1&start=2026-11-27&end=2026-11-28&c=on&geonameid=281184" +
		"&geo=geoname&b=40&i=on&maj=off&min=off&nx=off&mod=off&mf=off&ss=off"
	if f.Title != "Hebcal Jerusalem November 2026" || f.Link != page+"&utm_source=api&utm_medium=rss" {
		t.Errorf("channel = %+v", f)
	}
	if it := f.item(t, "Candle lighting"); it.Title != "Candle lighting: 15:55" ||
		it.GUID != page+"&dt=2026-11-27#20261127-candle-lighting" {
		t.Errorf("candles = %+v", it)
	}

	resp, body := get(t, srv, "/hebcal?v=1&cfg=rss&year=1000")
	if resp.StatusCode != http.StatusGone || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("year=1000: %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
}

func TestSedrotRSS(t *testing.T) {
	srv := rssServer(t, false)
	resp, f := getRSS(t, srv, "/sedrot/index-en.xml?dt=2026-12-08")
	if e := resp.Header.Get("Expires"); e != "Sun, 13 Dec 2026 05:00:00 GMT" {
		t.Errorf("Expires = %q", e)
	}
	if f.Title != "Hebcal Parashat ha-Shavua (Diaspora)" || f.Language != "en" ||
		f.Link != "https://hebcal.com/s/?us=sedrot-diaspora&um=rss" {
		t.Errorf("channel = %+v", f)
	}
	// Only the events with a reading are listed: here, the portion.
	if len(f.Items) != 1 {
		t.Fatalf("items = %+v", f.Items)
	}
	it := f.Items[0]
	if it.Title != "Parashat Miketz - 12 December 2026" ||
		it.GUID != "https://www.hebcal.com/sedrot/miketz-20261212" || // the dated page needs no anchor
		it.Link != "https://hebcal.com/s/5787/10?us=sedrot-diaspora&um=rss" ||
		it.PubDate != "Sat, 12 Dec 2026 12:00:00 GMT" ||
		!strings.HasPrefix(it.Description, "<p>Mikketz") ||
		!strings.HasSuffix(it.Description, "</p>\n<p>Torah: Genesis 41:1-44:17; Numbers 7:54-8:4</p>\n"+
			"<p>Haftarah: I Kings 7:40-50 | Chanukah Day 8 (on Shabbat)</p>") {
		t.Errorf("item = %+v", it)
	}
	// A declined month after the day.
	_, f = getRSS(t, srv, "/sedrot/index-ru.xml?dt=2026-12-08")
	if len(f.Items) != 1 || !strings.HasSuffix(f.Items[0].Title, " - 12 декабря 2026") {
		t.Errorf("ru = %+v", f.Items)
	}
	for path, status := range map[string]int{
		"/sedrot/index-xx.xml": http.StatusNotFound,
		"/sedrot/grid":         http.StatusNotFound, // the website's page
		"/sedrot/":             http.StatusNotFound,
	} {
		if resp, body := get(t, srv, path); resp.StatusCode != status {
			t.Errorf("%s: status = %d, want %d (%s)", path, resp.StatusCode, status, body)
		}
	}
}

func TestEtcRSS(t *testing.T) {
	srv := rssServer(t, false)
	resp, f := getRSS(t, srv, "/etc/hdate-en.xml?dt=2026-11-29")
	if e := resp.Header.Get("Expires"); e != "Mon, 30 Nov 2026 05:00:00 GMT" {
		t.Errorf("Expires = %q", e)
	}
	want := feedItem{
		Title:       "19th of Kislev, 5787",
		Link:        "https://www.hebcal.com/converter?hd=19&hm=Kislev&hy=5787&h2g=1&utm_medium=rss&utm_source=rss-hdate-en",
		Description: "19th of Kislev, 5787",
		PubDate:     f.LastBuildDate,
	}
	if len(f.Items) != 1 || f.Items[0] != want {
		t.Errorf("hdate = %+v", f.Items)
	}
	if _, f := getRSS(t, srv, "/etc/hdate-he.xml?dt=2026-11-29"); f.Items[0].Title != "י״ט בְּכִסְלֵו תשפ״ז" {
		t.Errorf("hdate-he = %q", f.Items[0].Title)
	}

	_, f = getRSS(t, srv, "/etc/dafyomi-en.xml?dt=2026-11-29")
	want = feedItem{
		Title:       "Arachin 12",
		Link:        "https://www.sefaria.org/Arakhin.12a?lang=bi&utm_source=hebcal.com&utm_medium=rss",
		GUID:        "https://www.hebcal.com/etc/dafyomi-en.xml?dt=2026-11-29",
		Description: "Sunday, 29 November 2026",
		PubDate:     f.LastBuildDate,
	}
	if f.Title != "Daf Yomi - Hebcal" || f.Link != "https://www.sefaria.org/daf-yomi?utm_source=hebcal.com&utm_medium=rss" ||
		len(f.Items) != 1 || f.Items[0] != want {
		t.Errorf("dafyomi = %+v", f)
	}

	// An unchanged copy is not sent again.
	resp, _ = get(t, srv, "/etc/myomi-en.xml?dt=2026-11-29")
	if r2, _ := get(t, srv, "/etc/myomi-en.xml?dt=2026-11-29", "If-None-Match", resp.Header.Get("ETag")); r2.StatusCode != http.StatusNotModified {
		t.Errorf("If-None-Match: status = %d", r2.StatusCode)
	}

	for path, status := range map[string]int{
		"/etc/dafyomi-en.xml?dt=1900-01-01": http.StatusBadRequest, // before the first cycle
		"/etc/hdate-en.xml?dt=junk":         http.StatusBadRequest,
		"/etc/hdate-xx.xml":                 http.StatusNotFound,
		"/etc/hdate-en.js":                  http.StatusNotFound, // the website's script
		"/etc/other.xml":                    http.StatusNotFound,
	} {
		if resp, body := get(t, srv, path); resp.StatusCode != status {
			t.Errorf("%s: status = %d, want %d (%s)", path, resp.StatusCode, status, body)
		}
	}
}

func TestPubDateOff(t *testing.T) {
	for q, want := range map[string]bool{
		"": false, "pubDate=1": false, "pubDate=0": true, "pubDate=": true, "pubDate=0.0": true, "pubDate=x": false,
	} {
		r := httptest.NewRequest("GET", "/shabbat?"+q, nil)
		if got := pubDateOff(r.URL.Query()); got != want {
			t.Errorf("%q: pubDateOff = %v, want %v", q, got, want)
		}
	}
}

// The /etc/ feeds may be read by a page anywhere, as on hebcal-web; the
// /sedrot/ ones carry no CORS and refuse OPTIONS.
func TestRSSCrossOrigin(t *testing.T) {
	srv := rssServer(t, false)
	for path, want := range map[string]int{
		"/etc/hdate-en.xml":                    http.StatusNoContent,
		"/etc/dafyomi-en.xml":                  http.StatusNoContent,
		"/sedrot/index.xml":                    http.StatusMethodNotAllowed,
		"/shabbat?cfg=r&geonameid=5128581":     http.StatusNoContent,
		"/hebcal?v=1&cfg=rss&year=2027&maj=on": http.StatusNoContent,
	} {
		req, _ := http.NewRequest(http.MethodOptions, srv.URL+path, nil)
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("OPTIONS %s: status = %d, want %d", path, resp.StatusCode, want)
		}
		if want == http.StatusNoContent && resp.Header.Get("Access-Control-Allow-Methods") != "GET" {
			t.Errorf("OPTIONS %s: Allow-Methods = %q", path, resp.Header.Get("Access-Control-Allow-Methods"))
		}

		resp, _ = get(t, srv, path)
		cors := resp.Header.Get("Access-Control-Allow-Origin")
		if (want == http.StatusNoContent) != (cors == "*") {
			t.Errorf("GET %s: Access-Control-Allow-Origin = %q", path, cors)
		}
	}
}
