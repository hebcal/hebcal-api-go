# The holiday feeds (`/v4/…ics`)

`internal/service/ical` and `internal/handler/ics.go` serve
`download.hebcal.com/v4/<data>/<name>.ics` and its two legacy spellings, `/v2/h/`
and the classic `/hebcal/index.cgi/` and `/export/` query strings -- the
holiday calendar subscribed to or saved from the website. It is a port of
`hebcalDownload()` (`src/hebcal-download.js`), `createMemo()` and
`makeIcalEvents()` (`src/icalCommon.js`), `makeKiddushLevanaMemo()` and
`makeIcalOpts()`, and it shares everything up to the event list with the PDF and
CSV: `download.Decode`, `ParamsFromMessage`, `NumYears` and
`GenerateCalEvents`. Like them it goes through the download concurrency
limiter, holds a 14-day `Cache-Control`, and answers `304` from its ETag before
generating anything.

**Measured, not assumed.** `tools/ics-sweep.sh tools/ics-cases.txt` renders
about 50 URLs -- every locale family, Israel, lat/long locations (Sydney, and
Tromsø inside the Arctic Circle), Hebrew years and months,
daily learning, Omer with a location, titles and colours, tracking parameters --
in all three URL shapes against a local hebcal-web, and a second sweep over
nineteen years from 1760 to 2450 on both schedules diffed every UID. Everything
is byte-identical except the cases below. `internal/service/ical`'s `TestGolden`
pins twelve of them (`tools/ics-goldens.sh` regenerates the goldens); run the
sweep again before changing anything in the package. The Torah text comes from
`tools/readings-stub.mjs`, which runs hebcal-web's own `makeTorahMemoText()`
behind a unix socket, so the comparison needs no readings-svc.

Things that are not obvious:

- **A /v4/ URL's own query string is laid over what its payload says**, and a
  legacy URL's query string *is* the request. The options the `Download`
  message has no room for -- `title`, `caldesc`, `color`, `relcalid`,
  `publishedTTL`, `emoji`, `utm_*` -- come from that effective query
  (`download.DecodeICS` returns it as `ICSQuery`). Whether the feed is a file to
  save is the same query's `subscribe`: any value makes it inline, but only `1`
  lets it name itself.
- **Titles follow `getCalendarTitle()`, which is not the PDF's.** A multi-year
  feed is "Hebcal Diaspora 2026-2032" (the year and `ny`), a Hebrew year or an
  empty calendar the year alone, anything else the span of its events; a
  subscription has no dates. The location is named by its *short* name, taken
  from the location rather than from the typeahead text (`Sydney, Australia` is
  "Sydney"). A subscription with no location and no `title=` names itself from
  what it subscribes to -- "Hebcal Israel - Torah Readings" -- and describes
  itself in `X-WR-CALDESC` when it leaves out the major holidays; the list
  order, and an empty entry for Shemirat HaLashon, are the website's
  (`download.ICSQuery.OptionNames`).
- **The tracking campaign is `ical-` and the title's slug**, built from the
  plain-ASCII geonames name as the PDF's is. A `utm_campaign` that does not start
  with `ical-` or `pdf-` makes hebcal.com links carry `us=ical&um=icalendar` as
  well as `uc=` (`download.EventLinkFrom`).
- **Timed events** (candle lighting, Havdalah, fast start and end, Chanukah
  candles, Kiddush Levana) start in the location's zone (`DTSTART;TZID=`), carry
  its short name as `LOCATION` and its position as `GEO`, and take the location
  into their UID: `hebcal-<date>-<murmur32 of the untranslated description>-` plus
  the geonameid, the ZIP code, or the anchor of the *full* location name
  (`Params.Place`; the short name would give another UID). `GEO` is the
  coordinates as the request spelled them -- a /v4/ URL stores them as a 32-bit
  float, so `40.7` reads back as `40.70000076293945` there and nowhere else.
  Candle lighting alone has an alarm, ten minutes before.
- **The Omer's alarm is at nightfall of the evening it begins** when the
  calendar has a location: half an hour before sunset on a Friday, 8.5° on a
  Saturday, dusk otherwise, as an absolute `TRIGGER;VALUE=DATE-TIME`. The event
  is then named for the location -- `hebcal-omer-<Hebrew year>-day<n>-<geoid>`,
  the Hebrew year despite what the Gregorian date of the evening says, and only
  for a geonames or ZIP location -- and gains its `LOCATION`. **On a night
  with no such time** (a high-latitude summer, where the sun never sinks
  8.5° or to civil dusk: Stockholm and Tallinn in June) a calendar with
  candle-lighting falls back to tzeit at 7.083° without elevation, still
  absolute, but the event keeps its plain UID and has no `LOCATION`; only
  where that fails too (a polar summer) is the alarm the generic
  `-P0DT3H30M0S`. `TestOmerAlarmFallsBackToTzeit`.
- **A candle-lighting or Havdalah memo is the event's own and nothing else**,
  with no link. **Kiddush Levana's** is four labelled lines in the calendar's
  language -- the dates by the Intl rules of each locale, which Go has no CLDR
  for, so `tools/dump-kl-dates.mjs` writes them out (`kldates.go`; it uses the
  plain space `format()` writes where `formatToParts()` has a narrow no-break
  one) -- and, on the Maharil line, "(adjusted to 4:22pm Candle lighting)" when
  hebcal-go moved the event (`KiddushLevanaEvent.AdjustedTo`, hebcal-go 0.27.1+),
  so that line can differ from hebcal-web's when the two zmanim libraries put
  alot hashachar a few seconds apart.
- **A calendar of only readings-svc rows names its campaign from their dates**
  (`ical-diaspora-2026-2027`), as its title does: `campaignName` spans the
  fetched rows as well as hebcal-go's events, of which there are none.
- **A holiday with no Hebrew description gets its English one** in a Hebrew
  feed, as in the website's `localizedHolidayDescription()`; the static feeds'
  guard against it was wrong, and removing it changed nothing they publish.
- **The Torah text is fetched per (Hebrew year, schedule)**, once however many
  feeds ask: `Service.torahMemos` finds the years that hold an event that can
  have a reading (not a timed one, not the Omer, Mevarchim, Hebrew dates, or
  learning), asks `/torahMemo` for each through an LRU with `singleflight`, and
  fetches nothing for a feed with no such event. A readings-svc that does not
  answer is a 503 with `Retry-After` and none configured a 501, never a feed
  with its readings missing (`ical.ReadingsError`). **Deploy readings-svc first**:
  it answers an unknown route 404, which the client rightly takes for an error.
- **A subscription is cut at 2399 events.** Past that, what is older than twelve
  weeks goes; if that is not enough it is truncated and ends with a "Hebcal
  calendar feed truncated" event the day after the last. Only a cut feed depends
  on the week, so only then does the ETag gain the Sunday (a second check
  after generating, like the original's); a file to save is never cut.
  `Service.Limit` counts every event, the readings-svc rows included.
- **An empty calendar is a placeholder, not an error** (a 400 for the PDF, a
  header row for the CSV): one private "Calendar contains no events" event
  dated today, a UID hashing the request's own URL (x64 128-bit murmur, where
  production uses the x86 variant -- it changes daily anyway), no
  `REFRESH-INTERVAL`, `max-age=86400` and no ETag.
- **Errors carry no `Cache-Control`**, except the 410 for a year outside the
  narrow range. hebcal-web's dispatcher sets the 14 days before the handler has
  decided whether the request is any good, and some of its errors keep it; the
  PDF and CSV drop it, and so does this.
- **There is no `Access-Control-Allow-Origin`**: nothing fetches an `.ics`
  cross-origin, and hebcal-web sends none.
- **`min` means "not off" on a legacy feed URL.** For a calendar of major
  holidays the minor ones come along unless `min` says `off` or `0`, where the
  PDF and CSV want it to say `on`: the website's own form placeholder
  (`min=...`) is still in subscribers' URLs, and without this their calendars
  lose Tu BiShvat and the other minor holidays. `download.DecodeICS` sets the
  message's `minor` flag for it, on the legacy shapes only.
- **Yom Kippur Katan has no emoji**, deliberately: hebcal-go's event carries
  none and this service adds none.

Known differences from production (every other line of the sweeps is
identical):

1. Minutes of zmanim, as everywhere (noaa-go against `@hebcal/core`): a
   `DTSTART`, the Omer alarm, a candle lighting inside a Kiddush Levana
   description. The UID does not change, so the event moves a minute.
2. Rosh Hashana's year is gematriya in Hebrew ("תשפ״ז"), a number in
   hebcal-web -- deliberate, as in the CSV and the PDF.
3. A legacy URL that names both a `year` and a `start`/`end` renders the year
   (the form its `/v4/` equivalent takes); hebcal-web renders the range. The
   website sends one or the other.
4. Hebrew-month mode (`mm=1`/`mm=2`) is ignored on purpose
   (`download.IgnoreMonthMode`, also applied to the CSV): it lays out a printed
   page, and a list of events has no months to count. hebcal-web honours it,
   appending the next Tishrei and a "Nov 10"-style Gregorian-date event on
   each day when `d=on`/`D=on`; here the request is the same feed as one with
   `mm=0`, so those events cannot appear, even from a `/v4/` URL that has the
   setting baked into its protobuf.
5. Yom Kippur Katan's memo names the month with a typographic apostrophe
   ("Rosh Chodesh Sh’vat"), as hebcal-go 0.27.1 intends; hebcal-web writes a
   straight one. It applies to the CSV and the static `/ical/` feeds too, whose
   `yom-kippur-katan` goldens were edited by hand to match (the folded lines
   re-wrapped by the renderer) rather than regenerated from hebcal-web.
6. `lg=ah` and `lg=sh` Mevarchim summaries: hebcal-web appends "מְבָרְכִים חוֹדֶשׁ
   Teves" (the month left in English, a side effect of when the event
   translates it); this service writes the month in Hebrew ("טֵבֵת"), as for the
   CSV. Only the title differs; the UID does not.
7. Yom Kippur Katan has no emoji here (intentional); hebcal-web writes ✡️.
8. In a pre-1900 year, a zone's local mean time is not a whole number of
   minutes, so a Kiddush Levana time can be a minute off in Jerusalem.
9. `lg=ah` and `lg=sh` titles containing a comma ("Hakdamah 28, 33, 34",
   "Day 202: P107, P113"): hebcal-web escapes the transliteration but appends
   the Hebrew after escaping, so its commas go out bare; here the whole
   `SUMMARY` is escaped, as RFC 5545 requires. Deliberate.
10. `lg=ah` and `lg=sh` titles of a readings-svc series (Chofetz Chaim, Daf
   HaYomi B'Halacha, Tanya Yomi, ...): hebcal-web appends the Hebrew with
   nikud (`renderBrief('he')`); here it is readings-svc's `hebrew` field,
   without. Deliberate -- `ah`/`sh` never promised nikud, and hebcal.com's
   own pages show none for them; getting it would cost a second readings-svc
   request.
11. The "Hebcal calendar feed truncated" notice has no Hebrew name, and with
   `lg=ah`/`sh` hebcal-web repeats the English after a " / "; here the title
   is written once. Deliberate.
12. `v=now` is a 400 here, like any `v` other than `1` or a Yahrzeit `y...`;
   hebcal-web's router lets it through and then renders nothing, a 404.
   Deliberate -- no production URL carries it.
13. Time-zone data. Go reads the system's tzdata (Debian's, built with
   IANA's `backzone`); Node uses its ICU copy. So a zone's rules can differ
   in two ways: a newer release here (tzdata 2026f keeps Cuba on -04 through
   2027-11-07, which Node's 2026e does not have, an hour on every Havana
   time), and pre-1970 history that ICU merges away (Saipan +09 in 1940
   rather than Guam's +10, Accra +00:30 in 1942). Both sides are right for
   their data; ours is the newer and fuller. The VTIMEZONE files are another
   matter: vzic's default output keeps only a zone's recurring rules, so
   `America/Havana.ics` built from 2026f still shows the old -05 winters.
