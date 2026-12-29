# hebcal-api

A single Go binary that serves a large subset of the Hebcal.com web APIs
and calendar downloads, replacing the Node.js implementation in
[hebcal-web](https://github.com/hebcal/hebcal-web). It covers JSON and XML APIs, iCalendar, CSV and PDF
calendars, a printable web page, short-link redirects and an MCP server, all
in one process. Much of hebcal-web is not here.

Engineering notes for each area -- behaviour that looks like a bug and is
not, deliberate divergences from hebcal-web, and how parity was measured --
are in [docs/](docs/); [CLAUDE.md](CLAUDE.md) indexes them.

## What it does

### JSON APIs

- [**Hebrew Date Converter**](#hebrew-date-converter) — Gregorian ⇄ Hebrew
  dates (also available as XML and CSV)
- [**Zmanim**](#zmanim) — halachic times. The
  `im=1` mode is the **Assur Melacha** check ("is work prohibited right now")
- [**Shabbat**](#shabbat) — candle-lighting times and Torah portion.
  See also [Torah readings](#torah-readings)
- [**Leyning**](#leyning) (`/leyning`) — every Torah reading of a day or
  range of days, aliyah by aliyah, with the triennial cycle
- [**Jewish calendar**](#jewish-calendar) (`/hebcal?cfg=json|fc|ics|csv|e|e2`) — holidays,
  Torah portions, candle-lighting, daily learning and more for a year, month
  or date range, as classic-API items with their Torah readings
- [**RSS feeds**](#rss-feeds) — `/shabbat?cfg=r`, `/hebcal?cfg=rss`, the
  weekly Torah reading (`/sedrot/*.xml`), today's Hebrew date, Daf Yomi and
  Mishna Yomi (`/etc/*.xml`)
- [**Geolocation**](#geolocation) (`/geo`) — look up a place by id, ZIP
  or legacy city name, or the places nearest to a latitude/longitude
- [**Geo autocomplete**](#geo-autocomplete) (`/complete`) — city/ZIP typeahead

### XML API

- [**Hebrew Date Converter**](#hebrew-date-converter) with `cfg=xml` — the
  one XML API, same data as the JSON converter

### iCalendar feeds (`.ics`)

- [**Holiday feeds**](#holiday-feeds) — the `download.hebcal.com/v4/…ics`
  calendars (and the legacy `/v2/h/`, `/hebcal/index.cgi/` and `/export/`
  spellings): holidays, Torah readings, Omer, candle lighting and the rest,
  subscribable or saved
- [**Yahrzeit + Anniversary feeds**](#icalendar-feeds) — personal calendars
  from legacy URLs that carry the calendar in the URL (`/v2/y/`,
  `/yahrzeit/yahrzeit.cgi/`, `/export/`) and the saved `/v3/<id>/` calendars
  read from MySQL
- [**Zmanim feeds**](#zmanim-feeds) — the `/zmanim`, `/zmanim2` and `/sunrs`
  subscriptions
- [**Static calendars**](#static-calendars) (`/ical/`) — multi-year holiday,
  Torah reading, Hebrew date, Omer, Yizkor and daily-learning feeds, written
  weekly by `cmd/hebcal-static-ical` and served precompressed

### CSV calendars

- [**Holiday CSV**](#pdf-calendars) — the `download.hebcal.com/v4/…csv`
  Outlook-compatible exports of the same calendars as the PDFs
- **Yahrzeit CSV** — one-time exports of the [personal
  calendars](#icalendar-feeds); the [converter](#hebrew-date-converter) and
  [fridge page](#candle-lighting-times-for-a-year) also have CSV forms

### PDF calendars

- [**PDF calendars**](#pdf-calendars) — the `download.hebcal.com/v4/…pdf`
  downloads and
  `www.hebcal.com/holidays/hebcal-<year>.pdf`

### Web pages, redirects and tools

- [**Fridge page**](#candle-lighting-times-for-a-year)
  (`/shabbat/fridge.cgi`) — a printable year of candle-lighting times
- [**Shabbat widgets**](#shabbat-widgets) (`/shabbat?cfg=i|i2|j|j2`) — the
  week's times as HTML or a script for other sites to embed
- [**Short URL redirects**](#short-url-redirects) (`/h/`, `/s/`, `/o/`) —
  www.hebcal.com's short links to holiday, Torah portion and Omer pages
- [**MCP server**](#mcp-server) (`/mcp`) — a Model Context Protocol server
  with eight Hebrew-calendar tools

Date conversions use [hebcal/hdate](https://github.com/hebcal/hdate)
(`FromProlepticGregorian`, matching JavaScript `Date` behavior); holidays,
parshiyot and zmanim come from
[hebcal/hebcal-go](https://github.com/hebcal/hebcal-go) (v0.50.0+), whose
solar calculations are backed by [hebcal/noaa-go](https://github.com/hebcal/noaa-go).

## What it depends on

- **[readings-svc](https://github.com/hebcal/readings-svc)** — a small Node.js
  sidecar, reached over a unix socket, that supplies the eight daily-learning
  series with no Go schedule. Without it a calendar that names one of them
  answers 501/503; everything else works.
- **[hebcal-geoip2](https://github.com/hebcal/hebcal-geoip2)** — a GeoIP
  lookup service, also on a unix socket, used by `/complete` to rank
  suggestions near the caller. Optional: if it is unreachable the service
  logs a warning and carries on.
- **SQLite databases** — `geonames.sqlite3` and `zips.sqlite3`, for location
  resolution (see [Location resolution](#location-resolution)).
- **MySQL** — read-only apart from bookkeeping writes, for the saved Yahrzeit
  calendars at `/v3/<id>/…ics`. Without it only `/v3/` answers 503.

## Endpoints

### Hebrew Date Converter

- `GET|POST|HEAD /converter?…` — Gregorian ⇄ Hebrew date conversion, as the
  website's HTML page ([docs/converter.md](docs/converter.md)), or with
  `cfg=json` or `cfg=xml` as an API. Any other `cfg` is a 400. POST requests are accepted, but any request body is
  ignored; conversion parameters always come from the URL query string.
  - `g2h=1` with `date=YYYY-MM-DD` or `gy`/`gm`/`gd` (+ optional `gs=on`
    for after sunset)
  - `h2g=1` with `hy`/`hm`/`hd` (+ optional `ndays=2..179` for a batch)
  - `start=YYYY-MM-DD&end=YYYY-MM-DD` for a batch of Gregorian dates
    (cfg=json only, truncated to 179 days)
  - `strict=1`, `i=on`, `lg=<lang>`, `callback=<fn>` as documented
  - If no date is given, the request is redirected to the current date: in
    `America/New_York` for the API, where the caller is for the bare
    `/converter` page
- `GET|HEAD /converter/csv?…` — CSV download listing the Gregorian dates
  of the given Hebrew calendar date from 5 years before to 75 years after.
  A request that names no date (no `hd`/`hm`/`hy`, `gd`/`gm`/`gy` or
  `date`) is a 400.

### Zmanim

- `GET|HEAD /zmanim?cfg=json&…` — halachic times for a location and date.
  `cfg=json` is required. Requires the geonames/zips databases (see
  [Location databases](#location-databases)); without them this route
  returns 503 while the other APIs keep working.
  - **Date:** `date=YYYY-MM-DD` for a single day, or
    `start=YYYY-MM-DD&end=YYYY-MM-DD` for a range (capped at 179 days). If
    omitted, "today" in the location's timezone is used.
  - **Location** — one of (see [Location resolution](#location-resolution)):
    `geonameid`, `zip`, `city`, decimal `latitude`+`longitude`+`tzid`, or
    the legacy `ladeg`/`lamin`/`ladir` + `lodeg`/`lomin`/`lodir` form.
  - `ue=1` includes the location's elevation in sunrise/sunset (and the
    times derived from them); the `seaLevelSunrise`/`seaLevelSunset` times
    are only present when elevation is enabled.
  - `sec=1` returns seconds instead of rounding each time to the minute.
  - Times that do not occur on a given day (e.g. no astronomical dawn in
    the polar summer) are returned as `null`.
  - **Molad and Kiddush Levana:** `molad`, `tchilasZmanKidushLevana3Days`,
    `tchilasZmanKidushLevana7Days`, `sofZmanKidushLevanaBetweenMoldos`
    (the Maharil) and `sofZmanKidushLevana15Days` follow the tzeit times,
    each only on the date it falls on and omitted otherwise (in a range,
    each lists just those dates, possibly `{}`). They are reported as
    computed, even in daytime; rounded, the earliest Kiddush Levana times
    round up to the minute and the latest round down.
- `GET|HEAD /zmanim?cfg=json&im=1&…` — **Assur Melacha** check: whether
  melacha (work) is prohibited at a given instant (Shabbat or Yom Tov).
  Same location parameters as above.
  - `dt=<ISO 8601>` selects the instant (a bare `YYYY-MM-DD` is UTC
    midnight; a datetime without a zone is interpreted in the location's
    timezone; a trailing `Z` or `±HH:MM` offset is honored). If `dt` is
    omitted the current time is used and the response is cached for 60s.

### Shabbat

- `GET|HEAD /shabbat?cfg=json&…` — candle-lighting, the weekly Torah
  portion, havdalah and the other events of one Shabbat week for a
  location. `cfg=json` is required (`cfg=r` is the [RSS form](#rss-feeds);
  501 otherwise). `OPTIONS` returns a CORS preflight; other methods return
  `405`. Requires the geonames/zips databases (503 otherwise).
  - **Date** — the week containing the given day, in this order of
    precedence: `dt=YYYY-MM-DD`, `date=YYYY-MM-DD`, `start=YYYY-MM-DD`
    (`end` is accepted but ignored), or `gy`/`gm`/`gd`. With none of
    them, "now" in the location's timezone is used and the response
    expires at the end of Saturday rather than being cached for 7 days.
    The window runs from that day (backing up to Friday when it is a
    Saturday, so last night's candle-lighting is included) through the
    later of the upcoming Saturday or five days ahead.
  - **Location** — the same parameters as `/zmanim` (see
    [Location resolution](#location-resolution)). Defaults to New York
    when none is given.
  - `b=<min>` sets candle-lighting minutes before sunset; `b=0` lights at
    sunset itself. The default is 18, or the local custom in Israel (40 in
    Jerusalem, 30 in Haifa and Zikhron Ya'akov, 20 elsewhere) — which also
    replaces the `b=18` the web form submits when the reader expressed no
    preference.
  - `M=on` or `td=<deg>` ends Shabbat at a solar depression angle
    (default 8.5°) and `m=<min>` at a fixed number of minutes after
    sunset; `m=0` suppresses havdalah entirely. When more than one is
    given, `td` wins over `m`, `M=on` wins over both, and `M=off` picks
    `m` over `td`.
  - `fsd=<deg>` / `fsm=<min>` start minor fasts at a solar depression
    angle or a number of minutes before sunrise (default 16.1°);
    `fed=<deg>` / `fem=<min>` end them at an angle or minutes after sunset
    (default 7.083°, or 15 minutes after sunset in Israel); `tbed=<deg>` /
    `tbem=<min>` do the same for the end of Tish'a B'Av (default 6.45°).
    Degrees must be in (0, 90) and minutes in 1–240, a negative value is
    taken as positive, anything else is ignored, and when both halves of a
    pair are given the degrees win. The PDF calendars carry the same six
    settings in their download token.
  - `ue=on` folds the location's elevation into sunrise and sunset.
  - `i=on` puts a Diaspora location on the Israel schedule (the
    candle-lighting custom still follows the location itself).
  - `molad=on` adds the molad announcement on Shabbat Mevarchim, with the
    exact moment of the conjunction as a UTC `instant`.
  - `yto=on` keeps only the Yom Tov days; a week without one returns an
    empty `items` array.
  - `h12=0` forces a 24-hour clock and `h12=1` a 12-hour one, overriding
    the location's country.
  - `lg=<lang>` translates the event titles (`a=on` is the much older
    spelling of `lg=a`); an unsupported locale returns
    `400 {"error":"Locale 'xx' not found"}`, as hebcal-web does here.
    `hdp=1` adds `heDateParts`.
  - `leyning=off` (or `leyning=0`) omits the Torah readings; see below.
  - `callback=<fn>` wraps the response in a JSONP call. A callback longer
    than 128 characters or that is not a plain dotted identifier is
    ignored, and ordinary JSON is returned.

#### Torah readings

Each non-timed item carries a `leyning` object — the aliyot, `torah`
summary, `haftarah` (plus the `haftarah_sephardic` and `haftarah_chabad`
variants where they differ), `maftir`, and, for a parsha, the `triennial`
cycle:

```json
{"1":"Deuteronomy 11:26-12:10","…":"…","torah":"Deuteronomy 11:26-16:17",
 "haftarah":"Isaiah 54:11-55:5","maftir":"Deuteronomy 16:13-16:17",
 "triennial":{"1":"Deuteronomy 11:26-11:31","…":"…"}}
```

The readings come from [hebcal/leyning](https://github.com/hebcal/leyning),
computed in-process. They depend only on the date and on Israel vs. Diaspora,
and stay English however `lg` is set. `leyning=off` omits them.

#### Shabbat widgets

- `GET|HEAD /shabbat?cfg=i2&…` — the `cfg=json` week as an HTML fragment for
  another site to `fetch()` and insert; `cfg=i` wraps it in a whole document
  for an `<iframe>`, `cfg=j2` is a script that inserts it (for
  `<script async src>`; before the script, or into the element its
  `data-target` names), and the older `cfg=j` writes it with
  `document.write()`. The query is read and cached as for `cfg=json`; `tgt`
  sets the links' `target` (default `_top`), and the `Referer`'s site is the
  links' `utm_source`. Errors are plain text, or for `cfg=j2` a
  `console.error()` script. See
  [docs/shabbat-widgets.md](docs/shabbat-widgets.md).

#### Candle-lighting times for a year

- `GET|HEAD /shabbat/fridge.cgi?geonameid=…&year=…` — www.hebcal.com's
  printable page of a year's candle-lighting times ("for the fridge"). One row for every Shabbat and
  Yom Tov, named for the Torah portion or the holiday, with Havdalah times in
  a column a checkbox reveals.
- `year` is a Hebrew year unless `yt=G`; with no `year` it is the Hebrew year
  in progress, or the next one after 15 Av. Years more than 4 before or 20
  after the current one are `410 Gone`.
- A location is required (`geonameid`, `zip`, `city`, or
  `latitude`/`longitude`/`tzid`); `b`, `m`, `M`, `td`, `ue`, `i` and
  `lg` are read as `/shabbat` reads them. Month abbreviations follow `lg`.
- `cfg=csv` returns the same rows as a CSV download
  (`Date,Parsha,Candles,Havdalah`).
- The page is HTML rendered with `html/template`, and carries a minimal
  `Content-Security-Policy` with a fresh nonce for its one inline script. Errors are plain text.

### Jewish calendar

- `GET|HEAD /hebcal?cfg=json&v=1&…` — the calendar the hebcal.com form
  builds, as classic-API items (`title`, `date`, `hdate`, `category`,
  `leyning`, `link`, `memo`, …). It takes the form's parameters: `year` (or
  `now`) with `yt=G|H` and an optional `month`, or `start`+`end`; holiday
  categories (`maj`, `min`, `mod`, `nx`, `mf`, `ss`), `s` for the weekly
  portion, `o` Omer, `d`/`D` Hebrew dates, the daily-learning codes
  (`dafyomi`/`F`, `myomi`, `dr1`, `dps`, …), a location (`geonameid`, `zip`,
  `city`, `latitude`/`longitude`/`tzid`) with `c`, `b`, `m`/`M`/`td`, `lg`, and
  `leyning=off`, `hdp=1`, `callback` (JSONP). Without `v=1` the form's
  defaults apply; cookies are never read. `mm` (Hebrew-month pages) is
  ignored. The eight daily-learning series with no Go schedule come from
  readings-svc (a 503 when it does not answer).
- The same query with another `cfg`: `fc` is FullCalendar.io event objects
  (`start` and `end` required); `ics` an iCalendar file and `csv` an Outlook
  CSV file, rendered as the download feeds are and saved as
  `hebcal_<year>_<place>.ics|csv` (`ics` holds at most 2,400 events); `e`
  and `e2` are two old embeddable scripts (`DefineEvent(...)` lines, and
  `HEBCAL.eraw2`) covering two years. A year outside 1752-2499 (Hebrew
  5513-6260) is 410 for `ics`, `rss`, `e` and `e2`. `rss` is described
  under [RSS feeds](#rss-feeds). The HTML page (no `cfg`) stays on
  hebcal-web and is 501 here. Any other path beginning
  `/hebcal` (`/hebcal/v3/`, `/hebcal.ics`) is the same API, as on the
  website; `/hebcal/index.cgi/<name>.<ext>` is the download route.

### RSS feeds

RSS 2.0, the guids matching what hebcal-web served (see
[docs/rss.md](docs/rss.md)):

- `GET|HEAD /shabbat?cfg=r&…` — the `/shabbat` week as items, cached like
  `cfg=json`. `pubDate=0` dates every item by the build.
- `GET|HEAD /hebcal?cfg=rss&…` — the [calendar API](#jewish-calendar)'s
  events.
- `GET|HEAD /sedrot/index[-<lang>].xml`, `/sedrot/israel[-<lang>].xml` — the
  week's Torah readings (Diaspora, Israel), expiring when Shabbat ends.
- `GET|HEAD /etc/hdate-<lang>.xml`, `/etc/dafyomi-<lang>.xml`,
  `/etc/myomi-<lang>.xml` — today's Hebrew date, Daf Yomi and Mishna Yomi,
  expiring at midnight New York time.

The dated feeds take `dt=YYYY-MM-DD` (400 if unreadable); an unknown
language in a file name is a 404, and anything else under `/sedrot/` and
`/etc/` is the website's (404 here).

### Leyning

- `GET|HEAD /leyning?cfg=json&…` — the Torah readings of a day or a range of
  days, as JSON. `OPTIONS` returns a CORS preflight; other methods return `405`.
  - `date=YYYY-MM-DD`, or both `start=` and `end=`. A range is cut to 180 days
    after its start. `date` is ignored when `start` or `end` is given.
  - `i=on` — the schedule of Israel rather than the Diaspora (`i=1` is not
    recognized).
  - `triennial=off` — leaves out the triennial cycle's readings, which are
    otherwise on every weekly portion of a range that starts in Hebrew year 5745
    or later.

`items` has one entry for each reading, so a fast day has two and an ordinary
Sunday none. Its `type` is `shabbat`, `holiday` or `weekday`; the aliyot are in
`fullkriyah`, or `weekday` on an ordinary Monday or Thursday. A passage is
`{"k":book,"b":begin,"e":end,"v":verses}`. `haft`, `seph`, `chabad` and `triHaft`
are one passage or a list of them. A missing or unreadable parameter is `400`.
See [docs/torah-readings.md](docs/torah-readings.md#the-leyning-api).

### Geolocation

- `GET|HEAD /geo?…` — look up a place in the location databases and
  return it as JSON. `OPTIONS` returns a CORS preflight; other methods
  return `405`. Requires the geonames/zips databases (503 otherwise).
  - `geonameid=`, `zip=` (or a ZIP code in `city-typeahead=`) or a legacy
    `city=` (see [Location resolution](#location-resolution)) returns one
    object, the raw `@hebcal/core` Location shape:

    ```json
    {"latitude":31.76904,"longitude":35.21633,"locationName":"Jerusalem, Israel","timeZoneId":"Asia/Jerusalem","elevation":786,"il":true,"cc":"IL","geoid":281184,"admin1":"Jerusalem District","geo":"geoname","population":801000,"asciiname":"Jerusalem","geonameid":281184}
    ```

    An unknown `geonameid`/`zip`/`city` returns `404`, and a malformed ZIP
    code `400`.
  - `latitude=` and `longitude=` return a JSON **array** of the `n=` places
    (default 3, `1`–`10`) with a population of at least 1000 nearest to
    the point, nearest first. Each is the object above plus `distanceKm`,
    the great-circle distance rounded to 10 m. A bad coordinate or `n`
    returns `400`. The search uses the `geoname_rtree` table of
    `geonames.sqlite3` (@hebcal/geo-sqlite 7.1.0 and later); with a database
    built before it, this form returns `503` and the others still work.
    `tzid`, `elev` and the legacy `ladeg`/`lamin` form are not accepted
    here.
  - Anything else -- no location, or a place name in `q=`, which is
    `/complete`'s parameter -- returns `400`. A named place wins over
    coordinates when a request has both. Parameters with no bearing on the
    location (`cfg=json`, `M=on`) are ignored.

  This differs from the trimmed `location` object embedded in the `/zmanim`
  and `/shabbat` responses (different key names, and it always includes
  `elevation`, `il`, `geoid` and `population`).

### Geo autocomplete

- `GET /complete?q=<prefix>` (also `/complete.php`) — city and US-ZIP
  typeahead. Returns a JSON
  array of up to 12 matches, each with a country-flag emoji. A leading
  digit is treated as a ZIP code (exact 5-digit or numeric prefix);
  otherwise both the geonames and US-ZIP full-text indexes are searched,
  merged (GeoNames winning ties), and sorted by population.
  - `g=on` (or `g=1`) additionally returns
    `latitude`/`longitude`/`timezone`/`population`, plus `elevation` when it
    is positive (both ZIP and geoname results; this is not something
    @hebcal/geo-sqlite ever returned).
  - An empty `q` or no matches returns `404 {"error":"Not Found"}`.
  - Responses are cached for 3 days with a weak `ETag`.

  ```json
  [{"id":281184,"value":"Jerusalem, Israel","admin1":"Jerusalem District","country":"Israel","cc":"IL","geo":"geoname","asciiname":"Jerusalem","flag":"🇮🇱"}]
  ```

  The full-text queries use SQLite FTS5, so the `mattn/go-sqlite3` driver
  must be built with the `sqlite_fts5` tag (the `Makefile` and CI already
  pass `-tags sqlite_fts5`).

### PDF calendars

Each calendar is US Letter, landscape, one Gregorian or Hebrew month per
page, with holidays, candle-lighting and Havdalah times, Torah readings,
daily-learning schedules, the Omer, alternate (Hebrew or Gregorian) dates,
and tracked links over every event. Hebrew and other right-to-left text is
laid out with real Unicode bidi and OpenType shaping, and event titles are
available in 13 locales. The fonts are compiled into the binary (see
[Fonts](#fonts)).

- `GET|HEAD /v4/<base64>/<filename>.pdf` — render a calendar. The
  `<base64>` segment is a `Download` protobuf message (defined in
  `pkg/downloadpb/download.proto`, shared with hebcal-web) carrying the
  calendar options: year or month range, location, event categories,
  locale, candle-lighting and Havdalah preferences, daily-learning series,
  and so on. These URLs are produced by the hebcal.com download form. A
  request whose options select no events returns `400`; an unknown location
  returns `404`; a year outside the supported range returns `410`. A
  rendered PDF is served with a 14-day `Cache-Control` and a weak `ETag`; a
  conditional request whose `If-None-Match` still matches gets `304 Not
  Modified`.
- `GET|HEAD /v4/<base64>/<filename>.csv` — the same calendar as an
  Outlook-compatible CSV file: a header row and one row per event (subject,
  start and end date and time, all-day flag, description, "show time as",
  location), UTF-8 with a byte order mark and CRLF line endings. A download
  that names no number of years spans several — 7 by default, fewer as the
  options add events per year — where a PDF draws one. It shares the PDF's
  status codes and headers, plus a `Content-Disposition` naming the file,
  except that a calendar with no events is a header row rather than a `400`.
  The legacy `/v2/h/<base64>/<filename>.csv` and
  `/hebcal/index.cgi/<filename>.csv?<query>` forms are served the same way.
- `GET|HEAD /v2/h/<base64>/<filename>.pdf` (or `.csv`) — the same calendar from the
  older URL form, still linked from a decade of pages and still crawled.
  Here the `<base64>` segment is a query string rather than a protobuf
  (`v=1&geonameid=5128581&year=2026&c=on&…`). hebcal-web answers these with
  a `301` to the `/v4/` form; this service converts the query string to the
  same `Download` message that redirect would have carried and renders it,
  so the response is a `200` with the identical calendar and headers. Two
  location forms `downloadHref2()` has no branch for — a legacy `city=`
  identifier and the `ladeg`/`lamin`/`ladir` degrees-and-minutes form — are
  resolved rather than dropped, which is what these URLs rendered before
  hebcal-web's redirect was added. Only
  `.pdf`, `.csv` and `.ics` under `/v2/h/` are served, and a URL with no `v=`
  gets `404`. (The Yahrzeit calendars
  under `/v2/y/` are served; see [iCalendar feeds](#icalendar-feeds).)
- `GET|HEAD /holidays/hebcal-<year>.pdf` — render a year of Jewish
  holidays, the calendar www.hebcal.com links from its holiday pages. A
  year of 3761 or more is a Hebrew year, as is the Gregorian-span form the
  year-index pages use, `hebcal-2026-2027.pdf`; anything smaller is a
  Gregorian year. `?i=on` selects the Israel schedule, and that is the only
  parameter: these calendars are always English, as every link to them on
  the website is. Every day carries its Hebrew date, and there are no
  candle-lighting times, since they have no location. A URL that is not a
  holiday calendar returns `404`, a year outside 1..32000 returns `400`,
  and a year with no calendar returns `410`. A rendered PDF is served with
  a 60-day `Cache-Control` — four times the download path's, since these
  depend on nothing but the year — and the same weak `ETag` and `304`
  handling. Nothing else under `/holidays/` belongs to this service: the
  HTML pages there are still hebcal-web's, and this route answers them
  `404`.

#### Daily learning

hebcal-web offers 21 daily-learning series. Thirteen of them — Daf Yomi,
Mishna Yomi, Nach Yomi, the two Yerushalmi editions, Perek Yomi,
Daf-a-Week, 929, Psalms, the two Rambam schedules, Tanakh Yomi and Pirkei
Avot — are generated in-process by
[hebcal/learning](https://github.com/hebcal/learning). The remaining eight —
Sefer HaMitzvot, Kitzur Shulchan Arukh, Arukh HaShulchan, Amud HaYomi
(Dirshu), Daf HaHalacha (Dirshu), Chofetz Chaim, Shemirat HaLashon and
Tanya Yomi — are fetched from the
[readings-svc](https://github.com/hebcal/readings-svc) sidecar's
`/learning` endpoint and merged into the calendar, so every series still
renders. Each learning row links to its source on Sefaria (or
dafyomi.org).

`-readings` (or `READINGS_SOCKET`, default
`/run/hebcal/readings-svc.sock`) is the sidecar's unix domain socket.

Neither failure mode serves a calendar quietly missing rows the reader
asked for; both name the missing series in an `X-Unsupported-Series`
header (which the access log records as `unsupported`):

- **501** when `-readings` is empty — this build cannot render
  those series and retrying will not help (unreachable in the default
  configuration).
- **503**, with `Retry-After`, when a configured readings-svc does not
  answer — transient, and worth retrying.

#### Fonts

The calendars are drawn with the Source Sans 3 (3.052) and Adobe Hebrew families,
checked into this repository under `fonts/` and compiled into the binary
with `go:embed` (`fonts/embed.go`), so there is nothing to install and no
way to run without them. They are parsed once and shared by every request;
only the per-document embedded instances are rebuilt. Because the fonts are
part of the build, a rendered calendar depends only on its URL and the
release -- which is what the PDF routes' `ETag` assumes -- and changing a
font means shipping a new release.

### iCalendar feeds

The personal **Yahrzeit + Anniversary** calendars of download.hebcal.com, as
subscribable `.ics` feeds:

- `GET|HEAD /v3/<id>/<filename>.ics` -- a saved calendar, read from MySQL by
  its 26-character id (see below)
- `GET|HEAD /v2/y/<base64 query string>/<filename>.ics`
- `GET|HEAD /yahrzeit/yahrzeit.cgi/<filename>.ics?<query>`
- `GET|HEAD /export/[<dir>/]<filename>.ics?<query>` when the query names a
  personal calendar (`v=yahrzeit`, or no `v=` and a first entry's date)

The query string may separate its parameters with `&` or `;`, and may be
percent-encoded a second time; all are served in place with a `200`.

Each of those URLs also serves a one-time **`.csv`** export with the same
filename ending in `.csv` instead of `.ics`: every observance in the range, no
reminder events, in the same Outlook-compatible format as the holiday CSV
calendars (`euro` for day/month/year dates).

Each numbered entry is `n1` (name), `t1` (Yahrzeit, Birthday, Anniversary or
Other), `y1`/`m1`/`d1` (Gregorian date) and `s1=on` (after sunset). Calendar
options: `years` (2-50, default 20), `hebdate=on` (Hebrew date in the title),
`yizkor=on`, `i=on` (Israel), `yrem=0` (no day-before Yahrzeit reminders),
`an=off` (no anniversary numbers), `dl=1` (one-time download rather than a
subscription), `emoji=0`, `color`.

Output is byte-identical to hebcal-web's for the same URL on the same day,
event UIDs included, so a subscriber sees no duplicate events when a feed moves
here. Feeds sent to Google Calendar's importer pin the reminder events to a
time zone and embed its `VTIMEZONE`, read from the vzic-generated files under
`-zoneinfo` (default `/var/www/zoneinfo`).

A saved calendar's parameters are a JSON object in the `yahrzeit` table of the
site's MySQL database; the URL's own query string overrides them (`?yrem=0`,
`?dl=1`). The connection comes from the `hebcal.mysql.host`, `port`, `user`,
`password` and `dbname` keys of `-ini` (default `/etc/hebcal-dot-com.ini`, or
`HEBCAL_INI`). An unknown id is `404`; with no file, no keys, or a database
that does not answer, `/v3/` is `503` with `Retry-After` and everything else
keeps working. Each fetch -- `304`s included -- records an access time and, the
first time, marks the calendar downloaded, on a background worker that never
delays the response.

#### Holiday feeds

The calendar the website's download page builds, as an `.ics` file:

- `GET|HEAD /v4/<base64 protobuf>/<filename>.ics` -- the current URL form, the
  same payload the PDF and CSV downloads carry
- `GET|HEAD /v2/h/<base64 query string>/<filename>.ics` -- the legacy form
- `GET|HEAD /hebcal/index.cgi/<filename>.ics?v=1&<query>` and
  `/export/[<dir>/]<filename>.ics?v=1&<query>` -- the classic query string (`;`
  separators and double-encoded queries included)

A request without `subscribe` is a file to save (`Content-Disposition:
attachment`); with it, a subscription that names itself ("Hebcal Diaspora")
instead of by its years. Over 2399 events a subscription is cut to what is
recent or to come and ends with a notice. `title`, `caldesc`, `color`,
`relcalid`, `publishedTTL`, `emoji` and `utm_source`/`utm_medium`/`utm_campaign`
may be added to any form's query string. The calendar's time zone and its
`VTIMEZONE` (from `-zoneinfo`) are included when it has a location. A calendar
with nothing in it is a `200` holding one placeholder event, good for a day.

Output is byte-identical to hebcal-web's for the same URL, UIDs and
descriptions included, apart from the `/h/<year>/<id>` holiday links, a minute
in the odd time computed from the sun and Rosh Hashana's year, which is
gematriya in Hebrew; see
[docs/holiday-feeds.md](docs/holiday-feeds.md) for the full list. To check a change, `tools/ics-sweep.sh` renders a list of URLs
in all three forms against a local hebcal-web and diffs them (see
`tools/README.md`).

#### Zmanim feeds

download.hebcal.com's halachic-times subscriptions, for any location the
`/zmanim` API accepts (see [Location resolution](#location-resolution)):

- `GET|HEAD /zmanim?<location>` -- every zman as a timed
  event, from yesterday to 60 days ahead. With `cfg=json` the same path is the
  JSON API instead.
- `GET|HEAD /zmanim2?<location>` -- one all-day event per day
  for 90 days, titled with the Hebrew date, listing that day's times
- `GET|HEAD /sunrs?<location>` -- sunrise and sunset for a
  year

`lg` translates the titles (`lg=he`, `lg=a`, ...). "Today" is the date in the
location's time zone; the response is cacheable for a week, and its ETag covers
that date. No location is `400`, an unknown one `404`, and a location where the
sun neither rises nor sets in the whole range `400`. Output matches hebcal-web's
for the same URL on the same day, UIDs included, but for the occasional
one-minute zmanim difference (see [docs/zmanim-feeds.md](docs/zmanim-feeds.md)).

#### Static calendars

- `GET|HEAD /ical/<name>.ics`, `/ical/<name>.csv` -- the files in the
  `ical/` subdirectory of `-docroot` (default `/var/www/html`, or
  `DOCUMENT_ROOT`), the directory static files are served from

When the client accepts brotli and `<name>.ics.br` exists, that copy is sent
as is with `Content-Encoding: br`; failing that `<name>.ics.gz` for gzip;
otherwise the file itself, compressed on the fly like any other response.
`Last-Modified` is the modification time of the file sent, and an
`If-Modified-Since` no earlier than it is answered `304`. Responses are
cacheable for 7 days; a missing file is `404` with no caching. Only a plain
file name is served: no subdirectories and no dot files.

#### Other static files

- `GET|HEAD /<path>` -- any path no route claims is the file of that name
  under `-docroot`, subdirectories included

Served the same way as the static calendars (precompressed copies,
`Last-Modified`, `304`), but cacheable for one day. There are no directory
listings or index files: a directory is `404`. A route always wins over a
file, so nothing in the document root can replace `/robots.txt`, say, or
anything beginning `/hebcal`.

The files are written by **`hebcal-static-ical`**, which `gen-static-ical.sh`
runs weekly (it also fetches the Chabad special-dates calendar from this
service's own `/v3/` route):

```bash
hebcal-static-ical -dir ical -readings /run/hebcal/readings-svc.sock
```

It writes every feed in `staticcal.Feeds` plus Kindness a Day, each as `.ics`
and `.csv`, every file stamped with the minute the run started (its `DTSTAMP`
and its mtime), and deletes any old `.br` and `.gz` copies of each file it
writes. Flags: `-dir`, `-readings`, `-only <name>`, `-today YYYY-MM-DD`,
`-quiet`, `-verbose`. readings-svc supplies the daily-learning series hebcal-go
has no schedule for (`/learning`); a feed that fails is reported and keeps its
previous files, and the command exits non-zero. The `.ics` files are
byte-identical to hebcal-web's for the same day, UIDs included, except for the
`/h/<year>/<id>` holiday links; the `.csv` files use this service's CSV format.

The `.br` and `.gz` copies are made by `gen-static-ical.sh`, which needs the
`brotli` and `gzip` commands. Compressing inside the command cost hundreds of
MiB of memory (see [docs/static-ical.md](docs/static-ical.md)). The script
empties `ical/` before generating, so a feed that fails has no files there
afterwards.

### Short URL redirects

- `GET /h/<year>/<id>` — `302` to a holiday's page for Hebrew year `<year>`,
  e.g. `/h/5787/0f` → `/holidays/chanukah-2026`. `<id>` is two hex digits, from
  the table in `internal/service/download/holidayid.go`. `i=on` selects the
  Israel schedule, and is added for a holiday observed only in Israel. An `<id>`
  that is not two hex digits is `400`, a holiday that does not occur that year
  `404`, a year outside 5513–6260 `410`. Every feed links to holidays this way.
- `GET /h/<slug>`, `/o/<path>` — `302` to `https://www.hebcal.com/holidays/<slug>`
  or `/omer/<path>`, with the query string carried over.
- `GET /s/<year>/<num>` — `302` to the Torah portion page for the Shabbat that
  portion number (Bereshit = 1) is read in Hebrew year `<year>`, e.g.
  `/s/5786/12` → `/sedrot/vayechi-20260103`. A year ending in `i` selects the
  Israel schedule (and adds `i=on`); a number ending in `d` names a doubled
  portion by its first half (`22d` → Vayakhel-Pekudei). An invalid number is
  `400`, a portion not read on its own that year `404`, a year outside
  3860–6759 `410`. A non-numeric `/s/<slug>` redirects to `/sedrot/<slug>`.

All three expand the short tracking parameters: `uc` → `utm_campaign` (a
`pdf-` campaign implies `utm_source=pdf&utm_medium=document`, an `ical-` one
`js`/`icalendar`), `us` → `utm_source`, `um` → `utm_medium`. A missing source
falls back to the referring site's hostname, then `redir`. Redirects are
cacheable for a day; only `GET` and `HEAD` are accepted (`405` otherwise).

### MCP server

- `POST /mcp` — a stateless [Model Context Protocol](https://modelcontextprotocol.io)
  server (streamable-HTTP transport), served at `www.hebcal.com/mcp`, using the official
  [`modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk).
  It exposes eight tools: `convert-gregorian-to-hebrew`,
  `convert-hebrew-to-gregorian`, `yahrzeit`, `torah-portion`,
  `jewish-holidays-year`, `daf-yomi`, `shabbat-times`, and `zmanim` (one
  day's halachic times, the same list the `/zmanim2` feed gives). All compute
  in-process. `GET` and `DELETE` return `405`.

### Operational

- `GET /ping` — health check. Serves the contents of `/var/www/html/ping`
  (override with `-pingfile`) as `text/plain`, the same file hebcal-web
  serves; returns 404 when the file is absent, so removing it takes the
  host out of load-balancer rotation.
- `GET /metrics` — Prometheus metrics, including `http_requests_total`,
  `mcp_tool_errors_total`, `cache_*` for the LRU caches and `readings_request_duration_seconds` for
  calls to readings-svc; see
  [docs/load-testing.md](docs/load-testing.md#sizing-the-lru-caches).
- `-pprof-addr 127.0.0.1:6060` starts `net/http/pprof` on a separate,
  loopback-only listener (off by default); see
  [docs/load-testing.md](docs/load-testing.md).

## Location resolution

The `/zmanim` API accepts the same location parameters as hebcal-web, in
this order of precedence:

1. `geonameid=<id>` — a [GeoNames](https://www.geonames.org/) numeric id.
2. `zip=<5-digit>` — a US ZIP code.
3. `city=<id>` — a legacy Hebcal city identifier (e.g. `GB-London`).
4. `latitude=<deg>&longitude=<deg>&tzid=<IANA tz>` — decimal degrees, with
   south/west expressed as negative numbers. `elev=<meters>` is optional
   (used only with `ue=1`), and `i=on` selects the Israel schedule.
5. `ladeg`/`lamin`/`ladir` + `lodeg`/`lomin`/`lodir` — the legacy
   degree/minute/direction form, where south/west are positive magnitudes
   with a direction letter (`s`/`w`). A legacy `tz`/`dst` pair is mapped to
   an IANA timezone when `tzid` is absent.

Unlike hebcal-web, this service does **not** guess a timezone from
latitude/longitude shape data, so `tzid` (or a resolvable `tz`/`dst`) is
required for the positional forms. GeoIP-based location is also out of
scope.

### Location databases

Location resolution reads two prebuilt SQLite databases,
`geonames.sqlite3` and `zips.sqlite3`, produced by
[@hebcal/geo-sqlite](https://github.com/hebcal/geo-sqlite). Their paths
default to the working directory and can be set with the `-zips-db` /
`-geonames-db` flags or the `ZIPS_DB` / `GEONAMES_DB` environment
variables. Small sample databases used by the tests live in `testdata/`.

`geonames.sqlite3` must have the `legacy_city` table (the `city=` names of
old Hebcal URLs, keyed by the lowercased name without spaces, apostrophes or
`+`), which geo-sqlite builds from its `src/city2geonameid.json` -- the one
copy of that list. A database without it is refused at startup, and a
replacement without it is not reloaded. To change a legacy name, edit that
JSON in geo-sqlite and rebuild the database; no release here is needed. The
test database's copy of the table was taken from a full `download-and-make-dbs`
build: after a change, copy the table from a new build into
`internal/handler/testdata/geonames.sqlite3` again.

`geoname_rtree` (geo-sqlite 7.1.0 and later) is an R*Tree of the places
with a population of at least 1000, one point each, and is what `/geo`
searches for the places nearest a latitude/longitude (`geodb.Nearest`). It
is optional: a database without it opens and serves everything else, and
only that search answers `503`. The test database's copy was built with
geo-sqlite's own `CREATE VIRTUAL TABLE`/`INSERT … WHERE population >= 1000`
over the fixture's `geoname` table; rebuild it the same way if `geoname`
changes there. `geodb.Nearest` doubles its search radius from 25 km until
enough places lie inside the circle (a box corner can hold a place farther
away than one just outside its edge), and `TestNearestMatchesBruteForce`
checks it against a scan of the whole table, poles and ±180° included.

## Caching and compression

Responses include weak `ETag` validators (FNV-1a),
appropriate `Cache-Control` or `Expires` headers, CORS headers, and
dynamic brotli or gzip compression (brotli preferred) for bodies larger
than 512 bytes — a threshold chosen empirically: multi-day batches and
event-heavy XML just above it shrink 40–60%, while typical single-date
JSON below it saves almost nothing (see `TestThresholdExperiment`).

Zmanim caching mirrors hebcal-web: a single live date expires at the next
local midnight; an explicit date or range is cached for 30 days with an
`ETag`; the live Assur Melacha check is cached for 60 seconds.

## Package layout

The service follows the standard Go microservice layout: `cmd` wires
dependencies and starts the listener, `internal` holds the application, and
`pkg` holds the two pieces that are useful on their own.

```
cmd/hebcal-api/          main: config, logger, data sources, HTTP listener
cmd/hebcal-static-ical/  weekly generator of the static /ical/ calendars
cmd/hebcal-replay/       replays an access log against a test server, with its
                         original timing (docs/load-testing.md)
internal/
  config/                flag/env configuration and build metadata
  handler/               transport layer: one file per route, plus the mux
  service/               business logic, one package per route
    converter/             /converter parsing, the HTML page, JSON/XML/CSV
    zmanim/                /zmanim halachic times and date resolution, and
                           the /zmanim, /zmanim2 and /sunrs iCalendar feeds
    shabbat/               /shabbat calendar, candle options, item rendering
    hebcalapi/             /hebcal?cfg=json: form options and classic-API items
    fridge/                /shabbat/fridge.cgi: a year of candle-lighting
                           times as an HTML page (html/template) or CSV
    complete/              /complete result serialization
    location/              query -> location, and the two location JSON shapes
    download/              download URLs (/v4/, /v2/h/, CGI) -> protobuf ->
                           options -> events, shared by pdf/ and csv/
    pdf/                   /v4/ and /v2/ PDF calendars: cells, page layout,
                           shaping, fonts, links
    holidaypdf/            /holidays/hebcal-<year>.pdf URL parsing
    csv/                   /v4/ CSV calendars: rows and their descriptions
    yahrzeit/              Yahrzeit + Anniversary iCalendar feeds: URL shapes,
                           events, titles and descriptions
    ical/                  holiday-calendar event -> VEVENT: title, emoji,
                           category, description, UID; and the /v4/ holiday
                           feeds: titles and limits
    torahreading/          an event's Torah reading: the APIs' leyning object
                           and the feeds' text; and the /leyning items
    staticcal/             the static /ical/ calendars and their feed list
  repository/
    readings/              client for the readings-svc sidecar (/learning)
                           over its unix domain socket
    yahrzeitdb/            MySQL reader for the saved Yahrzeit calendars
                           (/v3/), with its fire-and-forget access writes
  model/                 domain layer: dates, locales, errors
  httpx/                 shared transport utilities: ETag, CORS, content types,
                         error rendering, compression/metrics/logging middleware
  jsutil/                JavaScript-compatibility helpers (parseInt,
                         JSON.stringify, ordered objects, query conventions)
  logger/                pino-compatible JSON access log
  webconfig/             hebcal-web's dailyLearningConfig.json and
                         staticCalendars.json, embedded verbatim: the source
                         of every daily-learning series and static feed; and
                         the asset names and critical CSS of its pages
pkg/
  geodb/                 SQLite geonames/zips reader and geographic typeahead
  lrucache/              LRU cache with Prometheus hit/miss/eviction counters
  geoip/                 client for the geoip2 unix-socket lookup service
  downloadpb/            the Download protobuf a /v4/ URL carries, shared
                         with hebcal-web
  icalendar/             RFC 5545 writer: VEVENT/VALARM/VTIMEZONE, line
                         folding
tools/                   porting tools: PDF comparison, width measurement,
                         locale and URL dumps (not part of the build)
```

`pkg/geodb`, `pkg/geoip` and `pkg/downloadpb` depend only on their own
third-party libraries
(`geodb` also on `pkg/lrucache`), never on `internal`, so either can be reused by another program or split out
into its own module without untangling anything first. `geodb` carries the
US state-name table and reads the legacy `city=` names from the geonames
database's `legacy_city` table, so it needs no data files beyond the two
SQLite databases.

The dependency direction is one-way: `handler` → `service` → `repository`,
`model`, `pkg`. Nothing in `service` writes to an `http.ResponseWriter` —
the handlers own status codes, headers, and cache validators, and the
services return values.

## Build and test

Requires Go >= 1.24 and **cgo** (a C compiler), because the location
lookups use the cgo-based `github.com/mattn/go-sqlite3` driver. The driver
must be built with the `sqlite_fts5` tag so the `/complete` full-text
queries work; the `Makefile` targets pass it for you.

```bash
make build     # builds ./hebcal-api (CGO_ENABLED=1) and ./hebcal-static-ical
make test      # checks gofmt, then runs the unit tests
make vet       # go vet
make fmt       # gofmt -w .
make sync-webconfig   # copy hebcal-web's calendar JSON and asset names into internal/webconfig
make check-webconfig  # fail if those copies differ from ../hebcal-web
```

The daily-learning series and the static `/ical/` feeds are configured by
hebcal-web's `src/dailyLearningConfig.json` and `src/staticCalendars.json`,
which this binary embeds. To change them, edit hebcal-web's files, run
`make sync-webconfig` (`WEB_DIR=` if hebcal-web is not at `../hebcal-web`),
`make test`, and commit the copies; no Go code lists the series. Do the same
when hebcal-web's `package.json` names a new `mainCss` or `sprite`: the
converter page links to them.

If you invoke `go` directly rather than through the `Makefile`, add the
tag yourself, e.g. `go test -tags sqlite_fts5 ./...`.

The tests that render a calendar use the embedded fonts, so they always run.

## Run

```bash
./hebcal-api                      # listens on :8082, logs to stdout
./hebcal-api -port 8082 -logfile /var/log/hebcal/api.log \
    -zips-db /var/lib/hebcal/zips.sqlite3 \
    -geonames-db /var/lib/hebcal/geonames.sqlite3 \
    -readings /run/hebcal/readings-svc.sock
```

The port defaults to `8082` (or the `PORT` environment variable); the
access log defaults to stdout (pass `-logfile <path>`). The geonames/zips
database paths default to the working directory (see
[Location databases](#location-databases)). Eight of the daily-learning
series need readings-svc listening on `-readings` (or `READINGS_SOCKET`),
and the saved Yahrzeit
calendars need MySQL settings in `-ini` (see [iCalendar feeds](#icalendar-feeds)).

Access logs are pino-compatible JSON lines, e.g.:

```json
{"level":30,"time":1783224620662,"pid":46493,"hostname":"w44","status":200,"length":217,"duration":1,"ip":"1.2.3.4","method":"GET","url":"/converter?cfg=json&gy=2026&gm=7&gd=4&g2h=1","ua":"curl/8.5.0"}
```

Sending `SIGUSR1` (or `SIGHUP`) makes the server close and reopen the
access log file, for use with logrotate.

## Deploy (Debian 13)

```bash
sudo make install       # installs binary, systemd unit, logrotate config
sudo systemctl start hebcal-api
```

`make install` installs the binaries (`hebcal-api` and `hebcal-static-ical`) to `/usr/local/bin`, the systemd unit
to `/etc/systemd/system/hebcal-api.service`, and the logrotate drop-in to
`/etc/logrotate.d/hebcal-api`. The service runs as `www-data` and writes
its access log to `/var/log/hebcal/api.log` (same directory hebcal-web
uses), rotated daily; logrotate signals the service with `SIGUSR1` to
reopen the file after rotation.

Varnish routes all of download.hebcal.com, and the API, MCP and
`www.hebcal.com/holidays/hebcal-*.pdf` URLs of www.hebcal.com, to port 8082.
No Node.js backend remains.
