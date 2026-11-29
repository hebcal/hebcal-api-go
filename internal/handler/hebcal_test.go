package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hebcalJSON fetches a /hebcal URL and decodes its body, failing unless the
// status is want.
func hebcalJSON(t *testing.T, srv *httptest.Server, path string, want int) (map[string]any, http.Header) {
	t.Helper()
	resp, body := get(t, srv, path)
	if resp.StatusCode != want {
		t.Fatalf("%s: status = %d, want %d (%s)", path, resp.StatusCode, want, body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%s: %v: %s", path, err, body)
	}
	return out, resp.Header
}

func hebcalItems(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, _ := out["items"].([]any)
	items := make([]map[string]any, len(raw))
	for i, x := range raw {
		items[i] = x.(map[string]any)
	}
	return items
}

func TestHebcalGating(t *testing.T) {
	srv := testServerWithDB(t)
	for _, path := range []string{
		"/hebcal?v=1&year=2027",         // no cfg: the HTML page, not ours
		"/hebcal?v=1&cfg=ics&year=2027", // other formats are not ported
		"/hebcal?v=1&cfg=e2&year=2027",
	} {
		resp, body := get(t, srv, path)
		if resp.StatusCode != http.StatusNotImplemented {
			t.Errorf("%s: status = %d, want 501 (%s)", path, resp.StatusCode, body)
		}
	}
}

// Expected values below are hebcal-web's answers for the same URLs.
func TestHebcalLocationCandles(t *testing.T) {
	srv := testServerWithDB(t)
	for _, c := range []struct {
		geonameid, title, candles, date, link string
	}{
		{"281184", "Hebcal Jerusalem September 2026", "Candle lighting: 18:10",
			"2026-09-11T18:10:00+03:00", "https://hebcal.com/h/rosh-hashana-2026?i=on&us=js&um=api"},
		{"2643743", "Hebcal London September 2026", "Candle lighting: 19:06",
			"2026-09-11T19:06:00+01:00", "https://hebcal.com/h/rosh-hashana-2026?us=js&um=api"},
	} {
		out, hdr := hebcalJSON(t, srv, "/hebcal?v=1&cfg=json&maj=on&c=on&geonameid="+c.geonameid+
			"&start=2026-09-11&end=2026-09-12&leyning=off", 200)
		if out["title"] != c.title {
			t.Errorf("title = %v, want %s", out["title"], c.title)
		}
		if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "max-age=604800") {
			t.Errorf("Cache-Control = %q, want 7 days for a start/end range", cc)
		}
		items := hebcalItems(t, out)
		if len(items) != 4 {
			t.Fatalf("%s: %d items, want 4: %v", c.geonameid, len(items), items)
		}
		erev, candles := items[0], items[1]
		if erev["title"] != "Erev Rosh Hashana" || erev["link"] != c.link {
			t.Errorf("erev = %v", erev)
		}
		if _, ok := erev["leyning"]; ok {
			t.Errorf("leyning=off still carries a reading: %v", erev)
		}
		if candles["title"] != c.candles || candles["date"] != c.date ||
			candles["memo"] != "Erev Rosh Hashana" || candles["title_orig"] != "Candle lighting" {
			t.Errorf("candles = %v", candles)
		}
		if _, ok := candles["link"]; ok {
			t.Errorf("candle lighting has a link: %v", candles)
		}
	}
}

func TestHebcalOmer(t *testing.T) {
	srv := testServerWithDB(t)
	out, _ := hebcalJSON(t, srv, "/hebcal?v=1&cfg=json&o=on&start=2026-04-10&end=2026-04-10", 200)
	items := hebcalItems(t, out)
	if len(items) != 1 {
		t.Fatalf("items = %v", items)
	}
	omer, _ := items[0]["omer"].(map[string]any)
	if items[0]["title"] != "8th day of the Omer" || items[0]["link"] != "https://hebcal.com/o/5786/8?us=js&um=api" {
		t.Errorf("item = %v", items[0])
	}
	if omer["anaBekoachWord"] != "קַבֵּל" || omer["lamnatzeachWord"] != "לָדַעַת" || omer["lamnatzeachLetter"] != "ר" {
		t.Errorf("omer words = %v", omer)
	}
	sefira, _ := omer["sefira"].(map[string]any)
	if sefira["translit"] != "Chesed shebiGevurah" {
		t.Errorf("sefira = %v", sefira)
	}
}

func TestHebcalErrors(t *testing.T) {
	srv := testServerWithDB(t)
	for _, c := range []struct {
		path   string
		status int
		msg    string
	}{
		{"/hebcal?v=1&cfg=json&geonameid=999999999", 404, "Sorry, can't find geonameid: 999999999"},
		{"/hebcal?v=1&cfg=json&year=10000", 400, "Gregorian year cannot be greater than 9999: 10000"},
		{"/hebcal?v=1&cfg=json&start=2026-01-01", 400, "If one of 'start' or 'end' is specified, both are required"},
		{"/hebcal?v=1&cfg=json&year=2027&lg=e", 400, "Locale 'e' not found"},
		{"/hebcal?v=1&cfg=json&year=2027&lg=%20s", 400, "Locale ' s' not found"},
	} {
		out, hdr := hebcalJSON(t, srv, c.path, c.status)
		if out["error"] != c.msg {
			t.Errorf("%s: error = %v, want %q", c.path, out["error"], c.msg)
		}
		if _, ok := out["stack"]; ok {
			t.Errorf("%s: stack trace in the body", c.path)
		}
		if cc := hdr.Get("Cache-Control"); cc != "" {
			t.Errorf("%s: Cache-Control %q on an error", c.path, cc)
		}
	}
}

// A request for "this year" changes when the year does: short cache, and an
// ETag that includes today's date.
func TestHebcalDefaultYearCaching(t *testing.T) {
	srv := testServerWithDB(t)
	_, hdr := hebcalJSON(t, srv, "/hebcal?v=1&cfg=json&maj=on&leyning=off", 200)
	if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "max-age=32400") {
		t.Errorf("Cache-Control = %q, want 9 hours", cc)
	}
	_, hdr = hebcalJSON(t, srv, "/hebcal?v=1&cfg=json&maj=on&year=2027&leyning=off", 200)
	if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "max-age=604800") {
		t.Errorf("Cache-Control = %q, want 7 days for an explicit year", cc)
	}
}

// With no v=1 the website's form defaults apply -- and never a cookie.
func TestHebcalFormDefaultsIgnoreCookie(t *testing.T) {
	srv := testServerWithDB(t)
	path := "/hebcal?cfg=json&year=2027&month=3&leyning=off"
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	req.Header.Set("Cookie", "C=geonameid=281184&lg=h&i=on")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out["title"] != "Hebcal Diaspora March 2027" {
		t.Errorf("title = %v: the cookie must not be read", out["title"])
	}
	found := false
	for _, it := range hebcalItems(t, out) {
		if it["title"] == "Purim" { // a minor holiday: min=on by default
			found = true
		}
	}
	if !found {
		t.Error("the form defaults did not apply: no Purim")
	}
}

// mm (Hebrew-month pages) is not supported: d=on means Hebrew dates either way.
func TestHebcalIgnoresMonthMode(t *testing.T) {
	srv := testServerWithDB(t)
	const base = "/hebcal?v=1&cfg=json&d=on&start=2026-11-26&end=2026-11-28"
	a, _ := hebcalJSON(t, srv, base, 200)
	b, _ := hebcalJSON(t, srv, base+"&mm=2", 200)
	ia, ib := hebcalItems(t, a), hebcalItems(t, b)
	if len(ia) != 3 || len(ib) != 3 {
		t.Fatalf("items: %d and %d, want 3 Hebrew dates each", len(ia), len(ib))
	}
	for i := range ia {
		if ia[i]["category"] != "hebdate" || ib[i]["category"] != "hebdate" {
			t.Errorf("item %d: %v / %v", i, ia[i], ib[i])
		}
		if _, ok := ia[i]["link"]; ok {
			t.Errorf("a Hebrew date links somewhere: %v", ia[i])
		}
	}
}

func TestHebcalLeyning(t *testing.T) {
	srv, _ := testServerWithLeyning(t)
	out, _ := hebcalJSON(t, srv, "/hebcal?v=1&cfg=json&maj=on&s=on&start=2025-10-07&end=2025-10-12", 200)
	items := hebcalItems(t, out)
	if out["title"] != "Hebcal Diaspora October 2025" || len(items) == 0 {
		t.Fatalf("out = %v", out)
	}
	first := items[0]
	ley, _ := first["leyning"].(map[string]any)
	if first["title"] != "Sukkot I" || first["yomtov"] != true ||
		ley["haftarah"] != "Zechariah 14:1-21" || ley["torah"] != "Leviticus 22:26-23:44; Numbers 29:12-16" {
		t.Errorf("Sukkot I = %v", first)
	}
}

func TestHebcalJSONP(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/hebcal?v=1&cfg=json&maj=on&year=2027&leyning=off&callback=cb")
	if resp.StatusCode != 200 || !strings.HasPrefix(body, "cb(") {
		t.Errorf("status %d body %.40s", resp.StatusCode, body)
	}
}
