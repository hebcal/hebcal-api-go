# The MCP server (`/mcp`)

`www.hebcal.com/mcp` is a Model Context Protocol server, ported from the
Node.js `../hebcal-mcp` (`@hebcal/mcp`). It exposes **eight tools**, all pure
calendar computations, over a
**stateless streamable-HTTP** transport (POST `/mcp`; GET/DELETE → 405). No
stdio CLI is ported: the deployed remote endpoint is the only target.

Library: the **official `github.com/modelcontextprotocol/go-sdk`** (the Go
counterpart of the `@modelcontextprotocol/sdk` the Node version uses, so the
port is 1:1 — `McpServer`/`registerTool` → `mcp.NewServer` + generic
`mcp.AddTool`, tool input schemas generated from Go structs via `json` +
`jsonschema:"…description…"` tags).

| file | role |
|---|---|
| `internal/service/mcp/` | the eight tools; `Handler()` builds the `*mcpsdk.Server` and wraps it stateless. Package `mcp`; the SDK is aliased `mcpsdk` |
| `internal/service/mcp/errors.go` | records failed calls in the access log and `mcp_tool_errors_total` |
| `internal/handler/mcp.go` | mounts `s.MCP` at `/mcp` through the shared middleware (access log + metrics) |

**Almost everything is computed in-process** with the same libraries the JSON
APIs use — `hdate` (conversions, `GetYahrzeit`, leap year), `internal/model`
(`GematriyaDate`, `HDateString`, `HDMonthNameEn`), `hebcal-go` `sedra` /
`event` / `hebcal` (parsha, holidays-for-year, candle-lighting via `event.Timed` and
`event.Linked`), and `learning/dafyomi` (Daf Yomi via `dafyomi.New` +
`NewDafYomiEvent`, whose `Render("en")` is already the brief form the Node
`renderBrief` produced). hebcal-go's `dafYomiEvent.Render` has **no** "Daf
Yomi:" prefix, unlike @hebcal/core's `render()`.

**The one thing hebcal-go cannot do is the `torah-portion` reading summary**
(`getLeyningForParshaHaShavua().summary`, e.g. the merged special-Shabbat form
`"Leviticus 1:1-5:26; Deuteronomy 25:17-19"`). It is **not** in the classic-API
`leyning` object and not reconstructable without re-porting
`makeSummaryFromParts`. So readings-svc has a dedicated **`/shabbatTorahReading`**
route (`shabbatTorahReading(url)` in `leyning.js`): takes `date` + `i`, and returns
the **whole `getLeyningForParshaHaShavua()` object verbatim** (`name`,
`summary`, `fullkriyah`, `haftara`, …). When a chag displaces the weekly
parsha, there is no ParshaEvent, so it returns the **holiday's** reading
instead, via `getLeyningForHoliday(getHolidaysOnDate(date)[0])` — the same
@hebcal/leyning shape, whose `name.en` is the chag reading label ("Shmini
Atzeret (on Shabbat)"). It is separate from `/leyning`, whose classic-API shape
(built for `/shabbat`) omits `summary` and carries the triennial cycle this
does not. The Go side,
`readings.Client.ShabbatTorahReading(ctx, dateISO, il)`, decodes `name.en`,
`name.he` and `summary` out of that object (keyed on the Shabbat date, so the
chag lookup lands on the Saturday); it is its own request, **not** the
`(date,il)`-keyed `Leyning()` LRU, which `/shabbat` needs summary-free (adding
`summary` there would diverge `/shabbat` from production, which carries no such
key). `/shabbat` output is therefore untouched. torah-portion soft-depends on
the sidecar the way PDF daily-learning does: without it (nil client, or an
error) the chag branch falls back to the name hebcal-go's `sedra` gives the
holiday reading (`Parsha.Name` with `Chag` set, e.g. "Pesach Shabbat Chol
ha-Moed"), with no Hebrew-name or `Reading:` line, rather than the tool
failing.

**On a chag the Go tool deliberately says more than the original hebcal-mcp.**
`hebcal-mcp`'s `torahPortion` guards `Name in Hebrew:` and `Reading:` behind
`if (!parsha.chag)` -- it has a `ParshaEvent` only for a weekly parsha, so on a
chag it prints just the portion and the date read. The Go tool has the same
gap in hebcal-go, but the sidecar's `getLeyningForHoliday()` object already
carries `name.he` and `summary`, so the chag branch emits `Name in Hebrew:`
(from `name.he`) and `Reading:` (from `summary`) whenever the sidecar supplied
them. This is an intentional improvement, not a parity target.

The seven ported tools' output strings (markdown tables / labelled lines) match
hebcal-mcp's line for line, except the chag `torah-portion` lines above, the
lines `shabbat-times` and `yahrzeit` add to say what they assumed (below), and
two accepted divergences: the gematriya ב-prefix on "Date in Hebrew letters"
(below), and a ~2-minute candle-lighting difference in `shabbat-times` for
Jerusalem, the noaa-go vs @hebcal/core sunset divergence. Go tests in
`internal/service/mcp` pin the tool outputs and exercise the real stateless
streamable-HTTP transport (`tools/list` returns 8; a GET is 405).

**Protocol versions.** Nothing here names a version: the go-sdk negotiates
it, and `ServerOptions.SupportedProtocolVersions` is left unset so the SDK's
whole list is served -- 2026-07-28 and every handshake-era version back to
2024-11-05. 2026-07-28 has no `initialize`: a client sends the version and
client info in each request's `_meta` and repeats the method in the
`Mcp-Method` header (a request without it is a 400), and `server/discover`
lists the versions. An `initialize` asking for 2026-07-28 or an unknown
version is answered with 2025-11-25, the newest version that has one.
`TestProtocol20260728` and `TestInitializeNegotiation` pin both; re-run them
after an SDK upgrade.

**Annotations and instructions.** Every tool is built by `readOnlyTool`,
which sets `title` (on the tool and in `annotations`) and all four hints
explicitly: `readOnlyHint: true`, `destructiveHint: false`,
`idempotentHint: true`, `openWorldHint: false`. The SDK leaves a nil
`destructiveHint`/`openWorldHint` out of the JSON, and the spec defaults both
to true, so they are pointers to `false`, not omitted; OpenAI's app review
rejects a tool that leaves any hint unset. `openWorldHint` is false even for
`torah-portion`, whose readings-svc call is Hebcal's own sidecar, not the open
web. `ServerOptions.Instructions` (`serverInstructions`) goes out in the
`initialize` result as routing advice for clients. `TestToolAnnotations` and
`TestServerInstructions` pin both.

**Descriptions say what comes back and name the sibling to use instead.**
The tools return markdown text with no output schema, so each description
states the shape of its result (table columns or labelled lines), the input
conventions a schema field cannot carry (Adar I/II naming, `afterSunset`
shifting the Hebrew date, the Diaspora-only holiday list, Daf Yomi starting
1923-09-11), and points at the overlapping tool (`zmanim` vs
`shabbat-times`, the two converters, `yahrzeit` vs a plain conversion). The
original hebcal-mcp descriptions were one-liners; directory graders such as
Glama score usage guidance and return-shape disclosure, and so do the models
that choose between the tools. Keep each to a few sentences.

Wiring: `main.go` sets `app.MCP = mcp.Handler(app.Readings)`; `server.go`'s
`Routes()` mounts `mux.HandleFunc("/mcp", mw.Serve(s.mcp))`. Tool names:
`convert-gregorian-to-hebrew`, `convert-hebrew-to-gregorian`, `yahrzeit`,
`torah-portion`, `jewish-holidays-year`, `daf-yomi`, `shabbat-times`, `zmanim`. Parse and
range errors are returned as normal (non-`IsError`) text content, matching the
Node `errorCard`, so the model sees them. `shabbat-times` takes its
lat/long range error from `zmanim.NewLocation`, and an unknown time zone from
`HebrewCalendar`; neither panics. Its `tzid` is optional: when it is empty
or `auto` the zone comes from `location.TimezoneAt` (tzf), as on the HTTP
routes, instead of loading `""` as UTC; a looked-up `Asia/Jerusalem` turns on
the Israel schedule, as a given one does. hebcal-mcp requires `tzid`.

**A failed call is usually an HTTP 200.** The SDK validates arguments against
the tool's schema before our handler runs, and answers a missing, mistyped or
unexpected argument with a tool result carrying `isError: true`; an unknown
tool is a JSON-RPC error, also in a 200 before protocol 2026-07-28. So the
status says nothing about the error rate Anthropic's directory reports.
`recordErrors` (`errors.go`), SDK receiving middleware, puts the error text in
the access log's `msg` and counts it in `mcp_tool_errors_total{tool}` (a name
that is not a tool is `unknown`). To list them:
`grep '"url":"/mcp"' api.log | jq -c 'select(.status==200 and .msg) | {msg, ua, postBody}'`.
An `errorCard` is not an MCP error and is not recorded. In December 2026 every
`Claude-User` failure was a missing or unexpected argument: calls with `{}`,
`shabbat-times` without its dates, `zmanim` with a date range.

**`il` and `afterSunset` are optional and default to false**, where hebcal-mcp
requires both. A `yahrzeit` call that omits `afterSunset` gets a line after the
table saying that a death before sunset was assumed, because the other answer
moves the dates. They are plain `bool`, not `*bool`, which would make the
schema a `["null","boolean"]` union; `hasArgument` tells omitted from false.

**`shabbat-times` needs only a location**, where hebcal-mcp requires both
dates. The start defaults to today in the location's zone and the end to seven
days after the start (seven, so that a range starting on Shabbat holds all of
the next one); `date` is accepted as another name for `startDate`, because
clients send it. Three lines hebcal-mcp does not have come before the table on
every call: `Time zone:`, `Start date:` and `End date:`, with a date the
caller left out marked `(not specified; using …)`. They are there even when
both dates are given, so that a looked-up zone and an empty table explain
themselves. An end before the start is an `errorCard`.

**Accepted divergence — the "Date in Hebrew letters" gematriya prefix.**
hebcal-mcp uses `@hebcal/hdate`'s `renderGematriya()`, which writes the month
with no ב preposition (`"י״ד תַּמּוּז תשפ״ד"`). `model.GematriyaDate` (shared with
`/converter`, which matches hebcal-web) writes the prefixed form
(`"י״ד בְּתַמּוּז תשפ״ד"`). We reuse `model.GematriyaDate` and accept the one-word
difference rather than carry a second gematriya formatter. Month **transliteration**
matches, because `@hebcal/hdate` and `model` both spell Tamuz with one m and
`Sh'vat` with a typewriter apostrophe (`render()`'s smartened `Sh’vat` is
reproduced with `jsutil.SmartApostrophe` in the yahrzeit day-and-month column).

**`zmanim` is not a port: it is one day of the `/zmanim2` feed.** hebcal-mcp
has no zmanim tool. This one takes `latitude`, `longitude`, an optional
`tzid` (empty or `auto` looks it up, as on `/zmanim2`) and an optional `date`
(default: today in the location's zone). It builds the location with
`location.FromQuery` from a `latitude`/`longitude`/`tzid` query -- the lat/long
branch, which never touches the database, so the same name, zone and range
errors as `/zmanim2?latitude=…` -- and lists `zmanim.DayZmanim`, the very
function the feed's all-day events are written from (`allDayEvents` and
`DayZmanim` share `feedDay` and `inTimeOrder`): rounded to the minute, no
elevation, sorted by instant with ties in table order, the molad on the date
it falls, and Kiddush Levana moved to the night. Only the presentation
differs: a markdown table with a 24-hour clock (as `shabbat-times` uses) and
each zman's English memo, where the feed writes a 12-hour clock outside
24-hour countries and titles only. A time that falls on another civil date
-- Chatzot HaLailah, stamped on the date it was computed for, is usually the
evening before -- carries that date in parentheses. A day with no time but
the molad (a pole) is the feed's "No zmanim available" error, for that one
day. `TestZmanimMatchesZmanim2Feed` renders the real `/zmanim2` ICS for four
locations (Chicago, Jerusalem with a looked-up zone, Sydney, Tromsø in polar
night) and checks all 92 days of each line for line against the tool; any
change to what the feed lists must keep it passing.
