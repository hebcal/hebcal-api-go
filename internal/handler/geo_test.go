package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// The expected bodies below were captured from the reference /geo route using
// the same testdata databases, so they double as a byte-for-byte parity check.

func TestGeoGeoname(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?geonameid=281184")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != httpx.ContentTypeJSON {
		t.Errorf("Content-Type = %q, want %q", ct, httpx.ContentTypeJSON)
	}
	want := `{"latitude":31.76904,"longitude":35.21633,"locationName":"Jerusalem, Israel","timeZoneId":"Asia/Jerusalem","elevation":786,"il":true,"cc":"IL","geoid":281184,"admin1":"Jerusalem District","geo":"geoname","population":801000,"asciiname":"Jerusalem","geonameid":281184}`
	if body != want {
		t.Errorf("body mismatch\n got: %s\nwant: %s", body, want)
	}
}

func TestGeoGeonameUSA(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?geonameid=5128581")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	want := `{"latitude":40.71427,"longitude":-74.00597,"locationName":"New York, USA","timeZoneId":"America/New_York","elevation":57,"il":false,"cc":"US","geoid":5128581,"admin1":"New York","geo":"geoname","population":8175133,"asciiname":"New York","geonameid":5128581}`
	if body != want {
		t.Errorf("body mismatch\n got: %s\nwant: %s", body, want)
	}
}

func TestGeoZip(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?zip=90210")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	// geoid is the ZIP string (not a number), and "state" is emitted last.
	want := `{"latitude":34.103131,"longitude":-118.416253,"locationName":"Beverly Hills, CA 90210","timeZoneId":"America/Los_Angeles","elevation":719,"il":false,"cc":"US","geoid":"90210","admin1":"CA","stateName":"California","geo":"zip","zip":"90210","population":21134,"state":"CA"}`
	if body != want {
		t.Errorf("body mismatch\n got: %s\nwant: %s", body, want)
	}
}

func TestGeoLegacyCity(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?city=IL-Jerusalem")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	// A legacy city resolves through the GeoNames id, so it matches geonameid=281184.
	want := `{"latitude":31.76904,"longitude":35.21633,"locationName":"Jerusalem, Israel","timeZoneId":"Asia/Jerusalem","elevation":786,"il":true,"cc":"IL","geoid":281184,"admin1":"Jerusalem District","geo":"geoname","population":801000,"asciiname":"Jerusalem","geonameid":281184}`
	if body != want {
		t.Errorf("body mismatch\n got: %s\nwant: %s", body, want)
	}
}

// Parameters unrelated to the location, like the M=on and cfg=json real
// clients send, do not get in the way.
func TestGeoZipIgnoresOtherParams(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?cfg=json&zip=90210&M=on")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.HasPrefix(body, `{"latitude":34.103131,`) {
		t.Errorf("body = %s", body)
	}
}

// A request that names no place answers 400, including the q= searches that
// belong to /complete.
func TestGeoNoLocation(t *testing.T) {
	srv := testServerWithDB(t)
	for _, path := range []string{
		"/geo",
		"/geo?cfg=json",
		"/geo?M=on",
		"/geo?q=Or%20Akiva&cfg=json",
		"/geo?cfg=json&q=Monsey%2C%20NY&geonames=1",
		"/geo?latitude=31.5",
		"/geo?longitude=34.9",
		"/geo?ladeg=31&lamin=30&ladir=N&lodeg=34&lomin=54&lodir=E&tzid=Asia/Jerusalem",
	} {
		resp, body := get(t, srv, path)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400; body=%s", path, resp.StatusCode, body)
			continue
		}
		if ct := resp.Header.Get("Content-Type"); ct != httpx.ContentTypeJSON {
			t.Errorf("%s: Content-Type = %q", path, ct)
		}
		wantComplete := strings.Contains(path, "q=")
		if got := strings.Contains(body, "/complete"); got != wantComplete {
			t.Errorf("%s: body mentions /complete = %v: %s", path, got, body)
		}
	}
}

func TestGeoNearest(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?latitude=31.77&longitude=35.21")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != httpx.ContentTypeJSON {
		t.Errorf("Content-Type = %q, want %q", ct, httpx.ContentTypeJSON)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	if len(got) != 3 {
		t.Fatalf("%d places, want 3: %s", len(got), body)
	}
	// The first is the /geo?geonameid=281184 object plus its distance.
	want := `[{"latitude":31.76904,"longitude":35.21633,"locationName":"Jerusalem, Israel","timeZoneId":"Asia/Jerusalem","elevation":786,"il":true,"cc":"IL","geoid":281184,"admin1":"Jerusalem District","geo":"geoname","population":801000,"asciiname":"Jerusalem","geonameid":281184,"distanceKm":0.61},`
	if !strings.HasPrefix(body, want) {
		t.Errorf("body mismatch\n got: %s\nwant prefix: %s", body, want)
	}
	prev := 0.0
	for i, p := range got {
		d := p["distanceKm"].(float64)
		if d < prev {
			t.Errorf("place %d at %v km after one at %v km", i, d, prev)
		}
		prev = d
		if p["population"].(float64) < 1000 {
			t.Errorf("place %d: population %v", i, p["population"])
		}
	}
}

func TestGeoNearestN(t *testing.T) {
	srv := testServerWithDB(t)
	for _, tc := range []struct {
		n    string
		want int
	}{{"1", 1}, {"3", 3}, {"10", 10}} {
		resp, body := get(t, srv, "/geo?latitude=25.817&longitude=-80.13&n="+tc.n)
		if resp.StatusCode != 200 {
			t.Fatalf("n=%s: status = %d body=%s", tc.n, resp.StatusCode, body)
		}
		var got []map[string]any
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("n=%s: %v: %s", tc.n, err, body)
		}
		if len(got) != tc.want {
			t.Errorf("n=%s: %d places, want %d", tc.n, len(got), tc.want)
		}
		if got[0]["geonameid"].(float64) != 4164138 {
			t.Errorf("n=%s: nearest to Miami Beach is %v, want Miami", tc.n, got[0]["locationName"])
		}
	}
	for _, n := range []string{"0", "11", "-1", "abc", "3abc"} {
		resp, body := get(t, srv, "/geo?latitude=25.817&longitude=-80.13&n="+n)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("n=%s: status = %d, want 400; body=%s", n, resp.StatusCode, body)
		}
	}
}

func TestGeoNearestBadCoordinates(t *testing.T) {
	srv := testServerWithDB(t)
	for _, path := range []string{
		"/geo?latitude=91&longitude=0",
		"/geo?latitude=0&longitude=-181",
		"/geo?latitude=abc&longitude=0",
		"/geo?latitude=37.5&longitude=+-122.3", // leading whitespace
	} {
		resp, body := get(t, srv, path)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400; body=%s", path, resp.StatusCode, body)
		}
	}
	// Trailing whitespace on a value (URL-encoded as "+" or "%20") is tolerated.
	resp, body := get(t, srv, "/geo?latitude=37.5&longitude=-122.3+")
	if resp.StatusCode != 200 {
		t.Errorf("trailing whitespace: status = %d body=%s", resp.StatusCode, body)
	}
}

// A named place wins over coordinates in the same request.
func TestGeoNamedBeatsCoordinates(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?geonameid=281184&latitude=25.817&longitude=-80.13")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.HasPrefix(body, `{"latitude":31.76904,`) {
		t.Errorf("body = %s", body)
	}
}

func TestGeoUnknownGeoname(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?geonameid=999999999")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"error"`) {
		t.Errorf("expected JSON error, got %s", body)
	}
}

func TestGeoInvalidZip(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?zip=abc")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", resp.StatusCode, body)
	}
}

func TestGeoUnknownZip(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?zip=00000")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", resp.StatusCode, body)
	}
}

func TestGeoRejectsPost(t *testing.T) {
	srv := testServerWithDB(t)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/geo?geonameid=281184", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
	if allow := resp.Header.Get("Allow"); allow != "GET, HEAD" {
		t.Errorf("Allow = %q, want %q", allow, "GET, HEAD")
	}
}

func TestGeoOptions(t *testing.T) {
	srv := testServerWithDB(t)
	req, err := http.NewRequest(http.MethodOptions, srv.URL+"/geo", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if origin := resp.Header.Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want *", origin)
	}
	if m := resp.Header.Get("Access-Control-Allow-Methods"); m != "GET" {
		t.Errorf("Access-Control-Allow-Methods = %q, want GET", m)
	}
}

func TestGeoDBUnavailable(t *testing.T) {
	// No app.DB set: /geo should report 503.
	_, srv := testServer(t)
	resp, body := get(t, srv, "/geo?geonameid=281184")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", resp.StatusCode, body)
	}
}

func TestGeoUnknownLegacyCity(t *testing.T) {
	srv := testServerWithDB(t)
	resp, body := get(t, srv, "/geo?city=Pardes%20Hanna")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", resp.StatusCode, body)
	}
}

// A geonames database built before geoname_rtree existed still answers the
// named forms; the coordinate form is a 503 with Retry-After.
func TestGeoNearestWithoutIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "geonames.sqlite3")
	src, err := os.ReadFile("testdata/geonames.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Exec("DROP TABLE geoname_rtree"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	app, _ := testServer(t)
	db, err := geodb.New("testdata/zips.sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	app.DB = db
	srv := httptest.NewServer(app.Routes())
	t.Cleanup(srv.Close)

	if resp, body := get(t, srv, "/geo?geonameid=281184"); resp.StatusCode != 200 {
		t.Errorf("geonameid: status = %d body=%s", resp.StatusCode, body)
	}
	resp, body := get(t, srv, "/geo?latitude=31.77&longitude=35.21")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", resp.StatusCode, body)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
}

func TestGeoCacheHeadersAndETag(t *testing.T) {
	srv := testServerWithDB(t)
	for _, path := range []string{"/geo?geonameid=281184", "/geo?latitude=31.77&longitude=35.21"} {
		resp, _ := get(t, srv, path)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: status = %d", path, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=259200" {
			t.Errorf("%s: Cache-Control = %q", path, cc)
		}
		etag := resp.Header.Get("ETag")
		if !strings.HasPrefix(etag, `W/"`) {
			t.Fatalf("%s: ETag = %q", path, etag)
		}
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Header.Set("If-None-Match", etag)
		r2, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r2.Body.Close()
		if r2.StatusCode != http.StatusNotModified {
			t.Errorf("%s: conditional status = %d, want 304", path, r2.StatusCode)
		}
	}
}

func TestGeoErrorsNotCached(t *testing.T) {
	srv := testServerWithDB(t)
	resp, _ := get(t, srv, "/geo?geonameid=999999999")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if h := resp.Header.Get("Cache-Control"); strings.Contains(h, "max-age=259200") {
		t.Errorf("404 Cache-Control = %q", h)
	}
	if resp.Header.Get("ETag") != "" {
		t.Errorf("404 carries an ETag")
	}
}
