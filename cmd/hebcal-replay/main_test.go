package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The log is written in finish order; a replay must send in start order, and
// a request that finished late (a slow one) must still go out before the
// quick ones that started after it.
func TestReadLogsReordersByStart(t *testing.T) {
	lines := []string{
		`{"time":1000,"duration":5,"method":"GET","url":"/a"}`,   // starts 995
		`{"time":1100,"duration":300,"method":"GET","url":"/b"}`, // starts 800
		`{"level":30,"time":1150,"msg":"starting up"}`,           // no url
		`not json`,
		`{"time":1200,"duration":1,"method":"POST","url":"/mcp"}`, // POST without a body
		`{"time":1300,"duration":2,"method":"GET","url":"/ping"}`,
		`{"time":1400,"duration":0,"method":"GET","url":"/c"}`, // starts 1400
	}
	name := filepath.Join(t.TempDir(), "api.log")
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := func(e *entry) bool {
		return e.URL != "" && e.URL != "/ping" && (e.Method != "POST" || len(e.PostBody) > 0)
	}
	out := make(chan *entry, 10)
	var st readStats
	if err := readLogs([]string{name}, time.Second, keep, out, &st); err != nil {
		t.Fatal(err)
	}
	close(out)
	var got []string
	for e := range out {
		got = append(got, e.URL)
	}
	if strings.Join(got, " ") != "/b /a /c" {
		t.Errorf("order = %v, want [/b /a /c]", got)
	}
	if st.lines != 7 || st.bad != 1 || st.filtered != 3 {
		t.Errorf("stats = %+v, want 7 lines, 1 bad, 3 filtered", st)
	}
}

func TestGroup(t *testing.T) {
	for u, want := range map[string]string{
		"/v4/CAEQ/hebcal_2035_ny.csv":     "csv",
		"/v4/CAEQ/hebcal.ics?subscribe=1": "ics",
		"/hebcal?cfg=json&v=1":            "hebcal",
		"/converter?cfg=json":             "converter",
		"/shabbat/fridge.cgi?zip=1":       "shabbat",
		"/":                               "/",
	} {
		if got := group(u); got != want {
			t.Errorf("group(%q) = %q, want %q", u, got, want)
		}
	}
}

// A JSON body is logged as itself, anything else as a JSON string.
func TestPostBody(t *testing.T) {
	if got := string(postBody(json.RawMessage(`{"jsonrpc":"2.0","id":1}`))); got != `{"jsonrpc":"2.0","id":1}` {
		t.Errorf("JSON body = %s", got)
	}
	if got := string(postBody(json.RawMessage(`"a=1&b=2"`))); got != "a=1&b=2" {
		t.Errorf("string body = %s", got)
	}
}
