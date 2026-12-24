# RSS feeds

Five RSS 2.0 feeds, all of www.hebcal.com's:

| route | what | code |
|---|---|---|
| `/shabbat?cfg=r&…` | one Shabbat week for a location, the `/shabbat` JSON's events | `handler.shabbatRSS`, `shabbat.PageQuery`, `shabbat.FeedTitle` |
| `/hebcal?cfg=rss&…` | the calendar API's events ([calendar-api.md](calendar-api.md)) | `handler.hebcalRSS`, `hebcalapi.Request.PageURLs`, `Request.Title` |
| `/sedrot/index[-<lang>].xml`, `/sedrot/israel[-<lang>].xml` | the week's Torah readings, Diaspora or Israel | `handler.sedrotRss`, `rssfeed.Sedrot` |
| `/etc/hdate-<lang>.xml` | today's Hebrew date | `handler.etcRss`, `rssfeed.HebrewDate` |
| `/etc/dafyomi-<lang>.xml`, `/etc/myomi-<lang>.xml` | today's Daf Yomi or Mishna Yomi | `handler.etcRss`, `rssfeed.Learning` |

`pkg/rss` writes the document with `encoding/xml` (no templates), and
`internal/service/rssfeed` turns events into items once for every feed. The
rest of `/sedrot/` and `/etc/` (the parsha pages, `/etc/hdate-<lang>.js`)
is the website's; here it is a 404.

## Guids are the feed readers' UIDs

A reader keys an item on its `guid`, so a changed guid shows the item again
as new. The guids therefore match what hebcal-web served, with the
deliberate exceptions listed below:

- an event with a page: that page's URL, untracked, then
  `#YYYYMMDD-<anchor>` (`https://www.hebcal.com/holidays/chanukah-2026#20261205-chanukah-2-candles`:
  one holiday page holds every day of the holiday);
- except a page whose path already ends in the item's day -- a weekly
  portion's, `/sedrot/miketz-20261212` -- which is the guid on its own, with
  no anchor (`rssfeed.datedPage`);
- an event without a page (candle-lighting, Havdalah, Mevarchim, the molad, a
  Hebrew date): the feed's own page with `&dt=YYYY-MM-DD`, then the anchor,
  since one day can have several such events;
- the anchor is `makeAnchor` of the untranslated description, in every feed
  and language;
- `/etc/dafyomi` and `/etc/myomi`: the feed's URL with `?dt=`; `/etc/hdate`
  has no guid.

The feed's own page is rebuilt from the request the way hebcal-web's
`urlArgs` did, key order included, since it is part of the guid:
`shabbat.PageQuery` (location as `location.GeoQuery` writes it -- shared
with the fridge page -- then `ue`, `b` when asked for or Israeli, the
Havdalah choice, `lg`) and `hebcalapi.Request.PageURLs` (the query's own
keys, the rewrites `makeHebcalOptions` made to it, the location written
back, the Israeli `b`, `i=on`, the year, then `urlArgsObj`'s clean-up).

## Things that are not obvious

- **Links** go through `download.EventLinkFrom` with source `shabbat1c`
  (`/shabbat`), `api` (`/hebcal`) or `sedrot-diaspora`/`sedrot-israel`, and
  medium `rss`: a holiday, parsha or Omer page is shortened to hebcal.com;
  another www.hebcal.com page (the feed's own) gets `i=on` on an Israel
  calendar and no source unless one is given; an external page (Sefaria,
  including the `/etc/dafyomi` and `/etc/myomi` items and channel links) is
  credited to hebcal.com.
- **Titles**: a candle-lighting or Havdalah title carries its time in the
  request's clock (`h12`, the 24-hour countries); Chanukah's candles carry
  none. The `/sedrot/` title is the portion and its date in the feed's
  language, with the month declined after a day where the language does
  (`model.NamesFor(lang).MonthsAfterDay`: ru, uk, pl), and in English for
  `s`, `ashkenazi` and `ashkenazi_romanian`.
- **Descriptions**: a portion's is its Sefaria summary and its Torah reading
  (`torahreading.Memo`, as HTML paragraphs on `/sedrot/`); other
  events their memo, else the holiday description, else the date
  ("Friday, December 11, 2026"). Kiddush Levana has no memo, so it gets the
  date. `/sedrot/` lists only the week's events that have a reading.
- **pubDate**: the event's time (a timed event), else its day at midnight
  UTC (noon on `/sedrot/`). `/shabbat?…&pubDate=0` (or an empty `pubDate`)
  -- the form the Shabbat page itself links to -- dates every item by the
  build, and so do the `/etc/` feeds.
- **"Today" and expiry are New York's** (`model.NowNewYork`), like
  hebcal-web's hosts. `/sedrot/` expires when its week's Shabbat ends
  (Sunday 00:00 New York), `/etc/` at the next midnight; both take `dt` (or
  `gy`/`gm`/`gd`) to pin the day, with a weak ETag of the request and that
  day, and answer an unreadable date 400. `/shabbat?cfg=r` and
  `/hebcal?cfg=rss` cache as their JSON forms do.
- **Language**: an unknown `lg` on `/shabbat` or `/hebcal` is a 400; an
  unknown language in a `/sedrot/` or `/etc/` file name is a 404. `/etc/`
  with no reading for the day (before Daf Yomi's first cycle) is a 400.
- **CORS**: `/shabbat?cfg=r`, `/hebcal?cfg=rss` and the `/etc/` feeds are
  world-readable (`Access-Control-Allow-Origin: *`) and answer OPTIONS as a
  preflight (204, `GET`); the `/sedrot/` feeds carry no CORS and answer
  OPTIONS 405 -- all as hebcal-web did.
- **Errors are plain text** and uncached. readings-svc not answering is a 503
  for a `/hebcal` feed with one of its learning series, and nothing else.

## Measured

`tools/hebcal-compare.py` parses RSS too (header and items, items matched by
category and guid anchor) and takes `/shabbat?cfg=r`, `/sedrot/…xml` and
`/etc/…xml` paths. Run hebcal-web with `TZ=America/New_York`, as in
production -- in another zone its guids and expiry move. November 2026:

- `/hebcal?cfg=rss`: all 29 production URLs in the w53 logs agree;
- `/shabbat?cfg=r`: a random 8,000 of the 37,090 distinct production URLs
  -- 7,980 agree, the rest differences 4 and 5 below;
- `/sedrot/` and `/etc/`: every logged URL plus every language in each form
  over six weeks, 412 URLs, agree;
- the 102 RSS cases in `tools/hebcal-cases.txt` (locations, locales, Israel,
  24-hour clocks, learning, Hebrew years, the feeds' languages) agree;
- against production (`NODE=https://www.hebcal.com J=2`): of 105 cases and
  production URLs, 104 agree -- the one, an empty `pubDate=`, is Varnish,
  which strips empty query parameters before any backend sees them -- and
  the undated `/sedrot/` and `/etc/` feeds in all 18 languages agree (92
  URLs, masking difference 7).

Varnish sorts every query except `/hebcal`'s, so a `/hebcal?cfg=rss` page
URL (and its guids) keeps the request's key order -- `PageURLs` depends on
it.

## Known differences from hebcal-web (masked by the comparison script)

1. **An untimed item's guid carries its own date.** hebcal-web dated the
   anchor (and the page's `dt=`) of a portion, holiday or Mevarchim by the
   New York midnight of its day read in the location's zone -- the day
   before, anywhere west of New York (`#20261204-parashat-vayeshev` for 5
   December), about 11% of the `/shabbat` feeds. Decided: the real date.
   Those readers see the week's untimed items once more at the switch.
2. **`i=on` on an Israel calendar's own-page links** when the request named
   no Israeli location (`/hebcal?cfg=rss&i=on`); hebcal-web omitted it.
3. **Kiddush Levana with the default location.** hebcal-web adds it only
   when the query names a location; a `/shabbat` feed falling back to New
   York has it here.
4. **An unreadable `dt`** (`dt=44352`, `dt=DD/MM/YYYY`, `dt=2021-6-18`) is a
   400, as for `/shabbat?cfg=json`; hebcal-web served this week. 47 of the
   37,090 production URLs. Decided: keep the 400.
5. Minutes of zmanim (noaa-go against `@hebcal/core`).
6. **`/etc/hdate-he-x-NoNikud.xml`** writes the date in Hebrew letters, like
   `hdate-he`; hebcal-web gave digits and the month.
7. **`/sedrot/` in `s`, `ashkenazi`, `ashkenazi_romanian`** names the month in
   English; hebcal-web's dayjs had no such locale and fell back to Hebrew
   (`5 דצמבר 2026`). Those guids change once. The `/etc/dafyomi` and
   `/etc/myomi` descriptions in those languages likewise (no guid there).
8. Escaping: everything is escaped by `encoding/xml`; hebcal-web wrote titles
   and descriptions raw (a bare `&` made the document invalid) and wrapped
   markup in CDATA. Equivalent once parsed.
9. The Daf Yomi guid's `dt` is the New York day the reading is for;
   hebcal-web used the UTC date, naming tomorrow after 7pm.
10. `/hebcal?cfg=rss` has the JSON form's `Cache-Control` and ETag;
    hebcal-web sent none.
11. **Guids, December 2026.** A weekly portion's guid is its dated page with
    no anchor (hebcal-web: `/sedrot/vayeshev-20261205#20261205-parashat-vayeshev`),
    and the `/sedrot/` feeds anchor the untranslated description rather than
    the localized title and date (hebcal-web:
    `#20261205-januc-2-velas-5-diciembre-2026`). Decided; those readers saw
    the affected items once more at the switch. Not masked by the comparison
    script: expect these guids to differ.
12. **Sefaria links on `/etc/dafyomi` and `/etc/myomi`** (the item and the
    channel) carry `utm_source=hebcal.com&utm_medium=rss`, as every other
    external link does; hebcal-web sent them bare.
