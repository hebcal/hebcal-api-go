// Package mcp is the Model Context Protocol server behind www.hebcal.com/mcp.
// It exposes eight calendar tools over a stateless streamable-HTTP transport.
//
// All eight tools compute in-process with the same libraries the JSON APIs
// use. The one exception is torah-portion's reading name and summary, which
// come from the readings-svc sidecar's /shabbatTorahReading route because the
// merged verse-range summary and the chag reading label have no hebcal-go
// counterpart. That one tool therefore soft-depends on the sidecar: with none
// configured, or an error, the "Reading:" line is omitted and the chag portion
// name falls back to hebcal-go's coarser label, rather than the whole tool
// failing.
//
// The package is named mcp; the SDK it wraps is aliased mcpsdk to keep the two
// apart. The handler layer only calls Handler, so the SDK does not leak past
// this package.
package mcp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hebcal/hebcal-api-go/internal/config"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
)

// serverVersion is the application's own build version, without the
// leading "v" the module version carries.
var serverVersion = strings.TrimPrefix(config.APIVersion, "v")

// tools holds the dependencies the tool handlers share. Only torah-portion
// uses rd, and it tolerates a nil client.
type tools struct {
	rd *readings.Client
}

// guard wraps a tool handler so a panic becomes a returned error instead of
// crashing the whole process. The MCP SDK runs each tool in its own goroutine
// (jsonrpc2's handleAsync), outside net/http's per-request recover, so an
// unguarded panic in one tool takes the entire binary down -- a request-driven
// crash for every route, not just /mcp. The stack is written to stderr so the
// panic is still visible in journald.
func guard[In any](name string, h mcpsdk.ToolHandlerFor[In, any]) mcpsdk.ToolHandlerFor[In, any] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in In) (res *mcpsdk.CallToolResult, out any, err error) {
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(os.Stderr, "mcp: recovered panic in tool %s: %v\n%s", name, r, debug.Stack())
				res, out, err = errorCard("Internal error computing "+name), nil, nil
			}
		}()
		return h(ctx, req, in)
	}
}

// serverInstructions is sent in the initialize result so a client can route
// a question to the right tool without reading every description.
const serverInstructions = "Hebcal answers Jewish calendar questions. " +
	"Use shabbat-times for candle-lighting and Havdalah times " +
	"(it needs latitude and longitude, so geocode a city first), " +
	"zmanim for a day's halachic times such as sunrise, sof zman shma and tzeit " +
	"(also by latitude and longitude), " +
	"jewish-holidays-year for holiday dates in a civil year, " +
	"the two convert tools for Hebrew and Gregorian dates, " +
	"yahrzeit for memorial anniversaries, " +
	"torah-portion for the weekly parsha (set il to true for Israel), " +
	"and daf-yomi for the daily Talmud page. All tools only read data."

// readOnlyTool describes one hebcal tool. Every tool is a pure computation
// over Hebcal's own calendar data: it changes nothing, gives the same answer
// for the same arguments, and reaches nothing outside the service. All four
// hints are set explicitly (the SDK omits a nil destructiveHint or
// openWorldHint, whose spec defaults are true), because some directories
// reject a tool that leaves any of them unset.
func readOnlyTool(name, title, description string) *mcpsdk.Tool {
	f := false
	return &mcpsdk.Tool{
		Name:        name,
		Title:       title,
		Description: description,
		Annotations: &mcpsdk.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    true,
			DestructiveHint: &f,
			IdempotentHint:  true,
			OpenWorldHint:   &f,
		},
	}
}

// NewServer builds the MCP server with all eight hebcal tools registered. rd
// may be nil, in which case torah-portion omits the readings-svc "Reading:"
// line.
func NewServer(rd *readings.Client) *mcpsdk.Server {
	t := &tools{rd: rd}
	srv := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "hebcal", Version: serverVersion},
		&mcpsdk.ServerOptions{
			Instructions: serverInstructions,
			// hebcal's tool set is static; advertising listChanged makes clients
			// hold a subscriptions/listen stream open (SEP-2575) that Varnish's
			// 10s first_byte_timeout then kills every 10s. Pin it off.
			Capabilities: &mcpsdk.ServerCapabilities{
				Tools: &mcpsdk.ToolCapabilities{}, // ListChanged: false
			},
		},
	)
	srv.AddReceivingMiddleware(recordErrors)
	mcpsdk.AddTool(srv, readOnlyTool(
		"convert-gregorian-to-hebrew",
		"Convert Gregorian date to Hebrew",
		"Converts a Gregorian (civil) date to a Hebrew date. Returns the Hebrew year, month name, day of month, the date in Hebrew letters, and whether the Hebrew year is a leap year (has Adar I and Adar II). For the reverse direction use convert-hebrew-to-gregorian.",
	), guard("convert-gregorian-to-hebrew", t.convertGregorianToHebrew))

	mcpsdk.AddTool(srv, readOnlyTool(
		"convert-hebrew-to-gregorian",
		"Convert Hebrew date to Gregorian",
		"Converts a Hebrew date to a Gregorian (civil) date and returns it as yyyy-MM-dd. Months are transliterated names such as Tishrei, Cheshvan, Sh'vat, Adar I or Adar II; plain Adar means Adar II in a leap year and Adar in a common one. A day outside the month is reported as an error. For the reverse direction use convert-gregorian-to-hebrew.",
	), guard("convert-hebrew-to-gregorian", t.convertHebrewToGregorian))

	mcpsdk.AddTool(srv, readOnlyTool(
		"yahrzeit",
		"Yahrzeit dates",
		"Calculates the Yahrzeit, the annual anniversary on the Hebrew calendar of the day of death of a loved one, from the Gregorian date of death. Set afterSunset to true when the death occurred after sunset, since the Hebrew day begins at sunset; when omitted, a death before sunset is assumed and the result says so. Returns a table of upcoming anniversaries (from two years ago through about twenty years ahead) with the anniversary number, the Gregorian date, and the Hebrew date. For a plain date conversion use convert-gregorian-to-hebrew.",
	), guard("yahrzeit", t.yahrzeit))

	mcpsdk.AddTool(srv, readOnlyTool(
		"torah-portion",
		"Weekly Torah portion",
		"Calculates the weekly Torah portion (parashat haShavua) read on the Shabbat on or after a given date. Israel and the Diaspora sometimes read different portions, so set il to true for Israel; when omitted, the Diaspora schedule is used. Returns the portion name in English and Hebrew, the verses read, any special Shabbat, and the date it is read; in a holiday week it returns the holiday reading instead.",
	), guard("torah-portion", t.torahPortion))

	mcpsdk.AddTool(srv, readOnlyTool(
		"jewish-holidays-year",
		"Jewish holidays by year",
		"Lists the Jewish holidays that fall in a Gregorian (civil) year, using the Diaspora schedule: major and minor holidays, fasts, Rosh Chodesh, modern Israeli holidays and special Shabbatot. Returns a table of Gregorian date, Hebrew date, holiday name and category. It gives dates only; for candle-lighting times use shabbat-times.",
	), guard("jewish-holidays-year", t.jewishHolidaysYear))

	mcpsdk.AddTool(srv, readOnlyTool(
		"daf-yomi",
		"Daf Yomi",
		"Calculates the Daf Yomi, the page of Babylonian Talmud studied on a given date in the worldwide daily cycle. Returns the tractate and page in English and Hebrew, the Hebrew date, and a link to read the page on Sefaria. Dates before the first cycle began on 1923-09-11 are reported as an error.",
	), guard("daf-yomi", t.dafYomi))

	mcpsdk.AddTool(srv, readOnlyTool(
		"shabbat-times",
		"Shabbat times",
		"Lists candle-lighting and Havdalah times for Shabbat and holidays at a latitude and longitude over a date range (geocode a city first). With no dates it covers the week starting today at the location. Returns the time zone and the start and end dates used, then a table of date, 24-hour local time, type, and the Shabbat portion or holiday each time belongs to. A Jerusalem time zone switches to the Israel holiday schedule. For the other times of a day, such as sunrise or the latest time for Shema, use zmanim.",
	), guard("shabbat-times", t.shabbatTimes))

	mcpsdk.AddTool(srv, readOnlyTool(
		"zmanim",
		"Zmanim (halachic times)",
		"Calculates the zmanim (halachic times of day) for one date at a latitude and longitude: dawn, sunrise, latest Shema and Tefillah, midday, Mincha, sunset, nightfall and other opinions, plus the molad and Kiddush Levana times when they fall on that date. Returns a table of 24-hour local times, each with a short explanation, rounded to the minute. For Shabbat and holiday candle-lighting and Havdalah over several weeks use shabbat-times.",
	), guard("zmanim", t.zmanim))

	return srv
}

// Handler returns the stateless streamable-HTTP handler for POST /mcp. In
// stateless mode the SDK answers GET and DELETE with 405. One server instance
// is shared across requests, as it holds no per-session state.
func Handler(rd *readings.Client) http.Handler {
	srv := NewServer(rd)
	return mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return srv },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)
}

// textResult wraps a plain-text tool result, the shape every hebcal tool
// returns.
func textResult(s string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: s}},
	}
}

// errorCard returns an ordinary (non-IsError) text result carrying a
// human-readable message, so the model sees the problem and can self-correct
// rather than getting a protocol error.
func errorCard(message string) *mcpsdk.CallToolResult {
	return textResult(message)
}

// lines joins tool output lines with newlines.
func lines(l ...string) *mcpsdk.CallToolResult {
	return textResult(strings.Join(l, "\n"))
}
