package handler

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
		{"j2", "text/javascript; charset=utf-8", false},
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
		if got := h.Get("Cross-Origin-Resource-Policy"); got != "cross-origin" {
			t.Errorf("%s: Cross-Origin-Resource-Policy = %q", path, got)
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
	for _, cfg := range []string{"i2", "j2"} {
		resp, _ := get(t, srv, "/shabbat?cfg="+cfg+"&geonameid=5128581&dt=2027-04-22")
		if got := resp.Header.Get("Cache-Control"); !strings.Contains(got, "max-age=604800") {
			t.Errorf("dated cfg=%s widget: Cache-Control = %q", cfg, got)
		}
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

// j2Path is path asking for cfg=j2 instead of its widget.
func j2Path(path string) string {
	return regexp.MustCompile(`cfg=(i2|i|j)\b`).ReplaceAllString(path, "cfg=j2")
}

// j2HTML pulls the HTML out of a cfg=j2 script: its second line is
// `  var html = <JSON string>;`.
func j2HTML(t *testing.T, script string) string {
	t.Helper()
	lines := strings.Split(script, "\n")
	if len(lines) < 2 || lines[0] != "(function () {" {
		t.Fatalf("not a cfg=j2 script:\n%s", script)
	}
	lit, ok := strings.CutPrefix(lines[1], "  var html = ")
	if !ok || !strings.HasSuffix(lit, ";") {
		t.Fatalf("no html literal on line 2: %q", lines[1])
	}
	var html string
	if err := json.Unmarshal([]byte(strings.TrimSuffix(lit, ";")), &html); err != nil {
		t.Fatalf("html literal: %v: %s", err, lit)
	}
	return html
}

// TestShabbatWidgetInsertGolden requires cfg=j2's HTML to be cfg=i2's for
// the same request, links' utm_medium apart, over the golden cases and a
// dateless week.
func TestShabbatWidgetInsertGolden(t *testing.T) {
	srv := testServerWithDB(t)
	f, err := os.Open("testdata/shabbat-widget/cases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cases := [][2]string{{"-", "/shabbat?cfg=i2&geonameid=5128581&M=on"}}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fields := strings.Split(sc.Text(), "\t"); len(fields) == 3 {
			cases = append(cases, [2]string{fields[1], fields[2]})
		}
	}
	for _, c := range cases {
		ref, path := c[0], c[1]
		var headers []string
		if ref != "-" {
			headers = []string{"Referer", ref}
		}
		i2 := regexp.MustCompile(`cfg=(i2|i|j)\b`).ReplaceAllString(path, "cfg=i2")
		resp, want := get(t, srv, i2, headers...)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", i2, resp.StatusCode, want)
		}
		if !strings.Contains(want, "um=js-i2") {
			t.Fatalf("%s: no um=js-i2 in\n%s", i2, want)
		}
		want = strings.ReplaceAll(want, "um=js-i2", "um=js-j2")
		resp, script := get(t, srv, j2Path(path), headers...)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", j2Path(path), resp.StatusCode, script)
		}
		if got := j2HTML(t, script); got != want {
			t.Errorf("%s: HTML differs from cfg=i2\n got:\n%s\nwant:\n%s", j2Path(path), got, want)
		}
		if strings.Contains(script, "document.write") {
			t.Errorf("%s: uses document.write", j2Path(path))
		}
	}
}

// TestShabbatWidgetInsertRuns runs a cfg=j2 script, and an error's, under
// node against a stub DOM, when node is installed: before the <script>
// without data-target, into the target with it, and nothing for an error.
func TestShabbatWidgetInsertRuns(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	srv := testServerWithDB(t)
	_, script := get(t, srv, "/shabbat?cfg=j2&geonameid=5128581&tgt=%3C/script%3E%E2%80%A8")
	_, errScript := get(t, srv, "/shabbat?cfg=j2&geonameid=999999999")
	harness := `
const fs = require('fs');
const [script, errScript] = [process.argv[2], process.argv[3]].map(f => fs.readFileSync(f, 'utf8'));
function run(src, target) {
  const out = {before: null, target: null, errors: []};
  const el = {innerHTML: null};
  global.document = {
    currentScript: {
      getAttribute: n => n === 'data-target' ? target : null,
      insertAdjacentHTML: (pos, html) => { out.before = pos + ':' + html; },
    },
    getElementById: id => id === 'times' ? el : null,
  };
  global.console = {error: m => out.errors.push(m), log: () => {}};
  new Function(src)();
  out.target = el.innerHTML;
  return out;
}
process.stdout.write(JSON.stringify({
  plain: run(script, null), targeted: run(script, 'times'),
  missing: run(script, 'nope'), error: run(errScript, null),
}));
`
	dir := t.TempDir()
	files := map[string]string{"h.js": harness, "s.js": script, "e.js": errScript}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command(node, filepath.Join(dir, "h.js"),
		filepath.Join(dir, "s.js"), filepath.Join(dir, "e.js")).Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	type result struct {
		Before, Target *string
		Errors         []string
	}
	var res map[string]result
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	html := j2HTML(t, script)
	if b := res["plain"].Before; b == nil || *b != "beforebegin:"+html || res["plain"].Target != nil {
		t.Errorf("without data-target: %+v", res["plain"])
	}
	if tg := res["targeted"].Target; tg == nil || *tg != html || res["targeted"].Before != nil {
		t.Errorf("with data-target: %+v", res["targeted"])
	}
	if b := res["missing"].Before; b == nil || *b != "beforebegin:"+html {
		t.Errorf("with a data-target that is not on the page: %+v", res["missing"])
	}
	if e := res["error"]; e.Before != nil || e.Target != nil || len(e.Errors) != 1 || !strings.HasPrefix(e.Errors[0], "Hebcal: ") {
		t.Errorf("error script: %+v", e)
	}
}

// A cfg=j2 error is still JavaScript, with the status cfg=i2 would have and
// no caching: one console.error call whose argument is a JSON string.
func TestShabbatWidgetInsertErrors(t *testing.T) {
	srv := testServerWithDB(t)
	re := regexp.MustCompile(`^console\.error\((".*")\);\n$`)
	for _, c := range []struct {
		path   string
		status int
	}{
		{"/shabbat?M=on&cfg=j2&latitude=undefined&lg=s&longitude=undefinedtzid=undefined&tgt=_top", 400},
		{"/shabbat?cfg=j2&geonameid=999999999", 404},
		{"/shabbat?cfg=j2&geonameid=5128581&lg=xx", 400},
		{"/shabbat?cfg=j2&geonameid=5128581&dt=0999-01-01", 400},
		{"/shabbat?cfg=j2&geonameid=5128581&lg=%3C/script%3E", 400},
	} {
		resp, body := get(t, srv, c.path)
		if resp.StatusCode != c.status {
			t.Errorf("%s: status %d, want %d (%s)", c.path, resp.StatusCode, c.status, body)
		}
		if got := resp.Header.Get("Content-Type"); got != "text/javascript; charset=utf-8" {
			t.Errorf("%s: Content-Type = %q", c.path, got)
		}
		m := re.FindStringSubmatch(body)
		var msg string
		if m == nil || json.Unmarshal([]byte(m[1]), &msg) != nil || !strings.HasPrefix(msg, "Hebcal: ") {
			t.Errorf("%s: not a console.error script: %q", c.path, body)
		}
		if strings.ContainsAny(body, "<>") {
			t.Errorf("%s: unescaped < or > in %q", c.path, body)
		}
		for _, h := range []string{"ETag", "Expires", "Cache-Control", "Last-Modified"} {
			if v := resp.Header.Get(h); v != "" {
				t.Errorf("%s: %s = %q on an error", c.path, h, v)
			}
		}
	}
}
