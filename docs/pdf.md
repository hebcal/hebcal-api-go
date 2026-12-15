# The PDF calendars

`download.hebcal.com/v4/…pdf` (and the legacy `/v2/h/` and `/hebcal/index.cgi/` spellings) and `www.hebcal.com/holidays/hebcal-<year>.pdf`. Read this before changing layout, shaping, fonts or the PDF routes. The request decoding and option derivations it shares with the CSV and holiday feeds are in [download.md](download.md).

**Provenance of the PDF calendars.** The renderer began as a port of the Node.js
service in hebcal-web (`src/pdf.js`, `src/holidayPdf.js`). That JavaScript
implementation has been retired: there is one implementation, nothing to compare against, and
this code is the definition of what a calendar looks like. A change to
rendering is verified by the tests in `internal/service/pdf` and by inspecting
the output with tools that understand PDFs (`pdftotext -bbox`, `pdffonts`,
`pdfinfo`) -- see "Testing strategy" in CLAUDE.md.

## Architecture

Everything up to the event list is shared with the CSV calendars and lives in
`internal/service/download`: decoding the request (the `/v4/` protobuf and its
two legacy spellings), resolving it into `download.Params`, generating the
events, and fetching the learning series no Go schedule covers. Neither
format package depends on the other.

The service follows the repository's usual direction — `handler` → `service` →
`model`/`pkg`, and nothing in a service package writes to an
`http.ResponseWriter`.

| file | role |
|---|---|
| `internal/handler/download.go` | transport shared with the CSV route: the `/v4/` dispatch by extension, methods, ETag/304, the status each error maps to |
| `internal/handler/pdf.go` | both PDF routes' headers and the holiday route's error mapping |
| `internal/service/download/request.go` | `Decode`: any of the three download URL shapes → the `Download` protobuf; the 501/503 learning error |
| `internal/service/download/params.go` | protobuf → `hebcal.Options`; port of `deserializeDownload.js` |
| `internal/service/download/v2.go` | the legacy `/v2/h/` URL: query string → protobuf; port of `downloadHref2()` |
| `internal/service/download/cgi.go` | the classic `/hebcal/index.cgi/…pdf?query` URL: its two query encodings → `v2Query`, then `DecodeV2` |
| `internal/service/download/events.go` | `GenerateCalEvents`: event generation via hebcal-go and the category filters |
| `internal/service/download/learning.go` | the readings-svc `/learning` fetch for unsupported learning series |
| `internal/service/download/series.go` | every daily-learning table, derived from `dailyLearningConfig.json` |
| `internal/webconfig/` | hebcal-web's `dailyLearningConfig.json` and `staticCalendars.json`, embedded verbatim |
| `internal/service/pdf/pdf.go` | `Service.Prepare`/`Render`, the document title |
| `internal/service/pdf/events.go` | flattening events into cells, ordering within a day |
| `internal/service/pdf/hebmonth.go` | Hebrew-month pagination (`mm=1`, `mm=2`) |
| `internal/service/pdf/render.go` | page layout |
| `internal/service/pdf/text.go` | bidi and shaping |
| `fonts/embed.go` | the font files, compiled into the binary |
| `internal/service/pdf/fonts.go` | font loading, metrics, per-document embedding |
| `internal/service/pdf/identenc.go` | the arithmetic Identity-H encoder every embedded font uses |
| `internal/service/download/links.go` | URL shortening and tracking, shared with the iCalendar feeds (`pdf/links.go` sets the PDF's utm_medium) |
| `internal/service/pdf/fallback.go` | merging the fetched learning rows into the cells |
| `internal/service/holidaypdf/` | `/holidays/hebcal-<year>.pdf` URL parsing |
| `internal/model/calendarnames.go` | month and weekday names, read from the `github.com/hebcal/locales` catalog |
| `pkg/downloadpb/` | the `Download` protobuf a `/v4/` URL carries |

The transport pieces are shared with the JSON routes: geo lookup is
`pkg/geodb`, the weak ETag and the response middleware are `internal/httpx`,
the pino access log is `internal/logger`, and `/ping` + `/metrics` are
`internal/handler/server.go`. Anything the PDF routes need from the transport
layer belongs in `httpx`, not in a private copy.

One consequence worth knowing: the PDF routes go through the same
`httpx.Middleware` as the JSON ones, so they get `X-Response-Time`, the
`http_requests_total` counter and the access log for free (`application/pdf` is
not in `compressibleType`, so nothing is compressed twice). The handler writes
the whole document and the middleware sets `Content-Length` and drops the body
for a `HEAD`.

Events come from [hebcal-go](https://github.com/hebcal/hebcal-go) **in-process**,
not over HTTP from a classic-API endpoint. Such an endpoint reports a
category string per event, but the renderer needs the numeric flag bitmask —
colour and font weight both switch on it, and the category is a lossy projection
of it. (The learning fallback in `fallback.go` is the one exception, and it is
for series hebcal-go cannot generate at all.)

Text is handled by three libraries rather than one:

- [go-text/typesetting](https://github.com/go-text/typesetting) shapes, a pure
  Go HarfBuzz — real Hebrew GSUB/GPOS: nikud positioning, presentation forms.
- `golang.org/x/text/unicode/bidi` orders, implementing UAX #9.
- [seehuhn.de/go/pdf](https://seehuhn.de/go/pdf) writes the PDF, embedding both
  TrueType and CFF outlines with real subsetting.

With the real bidi algorithm, mixed Hebrew and Latin strings come out right
without per-string special-casing of parentheses or trailing commas.

## Things that cost real time to work out

These are not obvious from the code, and several look like bugs when they are
not. Read this section before changing layout, shaping or URLs.

### Layout coordinates run top-down

`render.go` measures from the top-left, the way a page is read; PDF measures
from the bottom-left. All layout is written top-down and converts in exactly
two helpers, `baseline()` and `yLine()`. Keep it that way — mixing the two
systems is what originally put the day numbers in the wrong corner.

The constant names mislead: the grid rectangle is
`rect(LMARGIN, BMARGIN, W-L-R, H-T-B)`, so `BMARGIN` is its **top** edge and
`H-TMARGIN` its bottom.

### Baselines come from hhea, not OS/2

A baseline sits one ascender below the top of the text box, and that ascender
is the font's **hhea** value. `sfnt.Font.Ascent` exposes the OS/2 typographic
ascender instead. For Source Sans Pro 2.021 SemiBold they disagreed sharply —
984 against 750 — which sat every day number about 3.3pt high. `fonts.go` reads
hhea directly. The faces compiled in now agree on the two (1000 for Source Sans
3, 727 for Adobe Hebrew), so the distinction only matters again if a font is
swapped; `TestAscentComesFromHhea` pins the values.

### The Latin faces are Source Sans 3

`fonts/Source_Sans_Pro/` holds Regular, Semibold and Bold from Source Sans 3
3.052 (`TTF-source-sans-3.052R.zip` from github.com/adobe-fonts/source-sans),
under the file names the Source Sans Pro faces had, so nothing else changed.
Adobe renamed the family at 3.028; the PDFs name `SourceSans3-*`. Before
December 2026 the set was mismatched -- Regular and Bold were 3.006 and
SemiBold 2.021 -- and that SemiBold had no U+0332 COMBINING LOW LINE, so a
French Hebrew-month title such as "H̲echvan" drew a .notdef box. Against the
old set the upgrade moves text about 0.3pt up (hhea 1024 → 1000) and narrows
Bold by up to 0.2pt a run; no line wraps or shrinks differently across a
sample of locales, locations and month modes.

**The hints are stripped at load time.** Source Sans 3's TTFs are
TrueType-hinted (ttfautohint); 3.006 Regular and Bold were not. seehuhn copies
`fpgm`/`prep`/`cvt ` and each glyph's instructions into every subset, which
made a calendar about 10 KB larger. `stripHinting` in `fonts.go` drops them
from the parsed font, so the subsets are smaller than they were with 3.006
(a typical calendar is ~2 KB below its old size) and pages rasterise
pixel-identically to the hinted build. It is done in memory, not by editing the
files: under the OFL a dehinted file is a Modified Version and could not keep
the Reserved Font Name "Source". `TestStripHintingKeepsOutlines` checks every
outline survives and `TestEmbeddedSubsetsCarryNoHinting` checks the output.

The OTF (CFF) build of 3.052 also works as a drop-in -- `newIdentityComposite`
picks the CFF path by outline type -- but came out ~400 bytes larger per
calendar than the dehinted TTF (CFF keeps its PostScript hints), so the TTFs
stay.

### Shape at a reference size, never at the drawing size

HarfBuzz quantises advances to the pixel grid at whatever ppem it is given. At
8.5pt a space came out 1.797pt instead of 1.700 — about 5.8% wide, compounding
across a string. Widths must scale linearly from font units, so `text.go`
shapes every run at 1000pt and scales.

This is not only about widths: the time string's width positions the event
subject after it, and the same measurement drives centring, right-alignment and
the font-shrinking loop.

### The extra Hebrew word space belongs at the leading edge

A right-to-left run carries one extra space width, and it sits at the
**leading edge**: the visible result is one space between the words and the
second before them. `הדלקת נרות` draws 46.92pt of ink starting 2.83pt in,
inside a 49.75pt advance.

Widening each space in place gives the same total advance — lines still
right-align correctly — but visibly too much air between words and too little
before the time. `text.go` adds the extra width to the run's `Skip`.

### The two-line break point is not the middle

When a subject is still too wide after four half-point reductions,
`splitInTwo` breaks it in two. The subject is split into words *and* the
separators between them, and the break falls at the element just past the
array's midpoint, or at the space after it when that element is a word. For an
even number of words that leaves one more word on the first line than halving
does: "Yom HaAliyah School" / "Observance". A right-to-left subject breaks as a
plain halving, so `splitInTwo` takes an `rtl` flag. With fewer than three words
a left-to-right subject has no space past its midpoint and nothing is broken at
all, yet `numLines` is still incremented, so the row advances (and its link box
is sized) as if it had wrapped.

### Every drawn glyph needs a ToUnicode destination

A mark glyph left with an empty destination writes `<>` into the CMap. That is
meaningless, extractors disagree about it, and some repeat the base letter —
which broke copy/paste and search on Hebrew calendars. A cluster's runes are
divided among its glyphs: base runes to the advancing glyph, combining marks to
the zero-advance ones. `render_pdf_test.go` asserts no CMap contains `<>`.

### Marks carry a horizontal offset too

HarfBuzz positions a combining mark with an `(XOffset, YOffset)`. The vertical
part maps onto `Rise`; a PDF glyph sequence has no horizontal equivalent, so the
shift is expressed through the advances around it — pen forward before the mark,
back after. Dropping `XOffset` leaves every niqud to the left of its letter.

Because that edits an already-emitted glyph, `run.Width` is summed **after** the
loop, not accumulated during it.

### Bidi runs come back in logical order

`x/text/bidi`'s `Order()` yields runs logically. The renderer draws left to
right, so a right-to-left paragraph needs them reversed: `ינואר 2027` is stored
month-first but displays with the year on the left.

### Fonts are embedded as Type0 composites

A simple font addresses at most 256 glyphs through a custom encoding, and
viewers disagree about one whose encoding is not a standard base — Chrome
rendered the Hebrew heavier than macOS Preview did from the same file.
Preview, poppler and ink measurement never showed a difference, so the
composite choice is a precaution rather than a confirmed fix.

### The Identity-H encoder is ours, installed after construction

Each document embeds five fonts, and seehuhn builds each one's encoder
afresh. For `cmap.IdentityH` its encoder (`cidenc.NewFromCMap`) walks all
65536 codes and fills two maps: on seehuhn.de/go/pdf v0.8.0 that is 7.5 ms
and 4.9 MB a font on an M1 Max, and it took `BenchmarkRender` from 10.2 ms to
47 ms and 5.8 MB to 31 MB. `identenc.go` replaces those maps with arithmetic
(an Identity-H code is the CID with its bytes swapped).

v0.8.0 dropped the `MakeEncoder` option that used to install it, so
`newIdentityComposite` constructs each font with `cmap.UTF8H` (no mappings,
so a cheap encoder) and an explicit sequential `GIDToCID`, then overwrites
the font's exported `CIDEncoder` field. That is a complete replacement: the
font dictionary takes its CMap, widths and ToUnicode from that field and its
CIDSystemInfo from the GID-to-CID mapping. `TestEmbedUsesIdentityH` and
`TestRenderedFontsNameIdentityH` fail if a library upgrade breaks it -- the
symptom would be `/Encoding` naming an embedded UTF-8 CMap stream rather than
`/Identity-H`. If upstream ever makes the Identity encoder cheap, pass
`cmap.IdentityH` and delete `identenc.go`.

### A calendar with no events is a 400

A PDF request that produces no events is answered
`400 Please select at least one event option`, not an empty document. The
check has to come after the daily-learning fetch, since those rows can be the
whole calendar.

Months before the first event and after the last are omitted; gaps in between
are kept and drawn empty.

### Events within a day come from hebcal-go's order

hebcal-go sorts each day's events by `hebcal.DayPartOf()`: timed events
before dawn ("Fast begins" for a minor fast, an early Latest Kiddush Levana),
then the parsha, special Shabbatot and minor fasts, the Molad and Shabbat
Mevarchim, other holidays and the Omer, the Erev Pesach chametz deadlines,
daily learning, evening holidays (Erev holidays, Chanukah candles), and finally
the evening's timed events -- candle lighting, Havdalah, "Fast ends", Erev
Tish'a B'Av's "Fast begins", a late Kiddush Levana -- by time. So 14 Nisan on a
weekday reads "Fast begins", "Ta'anit Bechorot", the two chametz deadlines,
the learning rows, "Erev Pesach", "Candle lighting".

The PDF keeps that order rather than re-deriving it. `Event.rank` carries
`DayPartOf()` from `Generate`, and `sortDay` is a stable sort on it and then
on `Event.series`, so it changes nothing hebcal-go produced. What it is *for*
is the learning rows `fallback.go` fetches from readings-svc: `mergeLearning`
appends them at the end of the day, and with `rank` `DayPartLearning` they
move up into the learning slot, before the evening holiday, and into their
places among the series hebcal-go generated (see [daily-learning.md](daily-learning.md#daily-learning-order)).

**Latest Kiddush Levana is a timed event too, but not a `hebcal.TimedEvent`.**
`hebcal.KiddushLevanaEvent` is a type of its own, so a plain
`ev.(hebcal.TimedEvent)` misses it. Find timed events by asserting the
interface, `ev.(event.Timed)`, and read the time with `Time()`; nothing in
this repository should assert the concrete type. Without that, `timeStringOf`
returns nothing for it, and the row draws hebcal-go's `Render()` text --
"Latest Kiddush Levana: 9:44", time baked into the subject with no a/p suffix
-- where every other timed row draws a bold "9:44p".

### The /holidays/ calendars

`internal/service/holidaypdf` serves `www.hebcal.com`'s
`/holidays/hebcal-<year>.pdf`. It is a small request -- a year and `i=on` --
feeding the same generator and renderer as `/v4/`, so the whole package is URL
parsing: `Parse` hands back a `download.Params` and `pdfHoliday` does the
rest. Four things about it are not obvious:

- **The year string keeps its extension.** The year is parsed from
  `"2026.pdf"`, and `leadingInt` stops at the dot. The hyphen test that makes
  `hebcal-2026-2027.pdf` a *Hebrew* year (5787, the year beginning in the first
  of the two Gregorian years, which is how the year-index pages link it) runs
  on that same string.
- **There is no locale support, deliberately.** Nothing on www.hebcal.com ever
  links a localized holiday calendar: the holiday pages and the year index
  emit `hebcal-<year>.pdf` with at most `?i=on`. These are always English, so
  `parseHolidayPDF` hard-codes `Locale: "en"` and ignores `lg` rather than
  carrying a locale through the renderer for URLs nobody requests.
- **Every link is tagged with its own event's Hebrew year.** The document sets
  no campaign, so each link falls back to `'pdf-' + the event's Hebrew year`. A
  2026 calendar therefore carries both `uc=pdf-5786` and `uc=pdf-5787`
  (`Params.PerEventCampaign`).
- **60 days of `Cache-Control`, and none on a refusal.** The header is set only
  once the URL is accepted, so the 404, 400 and 410 go out uncached; and a
  holiday PDF carries no `Access-Control-Allow-Origin`. That is
  why the two routes have separate error mappings (`writeDownloadError` and
  `writeHolidayError`): the download path's 410 is cacheable and names the
  year, the holiday path's is neither.

### The alternate date is hebcal-go's brief Hebrew date

`download.HebrewDateBrief` draws the day line as
`event.RenderBrief(event.NewHebrewDateEvent(hd), locale)`: the month from the
locale catalog with a typographic apostrophe ("Sh’vat") and the locale's
ordinal ("12. Tewet" where `lg=de` wants it), without the year.

### Response headers

A rendered PDF carries `Cache-Control: public, max-age=1209600, s-maxage=1209600`
(14 days), `Access-Control-Allow-Origin: *` and a weak `ETag`. The response codes divide by whether the Cache-Control
survives: 200 and the out-of-range 410 keep it (the 410 because that year never
comes into range); the no-events 400 drops it, and so does the unknown-location
404, because a missing location may be added later and pinning the 404 in
Varnish for two weeks is worse than a cache miss. `pdfDownload` and
`writeDownloadError` implement that.

**CORS differs by format.** The PDF 200 sends `Access-Control-Allow-Origin: *`
because www.hebcal.com's `print-iframe.ejs` loads the PDF cross-origin from
download.hebcal.com. The `.csv` 200 sends none, and nothing needs a page to
`fetch()` a CSV. (`http.Error`
does not set ACAO on either format's error paths.)

### Locales

Localized `/v4/` calendars translate the Hebrew-month subtitle per locale (es
"Jeshvan", de "Cheschwan"/"Tammus", fr "Tammouz"). The `/holidays/` calendars
take no locale at all (see "The /holidays/ calendars" above).

## Known differences from production

For the PDF calendars, where the bar is that a rendered calendar is
indistinguishable from the one production serves for the same URL:

- **Chanukah candle-lighting order on Saturday night.** On a motzei-Shabbat
  Chanukah day the same rows and times appear, but the "Chanukah: N
  Candles" candle-lighting row is grouped with the day's other timed rows
  at the foot of the cell here, where production places it at the top. Same
  content, an accepted ordering difference — not a missing, extra, or
  merged row.
- **Zmanim differ by up to about a minute**, for the same reason as the
  JSON routes ([json-apis.md](json-apis.md)).
- **Day numbers sit ~3.3pt lower** than www.hebcal.com (and the month title
  ~6pt), a small, uniform vertical offset in the Latin faces; horizontal
  alignment is unaffected. The currently deployed download.hebcal.com
  places them exactly where this service does, so the offset shows up only
  against the newer of the two production builds.
- **A localized `/v4/` alternate date reads `12 Tewet`, not `12. Tewet`.**
  The day line comes from hebcal-go's `hebrewDateEvent.Render()`, which is
  behind `@hebcal/hdate` on the ordinal it writes for locales other than
  English and Spanish. The fix belongs in hebcal-go.
- **Two holidays on one day can be ordered differently.** hebcal-go sorts a
  date's holidays alphabetically; @hebcal/core keeps the order it created
  them in. So a cell holding both Rosh Chodesh Elul and Rosh Hashana
  LaBehemot, or both Erev Purim and Shabbat Zachor, can list them the other
  way round — one or two cells a year, with no row missing, added or
  retimed.
- **An unknown-location `404` is not cached.** hebcal-web lets its 14-day
  `Cache-Control` survive onto the 404; this service omits it there, since
  a location missing today may be added later. The out-of-range `410` and
  the rendered PDF are cached as in production.
