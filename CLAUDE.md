# CLAUDE.md

Guidance for Claude Code (claude.ai/code) working in this repository.

## What this is

`hebcal-api` is one Go binary serving what used to be several Node.js
services in [hebcal-web](https://github.com/hebcal/hebcal-web): the REST
APIs, the calendar API, the fridge page, every iCalendar feed (holiday,
Yahrzeit, zmanim, static), the CSV and PDF calendars, and the MCP server.
See [README.md](README.md) for the endpoints, the package layout and how to
run it.

The service follows the usual direction -- `handler` → `service` →
`model`/`pkg`; nothing in a service package writes to an
`http.ResponseWriter`, and `pkg/` imports nothing from `internal/` (the one
exception is `config.APIVersion` in `pkg/icalendar`'s PRODID). Transport
pieces are shared: geo lookup is `pkg/geodb`, the weak ETag and the response
middleware are `internal/httpx`, the pino access log is `internal/logger`,
`/ping` + `/metrics` are `internal/handler/server.go`, and every readings-svc
call goes through the one `*readings.Client` in `internal/repository/readings`.
Anything a route needs from the transport layer belongs in `httpx`, not in a
private copy.

Events come from [hebcal-go](https://github.com/hebcal/hebcal-go)
**in-process**, never over HTTP; Torah readings come from
[leyning](https://github.com/hebcal/leyning), in-process too, through
`internal/service/torahreading`. readings-svc (a Node.js sidecar on a unix
socket) supplies only the eight daily-learning series with no Go schedule.

## Comments and port lineage

Almost every file here is a port of something in `hebcal-web`, `@hebcal/*`,
`hebcal-mcp`, and it is likely more will be ported over time.
Keep that lineage **out of the `*.go` doc comments**:

- A Go doc comment describes what the function *does* and why, in Go terms, and
  reads standalone. It does not say "port of `foo()` in `src/bar.js`", "matches
  `@hebcal/core`", or "the JS version does X differently".
- Behavioural facts that look like bugs stay in the comment — "Purim carries
  `MinorHoliday` but a major-only calendar keeps it", "`euro=0` still sets
  euro" — just phrased as domain rules, not as "because `@hebcal/rest-api`
  does X".
- The Go↔JS mapping (function, variable, whole file, or a 1:1 concept) goes in
  [docs/port-provenance.md](docs/port-provenance.md). When you port more code,
  add its rows there; [docs/porting.md](docs/porting.md) is how a port is done
  and verified here.
- References to the JS source are fine in `README.md`, `CLAUDE.md` and `docs/`.

## Per-area notes: read before changing that area

Each area's non-obvious behaviour, deliberate divergences from production and
parity measurements live in `docs/`. **Before changing code in one of these
packages, read its page** -- most of what is in them looks like a bug and is
not, and several record a comparison harness to re-run first.

| area | code | read |
|---|---|---|
| PDF rendering, the PDF and `/holidays/` routes | `internal/service/pdf`, `internal/service/holidaypdf`, `fonts/`, `internal/handler/pdf.go` | [docs/pdf.md](docs/pdf.md) |
| Download URL decoding (`/v4/`, `/v2/h/`, `/hebcal/index.cgi/`), option derivations, fast times, holiday filtering, tracked links | `internal/service/download`, `pkg/downloadpb`, `internal/handler/download.go` | [docs/download.md](docs/download.md) |
| Daily-learning series and their order | `internal/webconfig`, `download/series.go`, `download/learning.go` | [docs/daily-learning.md](docs/daily-learning.md) |
| CSV calendars | `internal/service/csv` | [docs/csv.md](docs/csv.md) |
| iCalendar serializer, line folding, VTIMEZONE | `pkg/icalendar` | [docs/icalendar.md](docs/icalendar.md) |
| Holiday feeds (`/v4/…ics`) | `internal/service/ical`, `internal/handler/ics.go` | [docs/holiday-feeds.md](docs/holiday-feeds.md) |
| Yahrzeit feeds, Yahrzeit CSV, saved `/v3/` calendars (MySQL) | `internal/service/yahrzeit`, `internal/repository/yahrzeitdb` | [docs/yahrzeit.md](docs/yahrzeit.md) |
| Zmanim feeds (`/zmanim`, `/zmanim2`, `/sunrs`) | `internal/service/zmanim/feed.go` | [docs/zmanim-feeds.md](docs/zmanim-feeds.md) |
| Static `/ical/` calendars, static file serving | `internal/service/staticcal`, `cmd/hebcal-static-ical`, `handler.serveStatic` | [docs/static-ical.md](docs/static-ical.md) |
| Calendar API (`/hebcal?cfg=json\|fc\|ics\|csv\|e\|e2`) | `internal/service/hebcalapi`, `internal/handler/hebcal.go` | [docs/calendar-api.md](docs/calendar-api.md) |
| Converter HTML page (`/converter`), the website's navbar/footer, asset names | `internal/service/converter/page.go`, `*.html.tmpl`, `internal/handler/converter_page.go`, `internal/webconfig/site.go` | [docs/converter.md](docs/converter.md) |
| `/converter?cfg=json\|xml`, `/zmanim`, `/shabbat`, `/geo`, `/complete` | `internal/service/{converter,zmanim,shabbat,location}` | [docs/json-apis.md](docs/json-apis.md) |
| Shabbat widgets (`/shabbat?cfg=i\|i2\|j\|j2`) | `internal/service/shabbat/widget.go`, `handler.shabbatWidget` | [docs/shabbat-widgets.md](docs/shabbat-widgets.md) |
| RSS feeds (`/shabbat?cfg=r`, `/hebcal?cfg=rss`, `/sedrot/*.xml`, `/etc/{hdate,dafyomi,myomi}-*.xml`) | `pkg/rss`, `internal/service/rssfeed`, `internal/handler/rss.go` | [docs/rss.md](docs/rss.md) |
| Fridge page | `internal/service/fridge` | [docs/fridge.md](docs/fridge.md) |
| Torah readings: the `leyning` object, the Torah text in feeds, the `/leyning` API | `internal/service/torahreading`, `internal/handler/leyning.go` | [docs/torah-readings.md](docs/torah-readings.md) |
| readings-svc client | `internal/repository/readings` | [docs/readings-svc.md](docs/readings-svc.md) |
| MCP server | `internal/service/mcp` | [docs/mcp.md](docs/mcp.md) |
| Load testing, profiling, `-pprof-addr`, replaying the access log, CPU per render | `cmd/hebcal-replay`, `cmd/hebcal-api/pprof.go`, `internal/handler/csv_bench_test.go` | [docs/load-testing.md](docs/load-testing.md) |
| Porting more JS, Go↔JS lineage | anywhere | [docs/porting.md](docs/porting.md), [docs/port-provenance.md](docs/port-provenance.md) |

When you learn something about an area that cost real time to work out, add
it to that area's page, not here. Only what applies across routes belongs in
this file.

## Things that apply to every route

### Gregorian dates are proleptic, everywhere

`time.Time`, `model.GregDate` and JavaScript's `Date` all run the Gregorian
rules back before 1752. hdate and greg also offer a *historical* calendar that
is Julian before 14 September 1752: `hdate.FromGregorian`, `hdate.FromTime`,
`HDate.Greg()` and `HDate.Gregorian()`, and hebcal-go's Gregorian-year range
unless `Options.NoJulian` is set. Nothing here uses it. Mixing the two puts a
date eleven days off and gives a `time.Time` whose `Weekday()` disagrees with
the Hebrew date's, and `FromGregorian` panics on the eleven days the switch
skipped (and on year 0). Convert with `model.HDateOf(t)`, `GregDate.HDate()`,
`model.GregDateOfHDate(hd)`, `model.GregorianOf(hd)` (midnight UTC) and
`model.IsoGreg(hd)`, or `hd.ProlepticGreg()` /
`hdate.FromProlepticGregorian` directly; set `NoJulian: true` on any
`hebcal.Options` built from a Gregorian `Year` (download params, holidaypdf,
the MCP holidays tool). `TestProlepticConversions`,
`TestGregorianYearIsProleptic` and `TestConvertProlepticGregorian` pin it.

**One gap remains upstream.** hebcal-go's `newZmanim` builds its zmanim from
`hd.Greg()`, so a timed event before 14 September 1752 is computed for the
Julian date: candle lighting on Friday 1752-03-03 comes out as Monday
1752-02-21 17:06. Candle-lighting is off before 1900 on the download routes,
but `/shabbat` (which accepts 1752) and the MCP `shabbat-times` tool can reach
it. The fix belongs in hebcal-go (`ProlepticGreg` there, and in its
`FromGregorian`/`FromTime` calls; `greg.DaysIn` with `NoJulian` and a `Month`
also uses the Julian leap rule before 1752).

### How this repository reads a hebcal-go event

Every `event.CalEvent` has `Desc()` (the untranslated description, which the
UIDs hash) and `URL()` (`""` for no page), so there is no adapter chain in
front of them: `download.UntranslatedDesc` is `ev.Desc()` with the one-m
Tamuz, and the Desc/URL of the converter's `calEv` adapters are the wrapped event's.
The rest is by interface or kind, never by concrete type or by comparing
description strings:

- a clock time: `ev.(event.Timed)`, then `Time()`;
- the event another belongs to (the holiday of a candle-lighting, of a fast's
  end, of Yizkor; the parsha of erev Shabbat): `ev.(event.Linked)`, then
  `LinkedEvent()`, which can be nil -- `download.LinkedEvent` wraps both steps;
- which timed event it is: `hebcal.TimedKindOf(ev)` and the `hebcal.TimedKind`
  constants (`CandleLighting`, `Havdalah`, `ChanukahCandles`, `FastBegins`,
  `FastEnds`, `FinishChametz`, `BiurChametz`, `KiddushLevana`). One wrinkle:
  with holidays switched off, the candle-lighting on a Friday of Chanukah is a
  `CandleLighting` whose flags carry `ChanukahCandles`;
- clock formats: `event.ClockFormat` (`ClockAuto`, `Clock12`, `Clock24`), from
  `download.Params.Clock()` or `/shabbat`'s `queryClock`;
- flags: `event.Flags` with MixedCaps constants (`event.MinorHoliday`,
  `event.ChanukahCandles`), which `Flags.String()` prints too;
- an event's place in its day: `hebcal.DayPartOf(ev)`, a `hebcal.DayPart`.

`zmanim.New` and `zmanim.NewLocation` return an error for a location that
cannot be used. Where the location was resolved from the request
(`location.FromQuery` checks the coordinates and loads the zone) or has
already produced a calendar, the code calls `zmanim.MustNew`; anything built
from unchecked input must handle the error. The same goes for
`omer.NewOmerEvent` and `omer.MustNewOmerEvent`: `Must` only where the day
was just computed from the calendar.

A holiday's fields are methods too (`he.Desc()`, `he.Flags()`); one is
built with `event.NewHolidayEvent`. **A method value compiles where a field
once did** -- `fmt.Sprintf("%s", ev.Desc)` and `x.LinkedEvent != nil` are both
legal Go and both wrong -- so after a hebcal-go upgrade, grep for these names
without their parentheses rather than trusting the build.

### Caching and error responses

**The shared error helpers strip caching headers.** `httpx.WritePlainError`
and `httpx.WriteJSONError` delete `Cache-Control`, `Expires`, `Last-Modified`
and `ETag` before writing, whatever the status, so an error found after a
handler set the 200's headers (a PDF render failure, a readings-svc
503, a `/zmanim?im=1` 400) is never cached. The two errors that are *meant* to
be cached -- the download 410 and `/complete`'s no-match 404 -- are written
with `http.Error` / `writeNotFoundJSON` so they keep theirs; keep it that way.

**A dateless `/shabbat` or `/zmanim` answer is keyed by the clock, not the
URL.** Read `time.Now()` once per request for the date choice (`WeekRange` /
`StartAndEnd`), and derive the expiry from the result: `/shabbat`'s
`ExpiresAfterWeek` takes the window's start date, not the clock, so the
header cannot describe a different week from the body (`/zmanim`'s
`ExpiresTomorrow` takes the same `now`). Two clock readings that straddle
Saturday midnight would pair last week's body with next week's Expires, and a
popular URL's Varnish object is refetched at exactly that instant. For the same
reason the dateless `/shabbat` ETag mixes in the week's start date: with a
URL-only tag, Varnish revalidating last week's copy (`beresp.keep` +
`If-None-Match`) gets a 304 and keeps it indefinitely.

**A download's `ETag` depends only on the request.** The `ETag` (`httpx.MakeETag`) is a weak FNV-1a hash of the
request path + query — not a hash of the
rendered bytes, and not of the build or the `Accept-Encoding`. Because it
depends only on the request, the conditional check can answer `304` *before*
the render runs: a client only holds the tag if it received a 200 for the same
URL, and the calendar is a deterministic function of that URL. A new release
does **not** change any tag, so a rendering fix reaches a client that holds a
cached copy only when its `Cache-Control` expires (14 days, or 60 for
`/holidays/`). A weak validator may be shared by every encoding of a body.

## Things that look like bugs and are not

Do not "fix" these without understanding why they are there.

- **`sedra.Parshiot()` has 53 entries, not 54.** V'Zot HaBerachah is read on
  Simchat Torah rather than on a Shabbat.
- **Tamuz is spelled with one m.** `hdate` uses two; the website uses one. All
  fourteen other month names already agree, so `hebMonthNameOverrides` is a
  single entry. The proper fix belongs in `hdate`.
- **Chanukah candle times can differ by about a minute.** Of 143 timed events in
  2028, three differ. That is a zmanim question for hebcal-go and noaa-go, not
  a rendering one.
- **The `ft` ligature is absent from the ToUnicode map**, so `Shoftim` extracts
  oddly. A pdftotext artifact, not a regression.
- **Zmanim differ from production by up to a minute** everywhere (noaa-go
  against `@hebcal/core`); every area's list of known differences starts
  with it.

## Upstream

Fixes that belong in a library go upstream rather than being worked around
here; `git log` and the libraries' release notes have the history. What is
still useful to know:

- **github.com/hebcal/locales** carries hebcal-web's own `po/` catalogs (the
  zman `TITLE:`/`MEMO:` keys, the Hebrew zman titles) over `@hebcal/core`'s,
  and the Sefaria parsha summaries as `MEMO:<parsha>`. A string edited in
  hebcal-locales reaches this service only through a new release of the Go
  module.
- **github.com/hebcal/learning** gives each schedule event `URL()`,
  `RenderBrief` and `Memo`. The empty URLs for Schottenstein Yerushalmi and
  multi-reading Rambam 3-chapter days are deliberate and match @hebcal/core.
- **github.com/hebcal/leyning** embeds `@hebcal/leyning`'s and
  `@hebcal/triennial`'s data files; `make sync` there follows a change in them.
- **`Options.SuppressHavdalah`** exists because hebcal-go reads
  `HavdalahMins == 0` as "unset, use the default tzeit", where @hebcal/core's
  nullable `havdalahMins === 0` means "no Havdalah". `params.go` sets it
  whenever `M=off` and `m=0`.
- **`Options.CandleLightingAtSunset`** is `b=0`, for the same reason: a
  zero `CandleLightingMins` means "use the default".
- `tools/dump-urls.mjs` dumps @hebcal/core's event URLs for a range of years,
  the reference half of a URL comparison against hebcal-go. A single year
  does not exercise everything -- Yom Kippur Katan, a common year's single
  Adar and the Israel schedule each need a different part of 1990-2089.

## Testing strategy: do not trust a hand-written probe

Bugs in this service have mostly been found by rendering calendars for a varied
set of real-world URLs and looking at the result, not by the unit tests and not
by the hand-picked calendars used during development, because those all happen
to set the same handful of options. When changing rendering, vary the location
(Israel, a 24-hour country, a ZIP, a lat/long), the locale (including `ah`/`sh`
and Hebrew), `mm=1`/`mm=2`, alternate dates and daily learning.

A failure of method worth naming, because it produced a confident and wrong
statement: a grep for candle-lighting times used `[0-9]{1,2}:[0-9]{2}[ap]`,
which finds nothing in a **24-hour** locale. Ghana has no am/pm, the pattern
matched zero lines in a file containing 133 times, and that zero was reported
as "the document contains no candle-lighting time".

So: before asserting something about a calendar, check the claim with a tool
that understands its format (for a PDF -- `pdffonts`, `pdfinfo`, `pdftotext -bbox`) -- rather
than a regex over extracted text.

For a ported route, the bar is parity with what production served; see
[docs/porting.md](docs/porting.md) for the comparison harnesses in `tools/`.

## Where things stand

This service is live, and Varnish routes 100% of the traffic to it: the PDF,
CSV, iCalendar (holiday, Yahrzeit with `/v3/` included, zmanim and static),
JSON, RSS, MCP and `/shabbat` widget (`cfg=i|i2|j`) routes are all served
from here. There is no Node.js backend for
download.hebcal.com any more.

### Runtime requirements

- **Fonts** live in this repository (`fonts/Source_Sans_Pro/`,
  `fonts/Adobe_Hebrew/`) and are compiled into the binary by `fonts/embed.go`
  (`go:embed`); `pdf.DefaultRenderer` parses them once, and `handler.New`
  sets it, so the PDF routes cannot be without them and have no 503 for it.
  This is deliberate: the PDF `ETag` hashes only the request path and query
  (`httpx.MakeETag`), which is only sound if a font can change only with a
  release. There is no
  flag to load fonts from disk; don't add one. The two SQLite databases are
  passed with `-zips-db` and `-geonames-db` (`etc/hebcal-api.service`).
- **readings-svc** answers on `/run/hebcal/readings-svc.sock`; without it
  any calendar naming one of the eight daily-learning series answers 503, and
  nothing else is affected. Its systemd unit's `RuntimeDirectory=hebcal` creates
  the socket directory.
- **MySQL** for the saved Yahrzeit calendars: `/etc/hebcal-dot-com.ini` on the
  api host (installed by hebcal-devops' `cloud-config/web-api.yaml`, mode 0640
  root:www-data). Without it, `/v3/` answers 503 and Varnish serves stale
  copies; nothing else is affected.
- **Planned move from `mradwin_hebcal` to `hebcal_app`** (proposed December 2026):
  a second, `caching_sha2_password` database user runs in parallel, and each host
  opts in through `hebcal.mysql.{user,password,tls}` in its own
  `/etc/hebcal-dot-com.ini`. No code change is needed here: `hebcal.mysql.tls`
  defaults to `preferred`, and `skip-verify`, which the Node.js apps need, works
  too. Don't set `false` or `true` in that shared file. The steps and
  their status are in hebcal-devops' `CLAUDE.md`, under "MySQL accounts".
- **Varnish** sends all of download.hebcal.com, and the API, RSS, MCP,
  `/shabbat?cfg=i|i2|j` widget and `/holidays/hebcal-*.pdf` URLs of
  www.hebcal.com, to **port 8082**. Nothing
  else under `/holidays/` is ours, and this service answers it 404. A 503
  from here carries `Retry-After`. Since all of download.hebcal.com arrives
  here, crawlers reach `/shabbat` and `/converter` on it too; a request there
  without a supported `cfg` is answered `421 Misdirected Request`
  (`writeUnsupportedCfg`, by `Host`). On www.hebcal.com such a `/shabbat` is
  501, and such a `/converter` is the HTML page, which Varnish does not send
  here yet (December 2026).
  Both Varnish configurations set `X-Content-Type-Options: nosniff` on every
  response, so no handler here sets it.

## Testing

`make test` (`go test -tags sqlite_fts5,sqlite_math_functions ./...`; the tags
are for `/complete`'s full-text queries, not for anything the PDF code does).
Tests use the embedded fonts (`DefaultRenderer`), so none skip for want of
them. The PDF tests
sit where the code does: `internal/service/pdf` for rendering, shaping, params
and links, `internal/service/holidaypdf` for the holiday URLs, and
`internal/handler/pdf_test.go` for the HTTP behaviour (status codes, cache
headers, the conditional request, the daily-learning failure modes).

They concentrate on what actually went wrong rather than on easy targets, and
several encode behaviour that looks wrong and is not — the two `links_test.go`
cases in [docs/download.md](docs/download.md#links-and-campaigns) especially. When a test looks like it is asserting a bug, check its
comment before changing it.
