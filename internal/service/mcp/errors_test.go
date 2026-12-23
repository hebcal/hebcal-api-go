package mcp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/hebcal/hebcal-api-go/internal/reqlog"
)

// callTool posts one tools/call through the real HTTP handler and returns the
// response body and the error recorded for the access log.
func callTool(t *testing.T, name, args string) (string, error) {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	ctx, calls := reqlog.NewContext(r.Context())
	w := httptest.NewRecorder()
	Handler(nil).ServeHTTP(w, r.WithContext(ctx))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: status = %d, want 200", name, w.Code)
	}
	b, _ := io.ReadAll(w.Body)
	return string(b), calls.Err()
}

// A failure inside an HTTP 200 is recorded for the access log and counted;
// a success and an errorCard are not.
func TestRecordErrors(t *testing.T) {
	for _, tc := range []struct {
		tool, args, label, want string
	}{
		{"shabbat-times", `{"latitude":32.08}`, "shabbat-times", "missing properties"},
		{"shabbat-times", `{"latitude":32.08,"longitude":34.78}`, "shabbat-times", ""},
		{"jewish-holidays-year", `{"year":"2026"}`, "jewish-holidays-year", `want "integer"`},
		{"zmanim", `{"latitude":31.7,"longitude":35.2,"startDate":"2026-12-25"}`, "zmanim", "unexpected additional properties"},
		{"no-such-tool", `{}`, unknownTool, "unknown tool"},
		{"daf-yomi", `{"date":"2026-12-23"}`, "daf-yomi", ""},
		{"daf-yomi", `{"date":"garbage"}`, "daf-yomi", ""},
	} {
		before := testutil.ToFloat64(toolErrorsTotal.WithLabelValues(tc.label))
		_, err := callTool(t, tc.tool, tc.args)
		counted := testutil.ToFloat64(toolErrorsTotal.WithLabelValues(tc.label)) - before
		if tc.want == "" {
			if err != nil || counted != 0 {
				t.Errorf("%s %s: recorded %v, counted %v; want neither", tc.tool, tc.args, err, counted)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: recorded %v, want %q", tc.tool, tc.args, err, tc.want)
		}
		if counted != 1 {
			t.Errorf("%s %s: counted %v, want 1", tc.tool, tc.args, counted)
		}
	}
}

// registeredTools must list exactly the registered tools, or a tool's errors would
// be counted as unknown.
func TestRegisteredTools(t *testing.T) {
	ctx := context.Background()
	ct, st := mcpsdk.NewInMemoryTransports()
	ss, err := NewServer(nil).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	list, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tool := range list.Tools {
		got = append(got, tool.Name)
	}
	want := slices.Clone(registeredTools)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("registered tools %v, registeredTools %v", got, want)
	}
}

// il and afterSunset may be omitted and mean false; an omitted afterSunset
// is stated in the result, an explicit one is not.
func TestOptionalBooleans(t *testing.T) {
	omitted, err := callTool(t, "torah-portion", `{"date":"2026-12-23"}`)
	if err != nil {
		t.Fatalf("torah-portion without il: %v", err)
	}
	explicit, _ := callTool(t, "torah-portion", `{"date":"2026-12-23","il":false}`)
	if omitted != explicit {
		t.Errorf("omitted il = %s\nwant the il=false answer %s", omitted, explicit)
	}

	for args, wantNote := range map[string]bool{
		`{"date":"2020-01-01"}`:                     true,
		`{"date":"2020-01-01","afterSunset":false}`: false,
		`{"date":"2020-01-01","afterSunset":true}`:  false,
	} {
		got, err := callTool(t, "yahrzeit", args)
		if err != nil {
			t.Errorf("yahrzeit %s: %v", args, err)
		}
		if !strings.Contains(got, "| Anniversary number |") || strings.Contains(got, beforeSunsetNote) != wantNote {
			t.Errorf("yahrzeit %s: note present = %v, want %v\n%s", args, !wantNote, wantNote, got)
		}
	}
}
