package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hebcal/hebcal-api-go/internal/config"
	"github.com/hebcal/hebcal-api-go/internal/httpx"
)

// leyningBody parses a /leyning body, without its "date": the time it was
// rendered.
func leyningBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("%v: %.80s", err, body)
	}
	delete(m, "date")
	delete(m, "version")
	return m
}

// TestLeyningGolden requires the JSON www.hebcal.com has always served, in any
// key order. tools/leyning-goldens.sh captures them.
func TestLeyningGolden(t *testing.T) {
	_, srv := testServer(t) // no databases and no readings-svc
	cases, err := os.ReadFile("testdata/leyning-api/cases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(cases)) {
		name, query, _ := strings.Cut(strings.TrimSpace(line), "\t")
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile("testdata/leyning-api/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			resp, body := get(t, srv, "/leyning?"+query)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d %s", resp.StatusCode, body)
			}
			if !reflect.DeepEqual(leyningBody(t, []byte(body)), leyningBody(t, want)) {
				t.Errorf("got  %s\nwant %s", body, want)
			}
		})
	}
}

func TestLeyningHeaders(t *testing.T) {
	_, srv := testServer(t)
	const path = "/leyning?cfg=json&date=2026-07-18"
	resp, body := get(t, srv, path)
	if at := strings.Index(body, `,"version":"`+config.APIVersion+`","location":`); at < 0 || at > strings.Index(body, `"range"`) {
		t.Errorf("no version before location and range: %.120s", body)
	}
	for k, want := range map[string]string{
		"Content-Type":                httpx.ContentTypeJSON,
		"Cache-Control":               httpx.CacheControl7Days,
		"Access-Control-Allow-Origin": "*",
	} {
		if got := resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	resp, body = get(t, srv, path, "If-None-Match", resp.Header.Get("ETag"))
	if resp.StatusCode != http.StatusNotModified || body != "" {
		t.Errorf("conditional request: status = %d body = %q", resp.StatusCode, body)
	}
	for method, want := range map[string]int{
		http.MethodOptions: http.StatusNoContent,
		http.MethodPost:    http.StatusMethodNotAllowed,
	} {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: status = %d, want %d", method, resp.StatusCode, want)
		}
	}
}

func TestLeyningErrors(t *testing.T) {
	_, srv := testServer(t)
	for query, want := range map[string]string{
		"date=2026-07-18":                      "Parameter cfg=json is required",
		"cfg=json":                             "Parameter 'start' is required",
		"cfg=json&start=2026-07-18":            "Parameter 'end' is required",
		"cfg=json&start=bogus":                 "Parameter 'end' is required",
		"cfg=json&date=2026-07-18&end=":        "", // an empty end= is no end=
		"cfg=json&date=2026-07-18&end=2026-08": "Parameter 'start' is required",
		"cfg=json&date=bogus":                  "Date does not match format YYYY-MM-DD: bogus",
	} {
		resp, body := get(t, srv, "/leyning?"+query)
		if want == "" {
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: status = %d", query, resp.StatusCode)
			}
			continue
		}
		var e struct{ Error string }
		json.Unmarshal([]byte(body), &e)
		if resp.StatusCode != http.StatusBadRequest || e.Error != want {
			t.Errorf("%s: status = %d body = %s", query, resp.StatusCode, body)
		}
		if resp.Header.Get("Cache-Control") != "" || resp.Header.Get("ETag") != "" {
			t.Errorf("%s: an error is cacheable", query)
		}
	}
}

// The range is at most 180 days past its start, and one that ends before it
// starts is only its first day.
func TestLeyningRange(t *testing.T) {
	_, srv := testServer(t)
	for query, want := range map[string]string{
		"start=2026-01-01&end=2030-01-01": `"range":{"start":"2026-01-01","end":"2026-06-30"}`,
		"start=2026-01-01&end=2026-06-30": `"range":{"start":"2026-01-01","end":"2026-06-30"}`,
		"start=2026-07-18&end=2026-07-01": `"range":{"start":"2026-07-18","end":"2026-07-18"}`,
		"date=2026-02-30":                 `"range":{"start":"2026-03-02","end":"2026-03-02"}`,
	} {
		if _, body := get(t, srv, "/leyning?cfg=json&"+query); !strings.Contains(body, want) {
			t.Errorf("%s: %.200s", query, body)
		}
	}
}

// A range has triennial readings only if it starts in or after Hebrew year
// 5745, and i=1 is not a way to ask for Israel.
func TestLeyningOptions(t *testing.T) {
	_, srv := testServer(t)
	for query, want := range map[string]bool{
		"start=1984-09-26&end=1984-11-30":               false,
		"start=1984-09-27&end=1984-11-30":               true,
		"start=1984-09-27&end=1984-11-30&triennial=off": false,
	} {
		_, body := get(t, srv, "/leyning?cfg=json&"+query)
		if got := strings.Contains(body, `"triYear"`); got != want {
			t.Errorf("%s: triennial = %v, want %v", query, got, want)
		}
	}
	for i, want := range map[string]string{"on": "Israel", "1": "Diaspora", "off": "Diaspora"} {
		if _, body := get(t, srv, "/leyning?cfg=json&date=2026-07-18&i="+i); !strings.Contains(body, `"location":"`+want+`"`) {
			t.Errorf("i=%s: %.120s", i, body)
		}
	}
}
