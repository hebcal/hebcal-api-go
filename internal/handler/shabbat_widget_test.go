package handler

import (
	"bufio"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestShabbatWidgetGolden requires each widget to equal what hebcal-web served
// for the same request (tools/shabbat-widget-goldens.sh). html/template writes
// "+" in an attribute as "&#43;", which the browser reads as the same
// character, so that one spelling is normalized; nothing else is.
func TestShabbatWidgetGolden(t *testing.T) {
	srv := testServerWithDB(t)
	dir := "testdata/shabbat-widget"
	f, err := os.Open(filepath.Join(dir, "cases.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "\t")
		if len(fields) != 3 {
			continue
		}
		name, ref, path := fields[0], fields[1], fields[2]
		ext := ".html"
		if strings.Contains(path, "cfg=j") {
			ext = ".js"
		}
		want, err := os.ReadFile(filepath.Join(dir, name+ext))
		if err != nil {
			t.Fatal(err)
		}
		var headers []string
		if ref != "-" {
			headers = []string{"Referer", ref}
		}
		resp, body := get(t, srv, path, headers...)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d: %s", name, resp.StatusCode, body)
			continue
		}
		got := strings.ReplaceAll(body, "&#43;", "+")
		if got != string(want) {
			t.Errorf("%s: body differs from %s%s\n got:\n%s\nwant:\n%s", name, name, ext, got, want)
		}
		n++
	}
	if n == 0 {
		t.Fatal("no golden cases")
	}
}

func TestShabbatWidgetHeaders(t *testing.T) {
	srv := testServerWithDB(t)
	for _, c := range []struct {
		cfg, contentType string
		csp              bool
	}{
		{"i", "text/html; charset=utf-8", true},
		{"i2", "text/html; charset=utf-8", false},
		{"j", "text/javascript; charset=utf-8", false},
	} {
		path := "/shabbat?cfg=" + c.cfg + "&geonameid=5128581"
		resp, body := get(t, srv, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, resp.StatusCode, body)
		}
		h := resp.Header
		if got := h.Get("Content-Type"); got != c.contentType {
			t.Errorf("%s: Content-Type = %q, want %q", path, got, c.contentType)
		}
		if got := h.Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("%s: Access-Control-Allow-Origin = %q", path, got)
		}
		if (h.Get("Content-Security-Policy") != "") != c.csp {
			t.Errorf("%s: Content-Security-Policy = %q", path, h.Get("Content-Security-Policy"))
		}
		// A dateless week expires with its Shabbat, and revalidates.
		if h.Get("Expires") == "" || h.Get("ETag") == "" {
			t.Errorf("%s: Expires %q, ETag %q", path, h.Get("Expires"), h.Get("ETag"))
		}
		resp, _ = get(t, srv, path, "If-None-Match", h.Get("ETag"))
		if resp.StatusCode != http.StatusNotModified {
			t.Errorf("%s: conditional GET status %d, want 304", path, resp.StatusCode)
		}
	}
	resp, _ := get(t, srv, "/shabbat?cfg=i2&geonameid=5128581&dt=2027-04-22")
	if got := resp.Header.Get("Cache-Control"); !strings.Contains(got, "max-age=604800") {
		t.Errorf("dated widget: Cache-Control = %q", got)
	}
}

// Errors are plain text and uncached, whatever the widget.
func TestShabbatWidgetErrors(t *testing.T) {
	srv := testServerWithDB(t)
	for _, c := range []struct {
		path   string
		status int
	}{
		{"/shabbat?M=on&cfg=i2&latitude=undefined&lg=s&longitude=undefinedtzid=undefined&tgt=_top", 400},
		{"/shabbat?cfg=j&geonameid=999999999", 404},
		{"/shabbat?cfg=i&geonameid=5128581&lg=xx", 400},
	} {
		resp, body := get(t, srv, c.path)
		if resp.StatusCode != c.status {
			t.Errorf("%s: status %d, want %d (%s)", c.path, resp.StatusCode, c.status, body)
		}
		if got := resp.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q", c.path, got)
		}
		for _, h := range []string{"ETag", "Expires", "Cache-Control", "Content-Security-Policy"} {
			if v := resp.Header.Get(h); v != "" {
				t.Errorf("%s: %s = %q on an error", c.path, h, v)
			}
		}
	}
}

// tgt is any string at all: it is escaped as an attribute, and a cfg=j
// script escapes it again as a JavaScript string.
func TestShabbatWidgetTarget(t *testing.T) {
	srv := testServerWithDB(t)
	_, body := get(t, srv, `/shabbat?cfg=i2&geonameid=5128581&tgt=%22%3E%3Cscript%3E`)
	if strings.Contains(body, "<script>") || !strings.Contains(body, `target="&#34;&gt;&lt;script&gt;"`) {
		t.Errorf("tgt not escaped:\n%s", body)
	}
	_, body = get(t, srv, `/shabbat?cfg=j&geonameid=5128581&tgt=a%5Cb`)
	if !strings.Contains(body, `target=\"a\\b\"`) {
		t.Errorf("tgt not escaped for JavaScript:\n%s", body)
	}
	_, body = get(t, srv, `/shabbat?cfg=i2&geonameid=5128581&tgt=`)
	if !strings.Contains(body, `target=""`) {
		t.Errorf("empty tgt not kept:\n%s", body)
	}
	_, body = get(t, srv, `/shabbat?cfg=i2&geonameid=5128581`)
	if !strings.Contains(body, `target="_top"`) {
		t.Errorf("default tgt is not _top:\n%s", body)
	}
}
