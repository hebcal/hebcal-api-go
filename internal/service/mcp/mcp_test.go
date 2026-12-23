package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	_ "time/tzdata"

	"github.com/hebcal/hebcal-go/event"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings/readingstest"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	zmansvc "github.com/hebcal/hebcal-api-go/internal/service/zmanim"
)

// tt binds *testing.T so its text method can take a tool handler's three
// return values directly: text(tl.someTool(...)).
type tt struct{ t *testing.T }

// text extracts the single text block a hebcal tool returns, failing the test
// on an error or any other shape. The middle (structured-output) value is
// always nil for these text-only tools.
func (x tt) text(res *mcpsdk.CallToolResult, _ any, err error) string {
	x.t.Helper()
	if err != nil {
		x.t.Fatalf("handler returned error: %v", err)
	}
	if len(res.Content) == 0 {
		x.t.Fatal("result has no content")
	}
	tc, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		x.t.Fatalf("content[0] is %T, want *TextContent", res.Content[0])
	}
	return tc.Text
}

func TestConvertGregorianToHebrew(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.convertGregorianToHebrew(context.Background(), nil,
		convertGregorianToHebrewArgs{Date: "2024-01-01"}))
	for _, want := range []string{
		"Hebrew year: 5784",
		"Hebrew month: Tevet",
		"Day of Hebrew month: 20",
		"Date in Hebrew letters: ",
		"Is leap year: true",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\ngot:\n%s", want, got)
		}
	}
}

// Gregorian dates are proleptic, before 1752 as after, and a date Britain's
// calendar skipped in September 1752 converts rather than panics.
func TestConvertProlepticGregorian(t *testing.T) {
	tl := &tools{}
	for date, want := range map[string]string{
		"1700-01-01": "Day of Hebrew month: 10",
		"1752-09-05": "Day of Hebrew month: 26",
	} {
		got := tt{t}.text(tl.convertGregorianToHebrew(context.Background(), nil,
			convertGregorianToHebrewArgs{Date: date}))
		if !strings.Contains(got, want) {
			t.Errorf("%s: output missing %q\ngot:\n%s", date, want, got)
		}
	}
	got := tt{t}.text(tl.convertHebrewToGregorian(context.Background(), nil,
		convertHebrewToGregorianArgs{Day: 10, Month: "Tevet", Year: 5460}))
	if got != "1700-01-01" {
		t.Errorf("10 Tevet 5460 = %q, want 1700-01-01", got)
	}
	holidays := tt{t}.text(tl.jewishHolidaysYear(context.Background(), nil,
		jewishHolidaysYearArgs{Year: 1700}))
	if !strings.Contains(holidays, "| 1700-09-14 | 1 Tishrei 5461 |") {
		t.Errorf("Rosh Hashana 5461 should be 1700-09-14:\n%s", holidays)
	}
}

func TestConvertGregorianToHebrewBadDate(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.convertGregorianToHebrew(context.Background(), nil,
		convertGregorianToHebrewArgs{Date: "2024/01/01"}))
	if !strings.Contains(got, "Error parsing date") {
		t.Errorf("want parse error, got %q", got)
	}
}

func TestConvertHebrewToGregorian(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.convertHebrewToGregorian(context.Background(), nil,
		convertHebrewToGregorianArgs{Day: 15, Month: "Shevat", Year: 5784}))
	if got != "2024-01-25" {
		t.Errorf("got %q, want 2024-01-25", got)
	}
}

func TestConvertHebrewToGregorianBadMonth(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.convertHebrewToGregorian(context.Background(), nil,
		convertHebrewToGregorianArgs{Day: 15, Month: "XYZ123", Year: 5784}))
	if !strings.Contains(got, "Cannot interpret") {
		t.Errorf("want interpret error, got %q", got)
	}
}

// TestConvertHebrewToGregorianBadDay pins the fix for a remotely-triggerable
// crash: an out-of-range day (30 in a 29-day month) reached hdate.New, which
// panics, and because the MCP SDK runs each tool in its own goroutine the panic
// took the whole process down rather than being recovered by net/http.
func TestConvertHebrewToGregorianBadDay(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.convertHebrewToGregorian(context.Background(), nil,
		convertHebrewToGregorianArgs{Day: 30, Month: "Kislev", Year: 5784}))
	if !strings.Contains(got, "Invalid Hebrew day") {
		t.Errorf("want day range error, got %q", got)
	}
}

// TestGuardRecoversPanic checks the backstop: even if a tool panics, the server
// returns an error card instead of crashing.
func TestGuardRecoversPanic(t *testing.T) {
	h := guard("boom", func(context.Context, *mcpsdk.CallToolRequest, struct{}) (*mcpsdk.CallToolResult, any, error) {
		panic("boom")
	})
	got := tt{t}.text(h(context.Background(), nil, struct{}{}))
	if !strings.Contains(got, "Internal error computing boom") {
		t.Errorf("want recovered error card, got %q", got)
	}
}

func TestYahrzeit(t *testing.T) {
	tl := &tools{}
	// Says afterSunset outright, so the result is the table alone.
	req := &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{
		Arguments: json.RawMessage(`{"date":"","afterSunset":false}`),
	}}
	got := tt{t}.text(tl.yahrzeit(context.Background(), req,
		yahrzeitArgs{Date: "2020-03-15", AfterSunset: false}))
	rows := strings.Split(got, "\n")
	if len(rows) < 3 {
		t.Fatalf("want header plus data rows, got:\n%s", got)
	}
	if !strings.Contains(rows[0], "Anniversary number") {
		t.Errorf("missing table header: %q", rows[0])
	}
	if !strings.Contains(rows[1], "----") {
		t.Errorf("missing table separator: %q", rows[1])
	}
	// Every data row has the five-column markdown shape.
	for _, r := range rows[2:] {
		if strings.Count(r, "|") != 6 {
			t.Errorf("row is not 5 columns: %q", r)
		}
	}
}

func TestTorahPortion(t *testing.T) {
	// A fake sidecar supplies the reading name and summary.
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":{"en":"Shemot"},"summary":"Exodus 1:1-6:1"}`))
	})
	tl := &tools{rd: readingstest.Serve(t, h)}
	got := tt{t}.text(tl.torahPortion(context.Background(), nil,
		torahPortionArgs{Date: "2024-01-06", IL: false}))
	for _, want := range []string{
		"Torah portion: Parashat Shemot",
		"Name in Hebrew: ",
		"Reading: Exodus 1:1-6:1",
		"Date read: 2024-01-06",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\ngot:\n%s", want, got)
		}
	}
}

// TestTorahPortionChag uses the holiday reading the sidecar returns when a chag
// displaces the parsha: the name ("Pesach Shabbat Chol ha-Moed"), that name in
// Hebrew, and the merged verse summary. The tool shows the Hebrew name and
// reading whenever the sidecar supplies them.
func TestTorahPortionChag(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":{"en":"Pesach Shabbat Chol ha-Moed","he":"פֶּסַח שַׁבָּת חוֹל הַמּוֹעֵד"},"summary":"Exodus 33:12-34:26; Numbers 28:19-25; Song of Songs 1:1-8:14"}`))
	})
	tl := &tools{rd: readingstest.Serve(t, h)}
	got := tt{t}.text(tl.torahPortion(context.Background(), nil,
		torahPortionArgs{Date: "2024-04-27", IL: false}))
	for _, want := range []string{
		"Torah portion: Pesach Shabbat Chol ha-Moed",
		"Name in Hebrew: פֶּסַח שַׁבָּת חוֹל הַמּוֹעֵד",
		"Reading: Exodus 33:12-34:26; Numbers 28:19-25; Song of Songs 1:1-8:14",
		"Date read: 2024-04-27",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\ngot:\n%s", want, got)
		}
	}
}

// TestTorahPortionChagNameOnly drops the Hebrew name and Reading lines when the
// sidecar returns a bare name (no he, no summary), rather than printing empties.
func TestTorahPortionChagNameOnly(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"name":{"en":"Pesach Shabbat Chol ha-Moed"}}`))
	})
	tl := &tools{rd: readingstest.Serve(t, h)}
	got := tt{t}.text(tl.torahPortion(context.Background(), nil,
		torahPortionArgs{Date: "2024-04-27", IL: false}))
	if !strings.Contains(got, "Torah portion: Pesach Shabbat Chol ha-Moed") {
		t.Errorf("chag portion should use the sidecar's name:\n%s", got)
	}
	if strings.Contains(got, "Name in Hebrew:") || strings.Contains(got, "Reading:") {
		t.Errorf("no Hebrew name or summary from the sidecar -> those lines omitted:\n%s", got)
	}
}

// TestTorahPortionChagNoSidecar falls back to sedra's name for the holiday
// reading when no sidecar is wired.
func TestTorahPortionChagNoSidecar(t *testing.T) {
	tl := &tools{rd: nil}
	got := tt{t}.text(tl.torahPortion(context.Background(), nil,
		torahPortionArgs{Date: "2024-04-27", IL: false}))
	if !strings.Contains(got, "Torah portion: Pesach Shabbat Chol ha-Moed\n") {
		t.Errorf("expected sedra's chag reading name:\n%s", got)
	}
	if !strings.Contains(got, "Date read: 2024-04-27") {
		t.Errorf("missing date read:\n%s", got)
	}
}

// TestTorahPortionNoSidecar omits the Reading line rather than failing when no
// readings client is wired.
func TestTorahPortionNoSidecar(t *testing.T) {
	tl := &tools{rd: nil}
	got := tt{t}.text(tl.torahPortion(context.Background(), nil,
		torahPortionArgs{Date: "2024-01-06", IL: false}))
	if strings.Contains(got, "Reading:") {
		t.Errorf("expected no Reading line without a sidecar, got:\n%s", got)
	}
	if !strings.Contains(got, "Torah portion: Parashat Shemot") {
		t.Errorf("output missing the portion line:\n%s", got)
	}
}

func TestJewishHolidaysYear(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.jewishHolidaysYear(context.Background(), nil,
		jewishHolidaysYearArgs{Year: 2024}))
	for _, want := range []string{"Gregorian date", "Hebrew date", "Holiday", "Categories"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing header %q", want)
		}
	}
	// renderEn applies the smart apostrophe and the one-m Tamuz spelling.
	if !strings.Contains(got, "Ta’anit Esther") {
		t.Errorf("holiday names should carry the smart apostrophe:\n%s", got)
	}
	if !strings.Contains(got, "Rosh Chodesh Tamuz") {
		t.Errorf("Rosh Chodesh Tamuz should have one m:\n%s", got)
	}
	// ...but "Tzom Tammuz" keeps two -- FixMonthSpelling leaves it alone.
	if !strings.Contains(got, "Tzom Tammuz") {
		t.Errorf("Tzom Tammuz should keep two m's to match production:\n%s", got)
	}
}

func TestDafYomi(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.dafYomi(context.Background(), nil, dafYomiArgs{Date: "2024-01-01"}))
	for _, want := range []string{
		"Daf Yomi (English): Baba Kamma 60",
		"Daf Yomi (Hebrew): ",
		"Hebrew date: 20 Tevet 5784",
		"https://www.sefaria.org/",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\ngot:\n%s", want, got)
		}
	}
}

func TestShabbatTimes(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.shabbatTimes(context.Background(), nil, shabbatTimesArgs{
		Latitude: 41.85003, Longitude: -87.65005, Tzid: "America/Chicago",
		StartDate: "2024-01-05", EndDate: "2024-01-13",
	}))
	if !strings.Contains(got, "Candle lighting") || !strings.Contains(got, "Havdalah") {
		t.Errorf("missing candle/havdalah rows:\n%s", got)
	}
	// The first candle-lighting row is pinned against production.
	if !strings.Contains(got, "| 2024-01-05 | 16:15 | Candle lighting | Parashat Shemot |") {
		t.Errorf("first candle row does not match production:\n%s", got)
	}
}

// TestShabbatTimesTimezoneLookup: with no tzid, or tzid "auto", the zone is
// looked up from the coordinates rather than defaulting to UTC, and a
// looked-up Asia/Jerusalem gives the Israel schedule.
func TestShabbatTimesTimezoneLookup(t *testing.T) {
	tl := &tools{}
	for _, tzid := range []string{"", "auto"} {
		got := tt{t}.text(tl.shabbatTimes(context.Background(), nil, shabbatTimesArgs{
			Latitude: 41.85003, Longitude: -87.65005, Tzid: tzid,
			StartDate: "2024-01-05", EndDate: "2024-01-13",
		}))
		if !strings.Contains(got, "| 2024-01-05 | 16:15 | Candle lighting | Parashat Shemot |") {
			t.Errorf("tzid %q: want Chicago times:\n%s", tzid, got)
		}
	}
	// The eighth day of Pesach fell on Shabbat 2022-04-23, so on 2022-04-30
	// Israel reads Kedoshim while the diaspora reads Achrei Mot.
	got := tt{t}.text(tl.shabbatTimes(context.Background(), nil, shabbatTimesArgs{
		Latitude: 31.76904, Longitude: 35.21633,
		StartDate: "2022-04-29", EndDate: "2022-04-30",
	}))
	if !strings.Contains(got, "| Candle lighting | Parashat Kedoshim |") {
		t.Errorf("want the Israel schedule (Kedoshim) for Jerusalem:\n%s", got)
	}
}

// The result always states the range it covers, and says which dates the
// caller left out.
func TestShabbatRange(t *testing.T) {
	const (
		today   = " (not specified; using today at this location)"
		oneWeek = " (not specified; using one week after the start date)"
	)
	now := model.GregDate{Year: 2026, Month: time.December, Day: 26} // Saturday
	for _, tc := range []struct {
		in   shabbatTimesArgs
		want string // the two lines, or the error
	}{
		{shabbatTimesArgs{}, "Start date: 2026-12-26 (Saturday)" + today + "\nEnd date: 2027-01-02 (Saturday)" + oneWeek},
		{shabbatTimesArgs{Date: "2027-01-01"}, "Start date: 2027-01-01 (Friday)\nEnd date: 2027-01-08 (Friday)" + oneWeek},
		{shabbatTimesArgs{StartDate: "2027-02-05", Date: "2027-01-01", EndDate: "2027-02-06"}, "Start date: 2027-02-05 (Friday)\nEnd date: 2027-02-06 (Saturday)"},
		{shabbatTimesArgs{EndDate: "2027-01-31"}, "Start date: 2026-12-26 (Saturday)" + today + "\nEnd date: 2027-01-31 (Sunday)"},
		{shabbatTimesArgs{EndDate: "2024-01-06"}, "End date 2024-01-06 is before start date 2026-12-26" + today},
		{shabbatTimesArgs{StartDate: "garbage"}, "Error parsing start date: garbage"},
		{shabbatTimesArgs{EndDate: "garbage"}, "Error parsing end date: garbage"},
	} {
		_, _, notes, err := shabbatRange(tc.in, now)
		got := strings.Join(notes, "\n")
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%+v:\ngot  %s\nwant %s", tc.in, got, tc.want)
		}
	}
}

// With only a location, the times are for the week from today, in the zone
// the coordinates fall in, and the result says all of that.
func TestShabbatTimesNoDates(t *testing.T) {
	before := todayAt("Pacific/Auckland")
	got := tt{t}.text((&tools{}).shabbatTimes(context.Background(), nil, shabbatTimesArgs{
		Latitude: -36.85, Longitude: 174.76,
	}))
	after := todayAt("Pacific/Auckland") // midnight may have passed
	if !strings.HasPrefix(got, "Time zone: Pacific/Auckland\nStart date: "+before.String()) &&
		!strings.HasPrefix(got, "Time zone: Pacific/Auckland\nStart date: "+after.String()) {
		t.Errorf("want the zone and today's date first:\n%s", got)
	}
	if !strings.Contains(got, "| Candle lighting |") || !strings.Contains(got, "| Havdalah |") {
		t.Errorf("a week holds one of each:\n%s", got)
	}
}

func TestShabbatTimesOutOfRange(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.shabbatTimes(context.Background(), nil, shabbatTimesArgs{
		Latitude: 200, Longitude: 0, Tzid: "America/Chicago",
		StartDate: "2024-01-05", EndDate: "2024-01-06",
	}))
	if !strings.Contains(got, "out of range") {
		t.Errorf("want a range error rather than a panic, got %q", got)
	}
}

// TestStatelessHandler exercises the real streamable-HTTP transport: tools/list
// over POST returns all eight tools, and a GET is refused.
func TestStatelessHandler(t *testing.T) {
	srv := httptest.NewServer(Handler(nil))
	defer srv.Close()

	body := `{"jsonrpc":"2.0","method":"tools/list","id":1}`
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	names := toolNames(t, resp.Body)
	want := []string{
		"convert-gregorian-to-hebrew", "convert-hebrew-to-gregorian", "yahrzeit",
		"torah-portion", "jewish-holidays-year", "daf-yomi", "shabbat-times", "zmanim",
	}
	if len(names) != len(want) {
		t.Fatalf("got %d tools %v, want %d", len(names), names, len(want))
	}
	for _, w := range want {
		if !names[w] {
			t.Errorf("tools/list missing %q", w)
		}
	}

	// Stateless mode answers a GET with 405.
	getResp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET status = %d, want 405", getResp.StatusCode)
	}
}

// mcpPost20260728 sends one request in the handshake-less 2026-07-28 form:
// no initialize, the version and client info in each request's _meta, and
// the method (and tool name) repeated in the Mcp-Method / Mcp-Name headers.
// It returns the HTTP status and the raw body.
func mcpPost20260728(t *testing.T, url, method, toolName, params string) (int, string) {
	t.Helper()
	if params != "" {
		params += ","
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{` + params +
		`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},` +
		`"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if toolName != "" {
		req.Header.Set("Mcp-Name", toolName)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", method, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

// TestProtocol20260728 checks that a client speaking the handshake-less
// 2026-07-28 protocol can discover the server, list the tools and call one
// without an initialize round trip.
func TestProtocol20260728(t *testing.T) {
	srv := httptest.NewServer(Handler(nil))
	defer srv.Close()

	status, raw := mcpPost20260728(t, srv.URL, "server/discover", "", "")
	if status != http.StatusOK {
		t.Fatalf("server/discover status = %d: %s", status, raw)
	}
	var discover struct {
		Result struct {
			SupportedVersions []string `json:"supportedVersions"`
		} `json:"result"`
	}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "data: ") {
			if err := json.Unmarshal([]byte(line[6:]), &discover); err != nil {
				t.Fatal(err)
			}
		}
	}
	versions := strings.Join(discover.Result.SupportedVersions, " ")
	for _, v := range []string{"2026-07-28", "2025-11-25", "2024-11-05"} {
		if !strings.Contains(versions, v) {
			t.Errorf("server/discover supportedVersions %q lacks %s", versions, v)
		}
	}

	status, raw = mcpPost20260728(t, srv.URL, "tools/list", "", "")
	if status != http.StatusOK {
		t.Fatalf("tools/list status = %d: %s", status, raw)
	}
	if names := toolNames(t, strings.NewReader(raw)); len(names) != 8 {
		t.Errorf("tools/list returned %d tools %v, want 8", len(names), names)
	}

	status, raw = mcpPost20260728(t, srv.URL, "tools/call", "daf-yomi",
		`"name":"daf-yomi","arguments":{"date":"2026-12-13"}`)
	if status != http.StatusOK {
		t.Fatalf("tools/call status = %d: %s", status, raw)
	}
	if !strings.Contains(raw, "Arachin 26") {
		t.Errorf("tools/call daf-yomi for 2026-12-13 lacks Arachin 26: %s", raw)
	}
}

// TestInitializeNegotiation checks the version an initialize answers with:
// every handshake-era version is echoed back, and a version the server does
// not speak over initialize -- an unknown one, or 2026-07-28, which has no
// initialize -- is answered with 2025-11-25, the newest that does.
func TestInitializeNegotiation(t *testing.T) {
	srv := httptest.NewServer(Handler(nil))
	defer srv.Close()
	for asked, want := range map[string]string{
		"2024-11-05": "2024-11-05",
		"2025-03-26": "2025-03-26",
		"2025-06-18": "2025-06-18",
		"2025-11-25": "2025-11-25",
		"2026-07-28": "2025-11-25",
		"1999-01-01": "2025-11-25",
	} {
		res := mcpPost(t, srv.URL, `{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocolVersion":"`+
			asked+`","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
		var init struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(res, &init); err != nil {
			t.Fatal(err)
		}
		if init.ProtocolVersion != want {
			t.Errorf("initialize %s: protocolVersion = %q, want %q", asked, init.ProtocolVersion, want)
		}
	}
}

// toolNames parses the SSE response of a tools/list call into a set of names.
func toolNames(t *testing.T, r io.Reader) map[string]bool {
	t.Helper()
	raw, _ := io.ReadAll(r)
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var msg struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line[6:]), &msg); err != nil {
			continue
		}
		out := make(map[string]bool)
		for _, tool := range msg.Result.Tools {
			out[tool.Name] = true
		}
		return out
	}
	t.Fatalf("no data: line in SSE response:\n%s", raw)
	return nil
}

// mcpPost sends one JSON-RPC request to a stateless handler and returns the
// "result" of the first SSE data line.
func mcpPost(t *testing.T, url, body string) json.RawMessage {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var msg struct {
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal([]byte(line[6:]), &msg) == nil && msg.Result != nil {
			return msg.Result
		}
	}
	t.Fatalf("no result in response: %s", raw)
	return nil
}

// TestToolAnnotations checks that every tool sends a title and all four hints
// explicitly: some directories reject a tool whose destructiveHint or
// openWorldHint is absent (the spec defaults both to true).
func TestToolAnnotations(t *testing.T) {
	srv := httptest.NewServer(Handler(nil))
	defer srv.Close()
	res := mcpPost(t, srv.URL, `{"jsonrpc":"2.0","method":"tools/list","id":1}`)
	var list struct {
		Tools []struct {
			Name        string         `json:"name"`
			Title       string         `json:"title"`
			Annotations map[string]any `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 8 {
		t.Fatalf("got %d tools, want 8", len(list.Tools))
	}
	want := map[string]bool{
		"readOnlyHint": true, "destructiveHint": false,
		"idempotentHint": true, "openWorldHint": false,
	}
	for _, tool := range list.Tools {
		if tool.Title == "" || tool.Annotations["title"] != tool.Title {
			t.Errorf("%s: title %q, annotations.title %v", tool.Name, tool.Title, tool.Annotations["title"])
		}
		for k, v := range want {
			got, ok := tool.Annotations[k].(bool)
			if !ok || got != v {
				t.Errorf("%s: %s = %v, want %v", tool.Name, k, tool.Annotations[k], v)
			}
		}
	}
}

// TestServerInstructions checks that initialize carries the routing
// instructions.
func TestServerInstructions(t *testing.T) {
	srv := httptest.NewServer(Handler(nil))
	defer srv.Close()
	res := mcpPost(t, srv.URL, `{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	var init struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(res, &init); err != nil {
		t.Fatal(err)
	}
	if init.Instructions != serverInstructions {
		t.Errorf("instructions = %q", init.Instructions)
	}
}

func TestZmanim(t *testing.T) {
	tl := &tools{}
	got := tt{t}.text(tl.zmanim(context.Background(), nil, zmanimArgs{
		Latitude: 41.85003, Longitude: -87.65005, Tzid: "America/Chicago", Date: "2024-01-11",
	}))
	for _, want := range []string{
		"Location: 41°51′N 87°39′W America/Chicago\n",
		"Date: 2024-01-11 (Thursday)\n",
		"Hebrew date: 1 Sh'vat 5784\n",
		"| Time | Zman | Description |\n",
		// Chatzot HaLailah of the 11th falls on the evening of the 10th.
		"\n| 23:58 (2024-01-10) | Chatzot HaLailah | Sunset plus 6 halachic hours |\n| 00:24 | Molad |",
		"\n| 07:17 | Sunrise | Upper edge of the Sun appears",
		"\n| 09:38 | Kriat Shema, sof zeman (Gra) | Latest Shema (Gra).",
		// A memo's trailing space is trimmed.
		"| Latest Shacharit (MGA). Sunrise plus 4 halachic hours, according to Magen Avraham. |\n",
		"\n| 16:40 | Sunset |",
		"\n| 17:52 | Tzeit 72 min (Rabbeinu Tam) |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\ngot:\n%s", want, got)
		}
	}
}

// TestZmanimTimezoneLookup: with no tzid, or "auto", the zone is the one the
// coordinates fall in, as on /zmanim2.
func TestZmanimTimezoneLookup(t *testing.T) {
	tl := &tools{}
	for _, tzid := range []string{"", "auto"} {
		got := tt{t}.text(tl.zmanim(context.Background(), nil, zmanimArgs{
			Latitude: 31.76904, Longitude: 35.21633, Tzid: tzid, Date: "2026-12-13",
		}))
		if !strings.Contains(got, "Location: 31°46′N 35°12′E Asia/Jerusalem\n") ||
			!strings.Contains(got, "\n| 06:30 | Sunrise |") {
			t.Errorf("tzid %q: want Jerusalem times:\n%s", tzid, got)
		}
	}
}

func TestZmanimErrors(t *testing.T) {
	tl := &tools{}
	for _, tc := range []struct {
		in   zmanimArgs
		want string
	}{
		{zmanimArgs{Latitude: 91, Longitude: 0}, "Invalid latitude specified: 91"},
		{zmanimArgs{Latitude: 0, Longitude: -181}, "Invalid longitude specified: -181"},
		{zmanimArgs{Latitude: 40, Longitude: -74, Tzid: "Bogus/Zone"}, "Invalid time zone specified: Bogus/Zone"},
		{zmanimArgs{Latitude: 40, Longitude: -74, Date: "nope"}, "Error parsing date: nope"},
		{zmanimArgs{Latitude: 90, Longitude: 0, Date: "2024-01-11"}, "No zmanim available for 90°0′N 0°0′E Etc/GMT on 2024-01-11"},
	} {
		got := tt{t}.text(tl.zmanim(context.Background(), nil, tc.in))
		if got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestZmanimMatchesZmanim2Feed renders the /zmanim2 iCalendar feed for a
// location and checks that every day of it lists the same times, in the same
// order and with the same titles, as the zmanim tool gives for that date.
func TestZmanimMatchesZmanim2Feed(t *testing.T) {
	tl := &tools{}
	now := time.Date(2024, 1, 10, 12, 0, 0, 0, time.UTC)
	for _, args := range []zmanimArgs{
		{Latitude: 41.85003, Longitude: -87.65005, Tzid: "America/Chicago"},
		{Latitude: 31.76904, Longitude: 35.21633},
		{Latitude: -33.86785, Longitude: 151.20732, Tzid: "Australia/Sydney"},
		{Latitude: 69.6489, Longitude: 18.95508, Tzid: "Europe/Oslo"}, // Tromsø
	} {
		q := url.Values{
			"latitude":  {fmt.Sprint(args.Latitude)},
			"longitude": {fmt.Sprint(args.Longitude)},
			"tzid":      {args.Tzid},
		}
		loc, err := location.FromQuery(nil, q)
		if err != nil {
			t.Fatal(err)
		}
		ics, err := zmansvc.NewFeed(zmansvc.FeedZmanimAllDay, q, loc, now).ICS(nil, now)
		if err != nil {
			t.Fatal(err)
		}
		days := zmanim2Days(string(ics))
		if len(days) < 90 {
			t.Fatalf("%s: %d days in the feed", loc.Name, len(days))
		}
		for date, lines := range days {
			args.Date = date
			got := tt{t}.text(tl.zmanim(context.Background(), nil, args))
			var want []string
			for _, row := range strings.Split(got, "\n") {
				cells := strings.Split(row, " | ")
				if !strings.HasPrefix(row, "| ") || len(cells) < 3 || cells[0] == "| Time" || cells[0] == "| ----" {
					continue
				}
				clock, _, _ := strings.Cut(strings.TrimPrefix(cells[0], "| "), " ")
				str := event.ReformatTimeStr(clock, "pm", loc.CC, event.ClockAuto)
				if h, _, _ := strings.Cut(str, ":"); len(h) != 2 {
					str = " " + str
				}
				want = append(want, str+" "+cells[1])
			}
			if strings.Join(want, "\n") != strings.Join(lines, "\n") {
				t.Errorf("%s %s:\nfeed:\n%s\ntool:\n%s", loc.Name, date,
					strings.Join(lines, "\n"), got)
			}
		}
	}
}

// zmanim2Days returns each event's date (yyyy-mm-dd) and the time lines of its
// description, from a /zmanim2 iCalendar file.
func zmanim2Days(ics string) map[string][]string {
	ics = strings.ReplaceAll(ics, "\r\n ", "") // unfold
	out := make(map[string][]string)
	var date string
	for _, line := range strings.Split(ics, "\r\n") {
		switch {
		case strings.HasPrefix(line, "DTSTART;VALUE=DATE:"):
			d := strings.TrimPrefix(line, "DTSTART;VALUE=DATE:")
			date = d[:4] + "-" + d[4:6] + "-" + d[6:]
		case strings.HasPrefix(line, "DESCRIPTION:"):
			desc := strings.NewReplacer(`\n`, "\n", `\,`, ",", `\;`, ";", `\\`, `\`).
				Replace(strings.TrimPrefix(line, "DESCRIPTION:"))
			times, _, _ := strings.Cut(desc, "\n\n")
			out[date] = strings.Split(times, "\n")
		}
	}
	return out
}
