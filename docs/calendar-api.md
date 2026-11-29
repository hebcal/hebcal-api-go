# The calendar API (`/hebcal?cfg=json`)

`internal/service/hebcalapi` and `internal/handler/hebcal.go` serve
www.hebcal.com's `/hebcal?cfg=json`: the calendar the website's form builds,
as classic-API items. It is a port of `hebcalApp()` / `renderJson()`
(`src/hebcal.js`), `makeHebcalOptions()` and its range clamp
(`src/calendar.js`) and `eventToClassicApiObject()` (`@hebcal/rest-api`), and
it shares almost everything else: events from `download.GenerateCalEvents`,
the readings-svc learning rows merged by `download.MergeLearning` (also the
CSV's and the holiday feeds'), candle and Havdalah options from
`model.SetCandleHavdalah` (also `/shabbat`'s), locations from
`location.FromQuery`, links from `download.EventLinkFrom`, the molad from
`shabbat.MoladObj`, and the response through `writeShabbatBody` (JSONP).
Every other `cfg` (the HTML page, `ics`, `csv`, `rss`, `fc`, `e`, `e2`) stays
on hebcal-web; here it is a 501.

**Measured, not assumed.** `tools/hebcal-json-compare.py` fetches a list of
URLs from this service and a local hebcal-web and compares status, error
message, header and every item field, masking the divergences listed below
(`STRICT=1` shows them). Over a random 20,000 of the ~99,000 distinct
production URLs in hebcal-web's `w53/hebcal-cfg-json` (November 2026),
19,911 agree and the rest are those divergences. Run it again before
changing the package.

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
- **Years**: no `year` is this year in New York (`model.NowNewYork`). With no
  `year`, `year=now` or `month=now` the answer has a 9-hour `Cache-Control`
  and an ETag that includes the date; an explicit year or a `start`/`end`
  gets 7 days. A Gregorian year over 9999 or a Hebrew year
  over 13760 is a 400; daily learning is dropped outside
  `model.YearIsSupported`, and links outside Hebrew 5513-6260. A
  `start`/`end` range is capped by the estimated event count (3,600, hard cap
  5,400 events).
- **A calendar that begins before Gregorian year 100** (or after 9999) has
  no weekly portion, candle-lighting or daily learning -- hebcal-go's
  `disableOutsideGregorianRange`, as in `@hebcal/core` -- and no readings:
  readings-svc rejects those dates and `LeyningRange` does not ask.
- **Hebrew dates link nowhere**, and a zero UTC offset is written `-00:00`
  (`isoWithOffset`), as the classic API always has.
- **Kiddush Levana has no memo**, as in the CSV.
- **An unknown `lg` is a 400**, `Locale 'x' not found`, as on `/shabbat`.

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
6. Junk: a longitude with trailing garbage is a 400; `/hebcal/v3/` and other
   suffixed paths are 404; `year=0` is this year; a calendar before
   Gregorian 100 has holidays without readings.
