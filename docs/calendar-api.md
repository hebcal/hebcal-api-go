# The calendar API (`/hebcal`)

`internal/service/hebcalapi` and `internal/handler/hebcal.go` serve
www.hebcal.com's `/hebcal` for `cfg=json` (classic-API items), `fc`
(FullCalendar.io objects), `ics`, `csv`, `rss` (see [rss.md](rss.md)), and
the two old embeddable scripts `e` and `e2`. It is a port of `hebcalApp()` and its renderers
(`src/hebcal.js`), `makeHebcalOptions()` and its range clamp
(`src/calendar.js`), `eventToClassicApiObject()` (`@hebcal/rest-api`) and
`eventToFullCalendar()` (`src/fullcalendar.js`). The HTML page (no `cfg`)
stays on hebcal-web; here it is 501.

**One query parser, the existing renderers.** Every format reads the query
through `hebcalapi.Parse`. `json`, `fc`, `e` and `e2` are rendered in
`hebcalapi` from `download.GenerateCalEvents`; `ics` and `csv` are not
rendered here at all: `Request.DownloadParams` turns the request into the
`download.Params` a `/v4/` URL decodes to, and the download feeds' own
`ical.Service` and `csv.Service.Generate` take it from there. So a `/hebcal`
feed or CSV is written exactly as a download one is -- VTIMEZONE, the
default colour, the `ical-<title>` tracking campaign, the Omer's location UID
and nightfall alarm, CSV quoting only where needed, the empty-calendar
placeholder -- and where that differs from hebcal-web's `/hebcal` output the
download renderer's way is kept on purpose, not chased byte for byte. The
rest is shared too: the readings-svc learning rows merged by
`download.MergeLearning`, candle and Havdalah options from
`model.SetCandleHavdalah` (also `/shabbat`'s), locations from
`location.FromQuery`, links from `download.EventLinkFrom`, the molad from
`shabbat.MoladObj`, a weekly portion's Torah text for `fc` from
`ical.Service.TorahMemos` (the feeds' per-year cache), and JSONP for `json`
through `writeShabbatBody`.

**Measured, not assumed.** `tools/hebcal-compare.py` fetches a list of URLs
from this service and a local hebcal-web and compares status, error message,
`Content-Disposition`, header and every item, items matched as sets (no
format promises an order), masking the divergences listed below (`STRICT=1`
shows them). November 2026: all 2,356 distinct non-JSON production URLs in
hebcal-web's w53 logs plus a random 5,000 of the ~99,000 JSON ones -- 7,113
of the 7,124 served agree, the rest JSON divergences 1, 4, 5 and 6 below;
and `tools/hebcal-cases.txt` (196 URLs: every `cfg` across locales, Israel,
24-hour countries, ZIP, lat/long, Hebrew years and months, ranges, learning
series, subscription titles and errors; plus 102 RSS cases, [rss.md](rss.md))
agrees throughout. Run it again
before changing the package.

Things that are not obvious:

- **No cookie, ever.** hebcal-web merges the `C` cookie into a request
  without `v=1`; that was a bug for a JSON API and is not reproduced. Without
  `v=1` the form's defaults (`maj`, `min`, `nx`, `mf`, `ss`, `mod` on, `lg=s`,
  `b=18`, `M=on`, …) are laid under the query, and with it the query is used
  as is.
- **`mm` is ignored.** Hebrew-month pages lay out a printed calendar; a list
  has no months to count, so `mm=1`/`mm=2` changes nothing and `d=on` always
  means Hebrew dates (hebcal-web adds "gregdate" items and the next Tishrei).
- **A Mask of 0 is "unset" to hebcal-go**, while hebcal-web's options always
  carry a number that selects exactly those categories. A request that
  selects no category therefore sets `event.User`, a bit no generated event
  carries, so it gets no holidays rather than hebcal-go's defaults.
- **Readings and learning come from readings-svc**, as for `/shabbat`: the
  `/leyning` LRU keyed by date, over the span `LeyningRange` finds (timed
  events, Hebrew dates, the Omer, the molad and learning never have one), and
  `/learning` for the eight series without a Go schedule. Either failing is a
  503; `leyning=off` skips the first. **No timed event has a reading**, the
  Chanukah candles included, and **no daily-learning row does**.
- **Every path beginning `/hebcal`** that no other route claims is this API
  (`Server.fallback`): `/hebcal/v3/`, `/hebcal.ics`, `/hebcal1/`, as
  hebcal-web's router matches them. `/hebcal/index.cgi/<name>.<ext>` is the
  download route. All of it is one latency label, `hebcal-api`.
- **`rss`** caches as `json` does and is 410 outside the supported years
  like `ics`; its guids, links and known differences are in [rss.md](rss.md).
- **Errors**: JSON for `json` and `fc`, plain text for the rest (hebcal-web
  sends an HTML error page there); none is cached.
- **Years**: no `year` is this year in New York (`model.NowNewYork`). With no
  `year`, `year=now` or `month=now` the answer has a 9-hour `Cache-Control`
  (6 hours for `ics`) and an ETag that includes the date; an explicit year
  or a `start`/`end` gets 7 days, and `fc` always does. `ics`, `e` and `e2`
  answer a year outside `model.YearIsSupported` 410, `No calendar for year
  N` (`Request.OutOfRange`); `json` and `csv` render it. A Gregorian year
  over 9999 or a Hebrew year over 13760 is a 400; daily learning is dropped outside
  `model.YearIsSupported`, and links outside Hebrew 5513-6260. A
  `start`/`end` range is capped by the estimated event count (3,600, hard cap
  5,400 events).
- **Daily learning is capped at series × days ≤ 3,080** (`learningBudget`,
  8 series × the longest Hebrew year): a single day may name every series, a
  year at most 8. Over it is a 400, `Too many daily learning series for this
  date range: …`. It counts the series the query names and the range it asks
  for (before `clampRange`), so the answer depends only on the URL; a request
  naming 8 or fewer is never refused. hebcal-web has no such limit; on
  2026-12-03 it would have refused luachtamid.com's and ShulGo's
  whole-year calendars and nothing else.
- **A calendar that begins before Gregorian year 100** (or after 9999) has
  no weekly portion, candle-lighting or daily learning -- hebcal-go's
  `disableOutsideGregorianRange`, as in `@hebcal/core` -- and no readings:
  readings-svc rejects those dates and `LeyningRange` does not ask.
- **Hebrew dates link nowhere**, and a zero UTC offset is written `-00:00`
  (`isoWithOffset`), as the classic API always has.
- **Kiddush Levana has no memo**, as in the CSV.
- **An unknown `lg` is a 400**, `Locale 'x' not found`, as on `/shabbat`
  (hebcal-web adds "; did you forget to import @hebcal/locales?").
- **`fc`** needs `start` and `end` (400 `Please specify required parameter
  'start'`). A weekly portion's description is its Torah reading
  (readings-svc's `/torahMemo`; 503 when it does not answer); anything else
  has its own memo, else the holiday description in English, else the event
  it belongs to. Candle-lighting and Havdalah have none.
- **`ics`** is always a file to save, `hebcal_<year>[h][_<month>]_<place>.ics`
  (`Request.DownloadFilename`), cut to its first 2,400 events
  (`Feed.Truncate`, which also names the calendar after what is kept). An
  empty calendar is the download feeds' one-event placeholder, a 200, where
  hebcal-web answers 400 `No events`.
- **`csv`** is the download CSV of the same calendar, saved under the same
  name with `.csv`.
- **`e` and `e2`** always cover two years (`LegacyJSYears`; a `start`/`end`
  range is left as it is). Each line is the event's full title -- with its
  time for a timed event, except Chanukah's candles, which carry none -- and
  its page untracked: the full URL in `e`, a path for hebcal.com in `e2`. A
  Hebrew date links nowhere.

Known differences from hebcal-web (masked by the comparison script):

1. Minutes of zmanim (noaa-go against `@hebcal/core`), and at the edge of
   polar night a Chanukah candle time one library finds and the other does
   not (Tromsø).
2. Rosh Hashana's year is gematriya in Hebrew; the Mevarchim `hebrew` names
   its month in Hebrew where hebcal-web leaves it in the locale; Yom Kippur
   Katan's memo has a typographic apostrophe -- as in the CSV and feeds.
3. Daily-learning rows carry no `leyning`. @hebcal/leyning's
   `HOLIDAY_IGNORE_FLAGS` lacked `DAILY_LEARNING` and `NACH_YOMI`, so
   hebcal-web gave "Psalms 1-9" on Rosh Chodesh that day's reading (fixed
   upstream in @hebcal/leyning and @hebcal/rest-api).
4. Years before 1900, whose zones are local mean time: hebcal-web rounds with
   the server process's own time zone, giving times with seconds.
5. Time zones: tzf against geo-tz for a lat/long with no `tzid` (the West
   Bank is Asia/Hebron here, so not Israel: 12-hour clock, no `i=on`), and
   tzdata 2026f (Havana).
6. Junk: a longitude with trailing garbage is a 400; `year=0` is this year;
   a calendar before Gregorian 100 has holidays without readings; an `end`
   before `start` is an empty calendar (hebcal-web fails with "Invalid typed
   array length").
7. `ics` and `csv` are the download renderers' (see above): PRODID,
   no X-LOTUS-CHARSET, the default colour, VTIMEZONE, the links' tracking
   (`uc=ical-…` rather than `us=api&um=icalendar`), the Omer's location UID,
   LOCATION and alarm, the empty-calendar placeholder; CSV commas kept in a
   subject or description ([csv.md](csv.md)).
8. Yom Kippur Katan has no emoji in `fc` (hebcal-go gives it none;
   @hebcal/core's default is ✡️).
9. `e`/`e2` daily-learning titles are the brief ones ("Menachot 49", not
   "Daf Yomi: Menachot 49"; readings-svc's titles for its eight series):
   hebcal-go's learning events render without the series name. The fix
   belongs in github.com/hebcal/learning.
