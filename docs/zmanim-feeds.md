# The zmanim feeds (`/zmanim`, `/zmanim2`, `/sunrs`)

`internal/service/zmanim/feed.go` serves download.hebcal.com's three
halachic-times subscriptions, a port of `src/zmanimDownload.js`: `/zmanim`
(every zman a timed event, yesterday to +60 days), `/zmanim2` (one all-day
event per day titled with the Hebrew date, its times in the description, +90
days) and `/sunrs` (sunrise and sunset, +365). It reuses the `/zmanim` API's
tables through `computeTimes`, writes through `pkg/icalendar`, and needs no
sidecar. `/zmanim` is shared with the JSON API: `cfg=json` is the API, any
other GET/HEAD is the feed (subscription URLs carry no `cfg`), and a CORS
preflight stays the API's.

Measured (November 2026) against a local hebcal-web download server over 26
URLs -- geonameid, ZIP, legacy `city=`, lat/long with and without `tzid`,
Sydney, Tromsø, Svalbard, the North Pole, `lg` = he, h, a, fr,
he-x-NoNikud, and the error cases: every line identical except `DTSTART`/`DTEND`
(and the `/zmanim2` description times) a minute apart on some days -- the
known noaa-go vs `@hebcal/core` difference, which moves an event without
changing its UID -- and, at Tromsø on the first day of polar night, a few
sunrise-derived times one library computes and the other does not.
`internal/handler/zmanim_feed_test.go` pins lines captured from that server.

The MCP `zmanim` tool lists one day of `/zmanim2` through `DayZmanim`, which
shares `feedDay` and `inTimeOrder` with `allDayEvents`; see
[mcp.md](mcp.md). `TestZmanimMatchesZmanim2Feed` holds the two together.

Things that are not obvious:

- **The zman titles and memos come from hebcal-web's catalogs, via
  `locales`.** `TITLE:<zman>` / `MEMO:<zman>` are keys in hebcal-web's
  `po/en.po`, and the Hebrew titles live in its `po/he.po` (plus Kiddush
  Levana overrides in `he-x-NoNikud.po` and `ashkenazi.po`), which hebcal-web
  loads *over* `@hebcal/core`'s and which spell several titles differently
  ("חֲצוֹת הַלַיְלָה" where core has "חֲצוֹת הַלַּיְלָה"). github.com/hebcal/locales
  carries all of it, with that precedence: `zmanTitle` and
  `zmanMemo` look up the keys in `en`, and the title is translated with
  `model.Gettext` like everything else. A zman title or memo edited in hebcal-web
  reaches this service only through a new `locales` release.
- **Kiddush Levana times are moved to the night** in the feed (to tzeit 8.5°
  that evening, or back to alot hashachar that morning), and dropped on a day
  with no alot or tzeit; the JSON API reports them unadjusted. `klAtNight`.
- **An event's date is the date its zman was computed for**, not the date it
  falls on, so a Chatzot HaLailah after midnight is stamped on the evening
  before. UIDs depend on it; do not "fix" it.
- **UIDs** are `hebcal-<yyyymmdd>-<murmur32(English title)>-<place>`, place
  being the geonameid, the ZIP, or `makeAnchor` of a lat/long location's name;
  `/zmanim2`'s are `hebcal-zmanim2-<yyyymmdd>-<place>`.
- **Timed zman events are private** (no `CLASS:PUBLIC`, they are user events
  in `@hebcal/core`) and carry no alarm; `/zmanim2`'s are public.
- **Same-minute ties keep table order** (stable sort on the instant, events
  tabulated name-major), in both the timed feed and a `/zmanim2` description.
- **The 12-hour clock follows the country** (`event.ReformatTimeStr` with the
  location's CC; a lat/long location has none and is US, 12-hour), and a
  `/zmanim2` line pads a one-digit hour with a space so the colons line up.
- **The PRODID language is the raw `lg`** when it is two letters, so `lg=xx`
  writes `//XX` while the titles fall back to English, as hebcal-web does.
- **"Today" is the location's date** (`Server.Clock` read in its zone), and
  the ETag covers it, so a same-day refresh is a 304 before anything is
  computed; that is safe because the feed is a function of URL and date.
  Cache-Control is 7 days (`publishedTTL` P7D); errors carry none.
- **At a pole every sun-derived zman is the zero time**, which the JSON API
  reports as `null`. `TestZmanimJSONPolarNull` and the
  North Pole 400 in `TestZmanimFeedErrors` guard it.
