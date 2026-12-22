package handler

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

func TestConverterPage(t *testing.T) {
	_, srv := testServer(t)
	resp, body := get(t, srv, "/converter?gd=5&gm=7&gy=2026&g2h=1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for name, want := range map[string]string{
		"Content-Type":  "text/html; charset=utf-8",
		"Cache-Control": "public, max-age=604800, s-maxage=604800",
		"Link":          hebrewFontPreload,
	} {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	m := regexp.MustCompile(`'nonce-([\w-]+)'`).FindStringSubmatch(resp.Header.Get("Content-Security-Policy"))
	if m == nil {
		t.Fatal("no nonce in the Content-Security-Policy")
	}
	for _, tag := range regexp.MustCompile(`<script[^>]*>`).FindAllString(body, -1) {
		if !strings.Contains(tag, `nonce="`+m[1]+`"`) {
			t.Errorf("script without the policy's nonce: %s", tag)
		}
	}

	etag := resp.Header.Get("ETag")
	if resp, _ := get(t, srv, "/converter?gd=5&gm=7&gy=2026&g2h=1", "If-None-Match", etag); etag == "" || resp.StatusCode != http.StatusNotModified {
		t.Errorf("If-None-Match %q: status = %d, want 304", etag, resp.StatusCode)
	}
	if resp, _ := get(t, srv, "/converter?gd=6&gm=7&gy=2026&g2h=1", "If-None-Match", etag); resp.StatusCode != http.StatusOK {
		t.Errorf("another date's ETag: status = %d, want 200", resp.StatusCode)
	}
}

// TestConverterPageSpellings covers the ways of asking for the same page.
func TestConverterPageSpellings(t *testing.T) {
	_, srv := testServer(t)
	for _, path := range []string{
		"/converter?cfg=html&gd=5&gm=7&gy=2026&g2h=1",
		"/converter?gd=5;gm=7;gy=2026;g2h=1",
		"/converter?hd=20&hm=Tamuz&hy=5786&h2g=1",
		"/converter?date=2026-07-05&g2h=1",
	} {
		resp, body := get(t, srv, path)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, "20th of Tamuz, 5786") {
			t.Errorf("%s: status = %d, or the wrong date", path, resp.StatusCode)
		}
	}
}

// TestConverterPageErrors verifies that a refused request still gets the page,
// uncached, with the error over today's date, and that the error is escaped.
func TestConverterPageErrors(t *testing.T) {
	_, srv := testServer(t)
	for _, c := range []struct{ query, want string }{
		{"gd=29&gm=2&gy=1700&g2h=1", "1700"}, // proleptic: no leap day
		{"gd=31&gm=4&gy=2024&g2h=1", ""},
		{"h2g=1&hy=0&hm=Tishrei&hd=1", ""},
		{"gd=x&gm=1&gy=2024&g2h=1", ""},
		{"start=2024-01-01&end=2024-01-09&g2h=1", "Date range conversion is only available with cfg=json"},
		{"h2g=1&hy=5784&hm=%3Cscript%3Ealert(1)%3C/script%3E&hd=1", "&lt;script&gt;"},
	} {
		resp, body := get(t, srv, "/converter?"+c.query)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", c.query, resp.StatusCode)
			continue
		}
		if resp.Header.Get("Cache-Control") != "" || resp.Header.Get("ETag") != "" {
			t.Errorf("%s: the error is cacheable", c.query)
		}
		for _, want := range []string{"alert-danger", c.want, "20th of Tamuz, 5786"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: %q is missing", c.query, want)
			}
		}
		if strings.Contains(body, "<script>alert") {
			t.Errorf("%s: request text is written unescaped", c.query)
		}
	}
	if resp, _ := get(t, srv, "/converter?cfg=bogus&gd=5&gm=7&gy=2026&g2h=1"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("cfg=bogus: status = %d, want 400", resp.StatusCode)
	}
}

// TestConverterLeapDay1700 pins the API's answer for a day that exists in the
// Julian calendar only.
func TestConverterLeapDay1700(t *testing.T) {
	_, srv := testServer(t)
	for _, cfg := range []string{"json", "xml"} {
		if resp, _ := get(t, srv, "/converter?gd=29&gm=2&gy=1700&g2h=1&cfg="+cfg); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("cfg=%s: status = %d, want 400", cfg, resp.StatusCode)
		}
	}
}

// TestConverterPageRedirect covers a request that names no date: it is sent to
// today's, which depends on the time and on where the caller is.
func TestConverterPageRedirect(t *testing.T) {
	const site = "https://www.hebcal.com/converter?"
	jerusalem := "C=geonameid=281184"
	for _, c := range []struct{ name, now, path, cookie, referer, want string }{
		// New York's sunset on 2026-07-05 is at 20:30, 00:30 UTC
		{"before sunset", "2026-07-06T00:00:00Z", "/converter", "", "", "gd=5&gm=7&gy=2026&g2h=1"},
		{"after sunset", "2026-07-06T01:00:00Z", "/converter", "", "", "gd=5&gm=7&gy=2026&gs=on&g2h=1"},
		{"after midnight", "2026-07-06T04:30:00Z", "/converter", "", "", "gd=6&gm=7&gy=2026&g2h=1"},
		// Jerusalem's is at 19:47, 16:47 UTC
		{"Israel before sunset", "2026-07-05T16:00:00Z", "/converter", jerusalem, "", "gd=5&gm=7&gy=2026&i=on&g2h=1"},
		{"Israel after sunset", "2026-07-05T17:00:00Z", "/converter", jerusalem, "", "gd=5&gm=7&gy=2026&gs=on&i=on&g2h=1"},
		{"a parameter ignores the cookie", "2026-07-05T17:00:00Z", "/converter?lg=he", jerusalem, "", "gd=5&gm=7&gy=2026&g2h=1&lg=he"},
		{"referrer", "2026-07-05T17:00:00Z", "/converter", "", "https://www.example.org/x", "gd=5&gm=7&gy=2026&g2h=1&utm_source=example.org"},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, _ := testServer(t)
			db, err := geodb.New("testdata/zips.sqlite3", "testdata/geonames.sqlite3")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			app.DB = db
			now, err := time.Parse(time.RFC3339, c.now)
			if err != nil {
				t.Fatal(err)
			}
			app.Clock = func() time.Time { return now }
			srv := httptest.NewServer(app.Routes())
			defer srv.Close()
			resp, _ := get(t, srv, c.path, "Cookie", c.cookie, "Referer", c.referer)
			if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != site+c.want {
				t.Errorf("%d %s\nwant 302 %s", resp.StatusCode, resp.Header.Get("Location"), site+c.want)
			}
			if got := resp.Header.Get("Cache-Control"); got != "private, max-age=1200" {
				t.Errorf("Cache-Control = %q", got)
			}
		})
	}
}
