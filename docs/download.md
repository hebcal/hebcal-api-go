# The download pipeline

`internal/service/download`: everything the PDF, CSV and holiday iCalendar feeds share up to the event list -- decoding the three URL shapes into the `Download` protobuf, resolving it into `download.Params` / `hebcal.Options`, generating and filtering events, and tracked links.

## Holiday filtering goes by category, not by flag

Purim, Erev Purim and Chanukah carry `MinorHoliday`, exactly like Tu BiShvat
and Rosh Hashana LaBehemot. A calendar asking only for major holidays keeps the
first three and drops the last two, which no reading of the flags explains.

The category scheme files those three as `["holiday", "major"]`, and the filter
tests the category rather than the flag. `eventCategories()` and `keepEvent()`
in `events.go` implement both halves; filtering on `MinorHoliday` directly
loses Purim and Chanukah from a major-only calendar.

## The legacy /v2/ URL is a query string, not a protobuf

`/v2/h/<base64>/<name>.pdf` is the download URL hebcal.com emitted before the
protobuf one, and crawlers still ask for it daily. Its base64 decodes to a
plain query string (`v=1&geonameid=3584003&m=50&year=2021&c=1&…`), not to a
`Download` message.

`v2.go` converts that query string into the `Download` message and hands it to
`ParamsFromMessage` — so from `download.Decode` onward a `/v2/` request *is* a
`/v4/` request, there is no second decoding path to keep in step, and the
answer is a 200 rendered in one hop. The sample URLs in `v2_test.go` pin the
payloads.

**Two location forms are resolved that a plain conversion would drop**: a
legacy `city=` identifier ("GB-London") and the degrees/minutes
`ladeg`/`lamin`/`ladir` form. Without them the calendar would carry no
location -- and, since a location implies candle-lighting, come out titled
"Hebcal Diaspora" with no times. `applyV2Location` handles both. The legacy
city name rides in the protobuf's `cityName` (otherwise unused for a legacy
URL) and is resolved by the `LookupLegacyCity` branch `applyLocation` already
had; the degrees/minutes form goes through `location.FromLegacyLatLong`, which
covers the range checks, the legacy numeric-timezone mapping and the
"40°42′N 74°0′W America/New_York" city name.

Two details of that: the legacy city name is a lookup key rather than a label,
so `applyLocation` clears `Params.CityName` and lets the resolved location name
the calendar ("Hebcal Melbourne 2026", not "Hebcal AU-Melbourne 2026"); and the
coordinates in the rendered name are one arc-minute below the input
(`31°46′` in, `31°45′` drawn), which is `makeGeoCityName`'s own floating-point
truncation -- `60 * (31.766666666666666 - 31)` is `45.99999999999994` in any
IEEE-754 double.

**Two very old parameters are read the way the feeds read them.** A
`city-typeahead` that is a ZIP code -- five digits, or a label ending in a
space and five digits when `zip` is empty -- is the location unless a
geonameid is given, whatever `geo` says: the form submitted such URLs with
`geo=none` or `geo=geoname&geonameid=`, and `typeaheadZip` turns them into
`geo=zip` before `normalize` so the ZIP and its `b`/`m` survive. And `a=on`
(or `a=1`) with no `lg` is `lg=a`, Ashkenazi transliterations. Both are
`getLocationFromQuery` / `makeHebcalOptions` behaviour that `downloadHref2`
never needed, since the website's form never produced them; about 200 of the
legacy feed URLs crawled from production carry one or the other.

Three things about the rest of the conversion look wrong and are not:

- **`euro` and `subscribe` are bare truthiness tests, `h12` an off-test.**
  Every non-empty string counts as set, so `euro=0` sets euro while `h12=0`
  does not set 12-hour. The three cannot share one helper; `v2Query` has `on`,
  `off` and `truthy` for that reason.
- **A URL that names no Havdalah rule means tzeit.** An absent `m` reads as
  null, which together with `M=on`, a `td=`, and a bare `M=off` all land on
  `havdalahTzeit`.
- **Sedrot has no line of its own.** It arrives through the daily-learning
  mapping, whose last entry maps the `s` parameter to the protobuf's `sedrot`.
  That mapping is one more copy of the one named in [daily-learning.md](daily-learning.md).

**Location precedence is spelled out twice.** `location.FromQuery` (the JSON
routes) and `applyV2Location` (every download URL, which produces a protobuf
rather than a `geodb.Location`) both pick geonameid, ZIP, `city`, decimal
lat/long, then degrees/minutes, in that order; they must agree. In particular
`geo=pos` says nothing by itself -- an old form's degrees/minutes URL carries
it too -- so the decimal branch needs `latitude` *and* `longitude`, as
`FromQuery` does. The degrees/minutes arithmetic and the name it gives live
once, in `location.FromLegacyLatLong`.

Two encodings deliberately differ from what hebcal.com itself writes, neither
observable in the rendered calendar: protobuf field order (Go writes `oneof`
fields last), and `start`/`end`, which travel as the ISO string the message can
also carry rather than as a number — the same date, without a trip through
the server's local timezone.

The message accepts `start`/`end` in three forms, one `oneof` each: the ISO
string (`start_str`/`end_str`), Unix seconds at UTC midnight (`start`/`end`),
and a proleptic Gregorian R.D. day number (`start_rd`/`end_rd`, `uint32`, 1 =
0001-01-01), the most compact. `startDate`/`endDate` in params.go turn any of
them into the ISO string; a zero number counts as unset.

Only `/v2/h/` and only `.pdf`, `.csv` and `.ics` are ours on this path (an
`.ics` is a holiday feed, [holiday-feeds.md](holiday-feeds.md)), and a URL with no `v=` is 404. A URL whose
`v=` names a Yahrzeit calendar never reaches this code: it is served by
`yahrzeitDownload` (see [yahrzeit.md](yahrzeit.md)), which answers a `.pdf` 404 and
serves a `.csv` as the Yahrzeit CSV export.

## The classic /hebcal/index.cgi/ URL is a query string in two encodings

`/hebcal/index.cgi/<name>.pdf?<query>` is the download URL older than both the
`/v2/` base64 and the `/v4/` protobuf, and crawlers still ask for it. It
carries the same query string a `/v2/` URL hides in base64, so `cgi.go` decodes
a CGI request by building the same `v2Query` and running it through
`DecodeV2`, after the rewrites every query-string form gets, `/v2/h/`
included (`applyLegacyParams`, `makeHebcalOptions`' own): the very old
`nh=on` (which expands to `maj`/`min`/`mod`/`mf`/`ss`, every negative option
but Rosh Chodesh, and overrides an explicit one beside it), and lowercase
`m=on` as the old spelling of `M=on`. `/export/` is the same form as
`/hebcal/index.cgi/`.
`tag` and `set` are ancient and ignored. From `download.Decode` onward a CGI
request *is* a `/v4/` request, the same collapse `/v2/` makes.

**The query arrives in two encodings, both handled by `normalizeCGIQuery`.**
The old CGI accepted `;` as a parameter separator, so a query can be
semicolon-separated (`dl=1;v=1;...`), which is turned into `&`. And the whole
query can be percent-encoded a second time, its `;` as `%3B` and usually its
`=` as `%3D`; that is spotted by the `dl=1%3B` (or `subscribe=1%3B`) prefix and
`unescape`d -- a **Latin-1** decode that leaves `+` alone, not
`decodeURIComponent` -- before splitting (`jsutil.Unescape`).

The status codes: only `.pdf`, `.csv` and `.ics` are ours, a
URL naming no `v=` is 404 (which is why `hebcal_2028_may.pdf` with no query
string is 404, not a calendar), and a `v=` naming a Yahrzeit calendar goes to
`yahrzeitDownload`. The finite `redirectDownload.json` map of specific no-query
legacy URLs is not reproduced -- those 404 here, which is acceptable for a
handful of curated redirects.

## Fast start and end times

hebcal-web accepts six parameters that move the start and end of fast days --
`fsd`/`fsm` (minor fasts begin, degrees or minutes before sunrise),
`fed`/`fem` (minor fasts end) and `tbed`/`tbem` (Tish'a B'Av ends) -- and the
`/v4/` token carries them as `fastStartDeg` … `tishaBavEndMins` (fields
70-75). The options and their defaults -- Tish'a B'Av ends at 6.45°
(Tucazinsky), and in Israel a minor fast ends 15 minutes after sunset (Rabbi
Deblitzky's practice) -- live in hebcal-go (`Options.FastStartDeg` …
`TishaBavEndMins`, `makeFastStartEnd`).

This side only parses, straight into `hebcal.Options`: `model.SetFastTimes`
is `getFastTimeOpts()` -- degrees in (0, 90), minutes 1..240, `Math.abs` on
both, and degrees win over minutes within a pair, so hebcal-go's
mutual-exclusion error cannot be reached from a URL. `/shabbat` calls it from
`shabbat.Options`, the PDF path from `setFastTimes`. The `/v4/` token
goes through the same function after rendering each field back to its
query-string form, which is `deserializeDownload`'s path: a `float` field is
32-bit, and `toPrecision(6)` there (`'g', 6, 32` here) is what turns
19.799999237060547 back into 19.8. `geo=none` drops all six on a legacy URL,
as it drops `b`, `m` and `td`.

## Option derivations in `params.go`

`params.go` turns the protobuf into `hebcal.Options`, and a dozen
derivations happen on the way that no field-by-field reading of the message
reveals. Each has a regression test in `calendar_port_test.go`.

- **A location implies candle-lighting**, regardless of `c`.
  `setLocation` / the geoPos branch in `applyLocation`.
- **An Israel location forces `il` and its own candle-lighting offset**
  (`location.DefaultCandleMinsFor`, via hebcal-go's `IsraelCandleLightingMins`: 20
  minutes, or 40/30 for Jerusalem/Haifa/Zikhron Yaakov), unless the request set a non-default offset. `applyIsraelCandleMins`.
- **Candle-lighting is switched off for early years** — Gregorian before 1900,
  Hebrew before 5661 — even with a location. End of `DecodeParams`.
- **`lg=ah` / `lg=sh` set `appendHebrewToSubject`** — each event shows the
  transliteration *and* its Hebrew name (`Params.AppendHebrew`, computed into
  `Event.HebrewBrief`, drawn by `appendHebrew` in render.go, which fits it
  inline or wraps it).
- **Alternate dates go on the day-number line** for Gregorian-month calendars —
  the `HebrewDate` event's brief form (no year, via `altDateBrief`) is drawn by
  `renderAltDateOnLine` and the event is skipped as a row (`Event.AltDate`).
- **The 12/24-hour clock default follows the country**, not a blanket 12-hour:
  only the dozen countries `event.Uses12HourClock` names (never Israel) default to
  12-hour. Ghana draws `17:49`, not `5:49p`. `use12Hour`.
- **`Tammuz` → `Tamuz` in event subjects**, not only month titles
  (`fixMonthSpelling` in events.go).
- **Unknown location → 404, out-of-range year → 410** (`notFoundError`,
  `outOfRangeError`), rather than a blanket 400. The 410 range check also stops
  a far-future request before it reaches the generator. The range
  (`model.YearIsSupported`, shared with `/shabbat` and the short-URL redirects)
  is Hebrew 5513-6260 / Gregorian 1752-2499, and applies to both dates of a
  start/end range and to the `/holidays/` calendars as well.
- **Explicit `numYears` is capped at 10** (`maxNumYears`).
- **A month in a Hebrew-year calendar is a Hebrew month** (Nisan is 1, 1-12
  only, so Adar II cannot be named), set as an explicit `Start`/`End` because
  hebcal-go's `Options.Month` is Gregorian. The range runs from the 1st
  through the 1st of the following month, inclusive -- one day more than the
  month, as `@hebcal/core` has it. A feed's title then names the year alone
  (`calendarTitle` checks `Start` as well as `Month`).
- **Havdalah is suppressed when `M=off` and `m=0`** — the default for a download
  that did not set a Havdalah time. A zero `m` means "no Havdalah", but
  hebcal-go reads a zero `HavdalahMins` as "use the default tzeit" and would
  draw one, so `params.go` sets `Options.SuppressHavdalah`. A
  non-default offset (`m>0`) or tzeit (`M=on`) keeps it.

Also derived: the Shabbat Mevarchim implication, `hebrewMonths` /
`gematriyaNumerals` from `mm`, and the category filters.

- **Hebrew-month mode alternate dates.** In `mm=1`/`mm=2` with `d=on`/`D=on`
  the day-number line carries the *Gregorian* date, which hebcal-go does not
  generate as an event. `addGregorianAltDates` in events.go synthesizes them
  (every day in range for `d=on`, event-days only for `D=on`), and
  `gregorianAltText` renders the "MMM D" / "D MMM" form. In an RTL Hebrew
  calendar a number-first date like "25 אוק" is prefixed with a right-to-left
  mark, because `x/text/bidi` resolves a number-first string to an LTR
  paragraph and would otherwise draw the month to the right of the digits.
  params.go only sets `AddHebrewDates` in Gregorian-month mode, so the two
  mechanisms never both fire.

The far-future `dropDailyLearningOutsideRange` is moot for PDF: the 410 range
check rejects the whole request first.

## Links and campaigns

Every event's tracked link follows a few rules that are invisible on a plain
Diaspora calendar, so check an Israel calendar and a location whose name has
punctuation in it:

- **`i=on` is set, not appended.** A holiday whose canonical URL already asks
  for the Israel schedule -- ben-gurion-day, family-day, herzl-day and the
  other Israel-only modern holidays -- comes out with one parameter:
  `/h/5787/0e?i=on`, never `?i=on&i=on`.
- **A holiday links to `/h/<hyear>/<id>`**, `<id>` being two hex digits from
  `holidaySlugs` (`holidayid.go`). The IDs are in PDFs people have printed:
  append a new holiday, never renumber. `00` is reserved and answers 404. The
  Hebrew year is the *holiday's*, which for Erev Rosh Hashana is the year
  after the event's own. A page without an ID falls back to
  `/h/<slug>-<gregorian year>`, which still redirects;
  `TestHolidayShortLinksRoundTrip` fails when a hebcal-go upgrade adds a
  holiday that needs one. A Rosh Chodesh Tevet that spans December 31 and
  January 1 has one link for both days, to the December page. This is a
  deliberate divergence from `@hebcal/rest-api`, which writes the older form.
- **The parsha links set `i=on` before shortening.** The shortener spends it
  on the path and deletes the parameter, giving `/s/5786i/12?uc=…`, not
  `/s/5786i/12?i=on&uc=…`.
- **Every doubled portion shortens**, Achrei Mot-Kedoshim included
  (`/s/5788/29d`). hebcal-web gave that one the long form
  (`/s/achrei-mot-kedoshim-20280506`), because it found the first half's
  number by cutting the slug at its first hyphen; `parshaID` cuts the name
  instead. Both forms redirect to the same page. This is a deliberate
  divergence, in every route that links to a portion.
- **The campaign uses the location's ASCII name.** `campaignName()` builds the
  title with `preferAsciiName`, and `shortLocationName()` then takes the raw
  geonames **asciiname** rather than the display short name. So the document
  title and the `uc=` disagree on purpose: geonameid 2657896 renders "Hebcal
  Zürich 2026" and tags `pdf-zuerich-2026`, and 5128581 renders "Hebcal New
  York 2026" and tags `pdf-new-york-city-2026`. Deriving the campaign from the
  document title would give `pdf-z-rich-2026`. `Params.CityNameAscii` and
  `CampaignName` carry the distinction; a ZIP or lat/long location has no
  asciiname, so the display name stands in and `washington-dc` still comes out
  of ZIP 20001.

`urlSlug` hyphenates everything outside ASCII `[A-Za-z0-9_]`, collapses the
runs and trims the ends (matters for "St. Louis", "Washington, D.C" and the
`40°42′N 74°0′W` name).

github.com/hebcal/learning gives each schedule event a `URL()` method, as
hebcal-go's `event.CalEvent` requires, and the `ev.URL()` call in `events.go`
picks it up. Two schedules carry links on only some rows,
deliberately: **Schottenstein Yerushalmi** has no Sefaria mapping at all, and
**Rambam 3-chapters** has no link on days whose three chapters do not collapse
to a single reading (single-reading days keep it). `learning_test.go` asserts
every supported schedule but Schottenstein produces at least one URL.
