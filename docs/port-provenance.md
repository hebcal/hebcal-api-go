# Port provenance: Go symbol → JS source

Where each Go symbol came from. `src/*` is `hebcal-web`; `@hebcal/*` is the npm
package. This is the lineage that used to live in the doc comments. Add rows as
more code is ported.

## Routes and where they came from

- the Hebcal.com **REST APIs** — `/converter`, `/zmanim`, `/shabbat`, `/geo`,
  `/complete` — ported from [hebcal-web](https://github.com/hebcal/hebcal-web)'s
  `src/converter.js`, `src/zmanim.js` and `src/shabbat.js`;
- the **leyning API** — `www.hebcal.com/leyning?cfg=json` — ported from
  `src/leyning.js`;
- the **calendar API** — `www.hebcal.com/hebcal?cfg=json|fc|ics|csv|e|e2`
  (and any other path beginning `/hebcal`), ported from `src/hebcal.js` and
  `src/calendar.js`; the HTML page stays on hebcal-web;
- the **RSS feeds** — `/shabbat?cfg=r`, `/hebcal?cfg=rss`, `/sedrot/*.xml`,
  `/etc/hdate-*.xml`, `/etc/{dafyomi,myomi}-*.xml` — ported from
  `src/rss.js`, `src/rssCommon.js`, `src/parshaRss.js`, `src/dafYomiRss.js`,
  `hdateXml` in `src/hdate.js` and their views;
- the **converter page** — `www.hebcal.com/converter` as HTML, ported from
  `src/converter.js` and `views/converter.ejs`;
- the **fridge page** — `www.hebcal.com/shabbat/fridge.cgi`, a year of
  candle-lighting times as an HTML page or `cfg=csv`, ported from
  `src/fridge.js` and `views/fridge.ejs`;
- the **Shabbat widgets** — `www.hebcal.com/shabbat?cfg=i|i2|j` — ported
  from `shabbatApp()`'s widget branches in `src/shabbat.js`,
  `views/shabbat-js.ejs`, `views/shabbat-iframe.ejs` and
  `views/partials/shabbat-items.ejs`;
- the **Yahrzeit iCalendar feeds** — `download.hebcal.com/v2/y/…ics` and its
  two older spellings, and the saved `/v3/<ulid>/…ics` calendars read from
  MySQL — ported from `@hebcal/icalendar` (as `pkg/icalendar`) and
  `src/yahrzeitDownload.js`; and the **zmanim feeds** -- `/zmanim`,
  `/zmanim2` and `/sunrs` -- ported from `src/zmanimDownload.js`; and the
  **holiday feeds** -- `download.hebcal.com/v4/…ics` and its two legacy
  spellings -- ported from `src/hebcal-download.js` and `src/icalCommon.js`;
- the **PDF calendars** — `download.hebcal.com/v4/…pdf` (and its legacy
  `/v2/h/…pdf` spelling) and `www.hebcal.com/holidays/hebcal-<year>.pdf`.

**The PDF calendars** (`internal/service/pdf`, `internal/service/holidaypdf` and
the PDF routes in `internal/handler`) began as a port of hebcal-web's
`src/pdf.js`, `src/holidayPdf.js` and `src/hebcal-download.js`, which drew with
pdfkit and fontkit. That JavaScript implementation has been retired, so its
Go↔JS mapping is no longer kept here and the Go code is the only source of
truth; `git log` has the history. The tables below cover the code the PDF path
shares with the CSV and iCalendar feeds, which are still tracked against their
JavaScript sources.

## `internal/service/download/params.go` — `deserializeDownload.js` + parts of `makeDownloadProps.js`

| Go | JS source |
|---|---|
| `ParamsFromMessage`, `Params` struct | `deserializeDownload()` → the calendar-relevant parts of `makeDownloadProps.js`; writes straight to `hebcal.Options` instead of a query map |
| `maxNumYears` (10) | `getNumYears()` in `src/calendar.js` |
| Hebrew-year month → `Start`/`End` | `startEndHebrew()` (`@hebcal/core` `getStartAndEnd.js`), with `makeHebcalOptions`' 1-12 month check |
| `decodeBase64` | Node `Buffer.from(s,'base64')` permissiveness |
| Shabbat Mevarchim implication (RC + specialShabbat + sedrot) | `src/calendar.js` sets the `SHABBAT_MEVARCHIM` query-mask bit |
| Gregorian vs Hebrew alt-date branch | `src/calendar.js` sets `addHebrewDates` only when `!hebrewMonths` |
| `SuppressHavdalah` when `M=off` & `m=0` | `deserializeDownload.js` `q.m = havdalahMins`; `@hebcal/core` `calendar.js` drops HavdalahEvent when `havdalahMins===0` |
| `location.DefaultCandleMins` (18) | `DEFAULT_CANDLE_MINS` in `src/urlArgs.js` |
| `geonameIDCandleOffset` | `geonameIdCandleOffset` in `src/urlArgs.js` |
| `location.DefaultCandleMinsFor` | `locationDefaultCandleMins()` in `src/urlArgs.js` |
| `applyIsraelCandleMins` | Israel branch of `src/calendar.js` |
| `setLocation` "location ⇒ candle-lighting" | `if (location) options.candlelighting = true` in `src/calendar.js` |
| `parseISODate` | `makeDownloadProps` date handling before `@hebcal/core` |
| `OutOfRangeError` / 410 | `hebcal-download.js` |
| `NotFoundError` / 404 | `getLocationFromQuery` |
| `applyLocation` | `getLocationFromQuery` + `@hebcal/geo-sqlite` |
| legacy `cityName` branch | `downloadHref2` sets `cityName` only alongside `geoPos` |
| `holidayMask`, `majorHolidayMask` | `optsToMask` / `getMaskFromQuery()` in `src/calendar.js`; hebcal-web never sets `noHolidays` (`maj=off` becomes `noMajor`, which `@hebcal/core` ignores), so `NoHolidays` must not be derived from `major` |
| `fastTimeFields` / `setFastTimes` | `deserializeDownload.js`'s fast fields + `floatToString()` (`toPrecision(6)`), then `getFastTimeOpts()` |

## `internal/service/download/v2.go` — `downloadHref2()` (`src/makeDownloadProps.js`)

Whole file = `parseV2Path()` (`src/app-download.js`) + `downloadHref2()`, minus
the base64 encode. `v2Query.on/off/empty/truthy/getInt/getFloat` ←
`makeDownloadProps.js` `on()` / `urlArgs.js` `off()` / `empty.js` `empty()` /
bare `if (q.x)` / `getInt()` / `Number.parseFloat()`. `primaryGeoKeys`,
`allGeoKeys`, `geoKeysToRemove`, `normalize` ← `urlArgs.js` lists +
`getGeoKeysToRemove()` + `urlArgsObj()`. `applyV2Location`'s default (deg/min)
branch ← `getLocationFromQuery` legacy branch, and is a **deliberate divergence
from the 301**. `applyV2DailyLearning` ← `downloadHref2`'s `dailyLearningConfig`
loop. The fast fields ← `downloadHref2`'s `getFastTimeOpts(q)` block; the
fast keys in `geoKeysToRemove("none")` ← `fastTimeKeys` in `getGeoKeysToRemove()`. `checkISODate` ← `isoDateStringToDate()` 400 guard.
`typeaheadZip` ← the `city-typeahead` → `zip` lines at the top of
`getLocationFromQuery` (`src/location.js`); the `a=on` → `lg=a` rewrite ←
`makeHebcalOptions`' `options.ashkenazi && empty(query.lg)` (`src/calendar.js`).

## `internal/service/download/cgi.go` — `makeHebcalOptions(query)` path

`makeHebcalOptions(query)` ≡ `ParamsFromMessage(downloadHref2(query))` (the
equivalence `v2.go` was measured to hold), so `ParseCGIPath` builds the same
`v2Query` and runs `DecodeV2`. `normalizeCGIQuery` ← the CGI half of
`fixup2`'s querystring rewriting (`;` separator, double-encoded `%3B`,
Latin-1 `unescape()`). `applyLegacyParams` (also run by `ParseV2Path`) ← `makeHebcalOptions`
pre-read rewrites (`nh=on` expansion, lowercase `m=on`).
`jsutil.Unescape` ← JavaScript `unescape()`.

## `internal/service/download/querylog.go`

`MessageToQuery`, `queryBuilder` ← `deserializeDownload.js`
field-for-field, the learning flags in `dailyLearningConfig.json` order. `formatFloat` ← JS
`String(number)`. `queryBuilder.set()` encoding ← `encodeURIComponent` (spaces
as `%20`, not `+`).

## `internal/webconfig/`, `internal/service/download/series.go`, `learning.go`, `links.go`

`internal/webconfig/site.go` holds `package.json`'s `config` (asset names) and
`views/partials/critical-converter.css`. `internal/webconfig` embeds `src/dailyLearningConfig.json` and
`src/staticCalendars.json` verbatim; `staticWebsiteOnly` ← `ignoreOpts` in
`src/staticCalendars.js`. `series.go` derives from the first what
hebcal-web reads from it: `learningSchedules` ← `makeHebcalOptions`'
`dailyLearning` options (`dailyLearningOptName`, so `dw` is
`dafWeeklySunday`), `inDayOrder` / `LearningOrder` ← the order
`options.dailyLearning` iterates (`929` first, an integer-like key), and
`fallbackSeries` the entries with no `github.com/hebcal/learning` schedule,
fetched by `queryParam` (readings-svc's codes, also hebcal-web's `/hebcal`
query params). `webconfig.SeriesKey` ← `dailyLearning.js`'s
`cat0 === 'yerushalmi' ? cats.join('-') : cat0`. `canonicalLearningURL` ← strips `@hebcal/rest-api`'s
`utm_*` tracking. `links.go` UTM defaults ← `appendIsraelAndTracking`.
`shortenSedrot`'s trim-to-`/s/` fallthrough ← `@hebcal/rest-api`. `appendParams`
ordering ← `URLSearchParams` emission order.

## `internal/service/csv/` — `src/csv.ts` (`@hebcal/rest-api`) + `src/parshaCommon.js`

`Header` ← `CSV_HEADER`. `category` ← `CATEGORY`. `eventToCSV` / `formatRow` ←
`eventToCsv()`. `formatTime` ← `reformatTimeStr(ev.eventTimeStr, ' PM', options)`.
`shouldRenderBrief` ← `shouldRenderBrief()` (`common.ts`). `eventCategories` ←
`getEventCategories()`. `holidayDescription` ← `getHolidayDescription(ev, true,
locale)`. `memo` ← `options.memo || ev.memo || getHolidayDescription() ||
linkedEvent.render()`. `ownMemo` ← `ev.memo`, which hebcal-go carries as `event.Memo`. `parshaMemo` ← `getCsvParshaMemo()`. `Render` ←
`eventsWithParshaToCsv()` + `byteOrderMark()` (now unconditional).
`numYears` ← `getNumYears()` + `maxNumYear` (`src/calendar.js`).
`learningToCSV` renders readings-svc's classic-API items.

## `pkg/icalendar/` — `@hebcal/icalendar` (hebcal-icalendar 7.0.6)

`FoldLine` / `writeFolded` ← `foldLine()` (`src/foldLine.ts`); `clusterStart`
← its `Intl.Segmenter` `containing()` lookup. `Event.write` ←
`IcalEvent.getLongLines()`; `Event.startEnd` ← the constructor's
DTSTART/DTEND half and `formatTimedStartEnd()`. `Calendar.writePreamble` ←
`makeIcalPreamble()`; `Calendar.Marshal` ← `icalEventsToString()`. `Escape` ←
`IcalEvent.escape()`; `FormatUTC` ← `makeDtstamp()`; `Date.String` ←
`formatYYYYMMDD()`. `Alarm` and the three `Alarm…` defaults ← `getAlarm()`.
`DefaultUID` ← `getUid()`; `Murmur32Hex` ← `murmur32HexSync`
(`@hebcal/murmurhash3`). `ZoneInfo.VTimezone` ← `getVtimezone()` (which
slices fixed line numbers; this finds the component). The PRODID's version is
`config.APIVersion` (the one deliberate `pkg/` → `internal/` import); tests mask it. **Not ported, on purpose** (see "pkg/icalendar
is a serializer"): the rest of the `IcalEvent` constructor -- render/brief,
emoji, `CATEGORY`, `appendHebrewToSubject`, `locationName` -- and
`appendTrackingToUrl`, `eventsToIcalendar`'s `getCalendarTitle` default.

## `internal/service/yahrzeit/` — `yahrzeitDownload.js`, `yahrzeitEvents.js`, `yahrzeitCommon.js`

| Go | JS source |
|---|---|
| `ParseRequest` | `fixup2` + `fixup3` + the `/v2` branch in `src/app-download.js` |
| `ParseQuery`, `jsutil.QueryUnescape` | Koa's `ctx.query` (`node:querystring`), first value of a repeated key |
| `jsutil.Unescape` | JavaScript `unescape()` |
| `decodeBase64ASCII` | `Buffer.from(s, 'base64').toString('ascii')` |
| `Calendar.ICS` | the `.ics` branch of `yahrzeitDownload()` + `makeIcalOpts()` (`src/urlArgs.js`) + the `IcalEvent` constructor's emoji/category choices |
| `Calendar.Variant` | the `attrs` `yahrzeitDownload()` gives `checkFreshETag()` |
| `Calendar.placeholder` | `makeDummyEvent()` |
| `googleLocation` | `makeLocation()` + `Location.legacyTzToTzid()` |
| `calendarTitle`, `anniversaryTypes` | `makeCalendarTitle()`, `getCalendarNames()`, `summarizeAnniversaryTypes()`, `getAnniversaryTypes()` |
| `numYears`, `includeNumber`, `entryIDs`, `entryFor`, `anniversaryType` | `getNumYears()`, `includeAnniversaryNumber()`, `getYahrzeitIds()`/`getMaxYahrzeitId()`, `getYahrzeitDetailForId()`, `getAnniversaryType()` |
| `rangeFor` | `getDateRange()` + `getDefaultStartYear()` |
| `makeEvents` | `makeYahrzeitEvents()` + `getEventsForId()` |
| `makeEvent`, `makeSubject`, `makeMemo` | `makeYahrzeitEvent()`, `makeSubject()`, `makeMemo()` |
| `makeReminder` | `makeReminderEvents()` + `getAlarmTime()` |
| `makeYizkorEvents`, `editMemo` | `makeYizkorEvents()`, `makeEditMemo()` |
| `candlesWhen` | `lightCandlesWhen()` (`src/common.js`) |
| `dayAndMonth` | `hd.render('en', false)` with a smart apostrophe |
| `hdate.GetYahrzeit` / `GetBirthdayOrAnniversary` | `yahrzeit()` / `birthdayOrAnniversary()` (`@hebcal/hdate`); in github.com/hebcal/hdate, not hebcal-go |

`Calendar.CSV` ← the `.csv` branch of `yahrzeitDownload()` (`reminder =
false`, no look-back filter, `Boolean(query.euro)`), with `eventsToCsv()`'s
columns (`Personal`, show-time-as 3) written by `csv.Document`.

`saved.go` `NewSavedRequest` ← `getDetailsFromDb()` (`yahrzeitDownload.js`)
+ `getYahrzeitDetailsFromDb()` (`yahrzeitCommon.js`) + the `{...details,
...ctx.request.query}` merge; `expandRow` ← its x/t/s loop; `SavedID` ←
`path.substring(4, 30)`. `internal/repository/yahrzeitdb` ← the SELECT, the
`downloaded` UPDATE and the `yahrzeit_atime` REPLACE there, and the pool in
`src/db.js`. `config.ReadINI` ← hebcal-web's `hebcal-dot-com.ini` reading
(`createBaseApp`).

`internal/handler/yahrzeit.go` ← the headers `yahrzeitDownload()` sets and
does not set (`Vary: User-Agent`, attachment on `dl=1`, no Cache-Control);
`yahrzeitCSV` ← its `.csv` branch (`text/x-csv`, no ETag).

## `internal/service/zmanim/feed.go` — `src/zmanimDownload.js` + `src/zmanimCommon.js`

`FeedKindFor` / `days` ← `zmanimIcalendar()`'s path tests and durations.
`NewFeed`'s today ← `nowInTimezone()`. `compute` / `computeTimes(…, klAtNight)`
← `getTimesForRange()` / `getTimes()` with `roundMinute` and the Kiddush
Levana alos/tzeit adjustment. `hasSolarTimes` ← `hasSolarTimes()`.
`timedEvents` ← `makeEvents()` + `makeTimedEvent()`; `allDayEvents` ←
`makeAllDayEvents()`. `place` ← `IcalEvent.getUid()`'s
`getGeoId() || makeAnchor(getName())`. The PRODID language,
`model.LocaleLanguage(model.AliasLocale(lg))` ← `makeIcalPreamble()`'s
`localeMap` after `lgToLocale`.
`zmanTitle` / `zmanMemo` ← `Locale.lookupTranslation(TITLE_PREFIX + zman, 'en')`
and its `MEMO_PREFIX` twin, over hebcal-web's `po/*.po` as carried by
github.com/hebcal/locales. `handler.zmanimFeed` ← the headers `zmanimIcalendar()`
sets (`CACHE_CONTROL_7DAYS` after the 400s; `checkFreshETag` with `dt`).

## `internal/service/ical/` — the rest of the `IcalEvent` constructor + `src/icalCommon.js`

`Event` ← the `IcalEvent` constructor's subject (`shouldRenderBrief`, emoji
prefix/suffix, `appendHebrewToSubject`), `CATEGORY` table (`categories`),
`locationName` for learning (`seriesNames`, the `@hebcal/learning` events'
`category`), CHAG → OOF, `getAlarm()`, `getUid()` (`uidDesc` ← `getDesc()`).
`Memo` ← `createMemo()`; `ownMemo` ← `ev.memo`; the Omer branch ←
`getTodayIs()` / `sefira()`, via hebcal-go's `TodayIs` / `Sefira`.
`LearningLink` ←
`appendTrackingToUrl()`. `download.ParshaSummary` ← `getParshaSummary()` +
`makeSummaryHtml()` (`src/parshaCommon.js`); `download.HolidayDescription` ←
`getHolidayDescription()` (`@hebcal/rest-api` 7.3.3, parsha guard and
`normalize()` included) and, with `firstSentence` false and the English
fallback, `localizedHolidayDescription()`. `download.EventLink` ←
`appendIsraelAndTracking()` + `shortenSedrotUrl()` (moved from `pdf/links.go`).
`download/holidayid.go` and the handler's `shortHolidayURL` are new here: the
`/h/<hyear>/<id>` links have no JS counterpart.

## `internal/service/ical/feed.go`, `kiddushlevana.go`, `torahmemo.go` -- `src/hebcal-download.js`, `src/icalCommon.js`

`Service.Parse` / `Generate` ← `hebcalDownload()` and `makeHebrewCalendar()`
(`download.NumYears` ← `getNumYears()`); `Service.Marshal` ← the rest of
`hebcalDownload()` and `icalEventsToString()`. `calendarTitle` ←
`getCalendarTitle()` (`@hebcal/rest-api`); `campaignName` ← its `campaignName()`;
`subscriptionTitle` ← `makeIcalOpts()` with `makeCalendarSubtitleFromOpts()` and
`queryDescription()` (`download.ICSQuery.OptionNames`, from `queryToName` and
`queryLongDescr` in `src/urlArgs.js`). `Service.Limit` ←
`limitIcsFeedLength()` and `makeTruncationNoticeEvent()`; `placeholder` ←
`makeDummyEvent()`. `Event`'s timed half and `Options.omerAlarm` ← the
`IcalEvent` constructor and `addLocationOmerAlarms()`, its 7.083° fallback ←
`makeOmerEvent()` (`@hebcal/core`); `kiddushLevanaMemo` ←
`makeKiddushLevanaMemo()` (`src/kiddushLevanaMemo.js`, dates by
`klDateFormats`). `handler.icsDownload` ← the headers `hebcalDownload()` sets and
the dispatcher's 14-day `Cache-Control`.

## `internal/service/staticcal/`, `cmd/hebcal-static-ical/` — `src/staticCalendars.js`, `src/makeStaticCalendars.js`, `src/kindness.js`

`Feeds` / `buildFeeds` ← `buildAllCalendars()` over `src/staticCalendars.json`
and the `downloadSlug` entries of `src/dailyLearningConfig.json`
(`staticFeed` ← `buildRegularCalendar()`'s options, `learningFeed` ←
`buildLearningCalendar()` + `makeIcalOpts()`, the `chofetz-chaim` slug test
included). `Window` ← `getStartAndEnd()`. `Render` ←
`buildRegularCalendar()` / `buildLearningCalendar()` + `renderCalendar()`
(`publishedTTL` P7D, `utmCampaign` `ical-<file>`). `renderChofetzChaim` ←
`ChofetzChaimShemiratHaLashonEvent` + `buildChofetzChaimCalendar()`.
`Kindness` ← `src/kindness.js` (+ `areyvut-kindness-a-day.json` as
`kindness.json`). `cmd/hebcal-static-ical` ← `makeStaticCalendars.js`'s
wrapper (`TODAY` to the minute, file mtimes).
`gen-static-ical.sh` ← hebcal-web's, minus the two `node` steps, plus that
wrapper's compression.
`handler.staticICal` / `serveStatic` ← `sendStatic()` in `src/app-download.js`
(koa-send's `.br`/`.gz` selection and `Last-Modified`, `CACHE_CONTROL_7DAYS`,
`DOCUMENT_ROOT`) + `koa-conditional-get`.

## `internal/handler/download.go`

`writeDownloadError` ← hebcal-web's status mapping (shared by `csvDownload`,
whose `Content-Disposition` ← Koa's `ctx.attachment()`). `writeCalendarError` ←
`getLocationFromQuery`'s 404/400 split.

## `internal/handler/` (JSON routes)

| Go | JS source |
|---|---|
| `converter.go` date-less redirect | `src/converter.js`'s noCache/message check; HEAD parity and `cfg=xml` preservation are deliberate fixes |
| `converter.go` `redirectConverterNoCache` | `src/converter.js`; the API's redirect goes by New York, not the caller's location |
| `converter.go` `withAmpersands` | the `;` handling of hebcal-web's query parsing middleware |
| `converter_page.go` `converterPage` | `hebrewDateConverter()` (`src/converter.js`): headers, 400 page |
| `converter_page.go` `redirectConverterToday`, `visitorLocation` | the noCache branch of `hebrewDateConverter()`, `getBeforeAfterSunsetForLocation()` and the location from the `C` cookie or GeoIP |
| `converter_page.go` `siteCSP`, `hebrewFontPreload` | the CSP of `src/app-www.js` and the page's `Link` header |
| `geo.go` `/geo` route | `src/router.js` `/geo` (`getLocationFromQuery` serialized by Koa). Not a port any more: no location is 400 here (204 there), and coordinates give the nearest places (`geodb.Nearest`, new) |
| `shabbat.go` default New York | hebcal-web default when no location given |
| `shabbat.go` locale validation | `makeHebcalOptions`'s `Locale.useLocale` throw; `/shabbat`-only |
| `shabbat.go` yto-after-empty-check | **deliberate divergence** — production filters before its check and 400s |
| `shabbat.go` `queryClock` | `options.hour12 = !off(query.h12)` |
| `shabbat.go` `writeShabbatBody` JSONP | `jsonpBody()` in `src/common.js` |
| `zmanim.go` `checkMelacha` | `checkMelacha()` in `zmanim.js` |
| `shorturl.go` (whole file) | `src/shortUrlRedir.js`; `utmSourceFromRef` ← `utmSourceFromRef()`/`isTrustedHostname()` (`src/common.js`); the query string is a plain `url.Values`, so the `Location` sorts its parameters (`URLSearchParams` keeps insertion order), escapes `*` rather than `~`, and repeats a duplicated key rather than comma-joining it -- **deliberate**: Varnish `std.querysort()`s and strips `utm_*` before the destination is fetched, so none of it is observable; `yyyymmdd` ← `dayjs(hd.greg()).format('YYYYMMDD')` (proleptic); `numParshiot` ← `@hebcal/core`'s 54-entry `parshiot`. The GET/HEAD-only 405 is a **deliberate divergence**: hebcal-web redirects any method |

## `internal/service/converter/`

`parse.go` `ParseQuery` ← `parseConverterQuery()` (`src/converter.js`).
`parseStartAndEnd` ← `getStartAndEnd()` (`src/dateUtil.js`). `render.go`
`RenderCSV` / `FutureYearsHeb` ← `dateConverterCsv()` / `makeFutureYearsHeb()`
(`src/converter.js`).
`events.go` `getEvents` / `parshaEvents` / `omerEvents` ← `getEvents()` /
`getParshaEvents()` / `makeOmer()` (`src/converter.js`); `hasHolidayReading`
approximates `@hebcal/leyning` `getLeyningOnDate()` (`fullkriyah && !parshaNum`).
`event.go` `renderEvent` ← `renameChanukah()` (`src/converter.js`).
`page.go` `RenderPage` ← the property building of `hebrewDateConverter()`;
`futureYearsGreg` ← `makeFutureYearsGreg()`; `page.html.tmpl` ←
`views/converter.ejs`; `chrome.html.tmpl` ← the shared head, navbar and footer
partials. `shortdates.go` is dayjs's locale data, by
`tools/dump-short-weekdays.mjs`. `cache.go`
`yearMemo` ← `@hebcal/core`'s `getHolidaysForYear_` `QuickLRU` memo (`maxSize: 120`).

## `internal/service/zmanim/` — `getZmanim` (`src/zman.js`)

`zmanim.go` `package` / `Times` ← `getZmanim` / `Times()`. The
`TIMES` / `TZEIT_TIMES` tables and their order ← `zman.js`. `RoundTime` ←
`@hebcal/core` `Zmanim.RoundTime`. `formatISOWithTimeZone`'s `null` ← `zman.js`
emitting `null` for a time that does not occur. `dates.go` `ParseMelachaDate` ←
JS `new Date(dateStr)` + the location-offset fixup (`im=1` branch). `StartAndEnd`
← `getStartAndEnd()` (`src/dateUtil.js`). `ExpiresTomorrow` ← `expires()` in
`zmanim.js`.
`moladTimes` ← `@hebcal/core` `Zmanim.getZmanMolad()`,
`getTchilasZmanKidushLevana3Days()`/`7Days()`,
`getSofZmanKidushLevanaBetweenMoldos()`, `getSofZmanKidushLevana15Days()`
(called with no `alos`/`tzais`, so unadjusted), ported to hebcal-go's
`zmanim` and `molad` packages; hebcal-web's `/zmanim` has no counterpart, so
this is an addition rather than a parity target. `ceilMinute` /
`floorMinute` ← `KiddushLevanaEvent.ts`'s rounding of the same times.

## `internal/service/shabbat/` — `shabbatApp` (`src/shabbat.js`)

| Go | JS source |
|---|---|
| package `shabbat` | `shabbatApp` in `src/shabbat.js` |
| `QueryDate` | `getTodayDate()`; `date`/`start` are added here |
| `QueryLang` | `makeHebcalOptions()`'s `a=on` → `lg=a` rewrite; `/shabbat`-only |
| `WeekRange` | `shabbatWeekRange` + `getStartAndEnd` (`src/dateUtil.js`) |
| `Options` / `setCandleOptions` | `makeHebcalOptions()` precedence + `shabbatApp()` default |
| `location.DefaultCandleMinsFor` | `locationDefaultCandleMins()` (`src/urlArgs.js`) |
| `FilterYomTovOnly` | `makeHebrewCalendar()`'s `yto` filter |
| `title` | `getCalendarTitle` |
| `item` | `@hebcal/rest-api` `eventToClassicApiObject` (key order) |
| `holidayMemo` | `getHolidayDescription` |
| `moladObj` | `eventToClassicApiObject`'s molad member |
| `moladInstant` | `getMoladAsDate()` (`@hebcal/core`), via hebcal-go `molad.Instant()` |
| `MevarchimMoladMemo` | `MevarchimChodeshEvent.memo`, via hebcal-go `event.RenderMolad` |
| `eventBasename` | `@hebcal/core` `basename()` |
| `categoriesOf` | `@hebcal/rest-api` `getEventCategories` + `@hebcal/core` `getCategories` |
| `baseCategory` | `@hebcal/core` `Event.getCategories`'s `flagToCategory` table |
| `reformatTimeStr` | `@hebcal/core` `reformatTimeStr`, via hebcal-go `event.ReformatTimeStr` |
| `normMonth` | `hdate` `Tammuz` vs `@hebcal/core` `Tamuz`; keeps `Tzom Tammuz` |
| `dates.go` `ExpiresAfterWeek` | `expiresSaturdayNight`, derived from the window rather than the clock |

## `internal/service/hebcalapi/`, `internal/handler/hebcal.go` — `src/hebcal.js`, `src/calendar.js`

| Go | JS source |
|---|---|
| `handler.hebcal` | `hebcalApp()` + `renderJson()` (`src/hebcal.js`); `longCacheCtrl()` for the 7-day / 9-hour Cache-Control; no `processCookieAndQuery` (deliberate) |
| `Server.fallback` | the router's `rpath.startsWith('/hebcal')` (`src/router.js`) |
| `handler.hebcalICS`, `Feed.Truncate` | `renderIcal()`: `makeIcalOpts()` + `makeIcalendar()`, `maxEventsIcsSub`; rendered by `internal/service/ical` (the download feeds' renderer) |
| `handler.hebcalCSV`, `csv.Service.Generate` | `renderCsv()`: `eventsWithParshaToCsv()` (`src/parshaCommon.js`); rendered by `internal/service/csv` |
| `Request.OutOfRange` | `checkYearRange()` |
| `Request.DownloadFilename` | `getDownloadFilename()` (`@hebcal/rest-api`) |
| `Request.DownloadParams`, `download.Params.SetLocationNames` | the options `makeIcalendar()` / `eventToCsv()` read from `makeHebcalOptions()` |
| `FullCalendar`, `fcEvent`, `fcDescription`, `fcLearning` | `renderFullCalendar()` + `eventToFullCalendar()` (`src/fullcalendar.js`), `makeEventMemo()` (`src/eventMemo.js`) |
| `LegacyJS`, `fullTitle`, `shortenURL`, `LegacyJSYears` | `renderLegacyJavascript()`, `shortenUrl()` (`src/common.js`), `options.numYears = 2` |
| `formDefaults`, `withDefaults` | `hebcalFormDefaults`, minus the cookie |
| `newQuery` | `cleanQuery()` (`src/cleanQuery.js`) |
| `Parse`, `parseOptions` | `makeHebcalOptions()` (`src/calendar.js`) |
| `defaultYear` | `getDefaultYear()` (`src/dateUtil.js`) |
| mask handling | `getMaskFromQuery()`; mask 0 → `event.User` |
| learning drop outside the range | `dropDailyLearningOutsideRange()` |
| `estimateEventsPerYear`, `maxRangeYears`, `clampRange` | `estimateEventsPerYear()`, `maxRangeYears()`, `clampDateRange()` |
| `finishYear` | `makeHebcalOptions()`'s year/month → `@hebcal/core` options, `getNumYears()` |
| `Response`, `title` | `myEventsToClassicApi()` + `eventsToClassicApi()` (`@hebcal/rest-api`), `getCalendarTitle()` |
| `newItem`, `memo`, `memoIn`, `link`, `learningLink` | `eventToClassicApiObject()` (`@hebcal/rest-api`) |
| `omerObj` | the classic API's `omer` member; the words from hebcal-go's `OmerEvent.AnaBekoachWord` etc. (`@hebcal/core` `omer.ts`) |
| `isoWithOffset` | `Zmanim.formatISOWithTimeZone()` / `timeZoneOffset()` |

## `pkg/rss/`, `internal/service/rssfeed/`, `internal/handler/rss.go` — `src/rss.js`, `src/rssCommon.js`, `src/parshaRss.js`, `src/dafYomiRss.js`, `src/hdate.js`

| Go | JS source |
|---|---|
| `rss.Channel`, `rss.Item`, `rss.Marshal` | the RSS 2.0 skeleton in `eventsToRss2()` (`src/rss.js`), `views/hdate-xml.ejs`, `views/dafyomi-rss.ejs` |
| `rss.Date` | `Date.toUTCString()` |
| `rssfeed.Feed.Channel`, `Copyright`, `Language` | `eventsToRss2()`: title, `localeMap`, copyright year |
| `rssfeed.Feed.Items`, `item`, `eventEntry`, `learningEntry`, `memo` | `eventToRssItem2()` (`src/rss.js`), `getLinkAndGuid()` (`src/rssCommon.js`), `makeEventMemo`-style memo choice |
| `rssfeed.HolidayDescription` | `getHolidayDescription()` |
| `rssfeed.Sedrot`, `SedrotEvents`, `sedrotMemo`, `dayMonthYear` | `parshaRss()` (`src/parshaRss.js`) |
| `rssfeed.HebrewDate`, `hdateMonthArg` | `hdateXml()` (`src/hdate.js`) + `views/hdate-xml.ejs` |
| `rssfeed.Learning` | `dafYomiRss()` (`src/dafYomiRss.js`) + `views/dafyomi-rss.ejs` |
| `handler.sedrotRss`, `handler.etcRss`, `feedDay`, `feedLang`, `writeFeed` | the `/sedrot/*.xml` and `/etc/*.xml` routes in `src/router.js`, `expiresSaturdayNight()`, the midnight `Expires` |
| `handler.shabbatRSS`, `pubDateOff` | `shabbatApp()`'s `cfg=r` branch (`src/shabbat.js`) |
| `shabbat.PageQuery`, `havdalahDegAsked` | `makeGeoUrlArgs()` / `urlArgs` for the Shabbat page (`src/urlArgs.js`) |
| `shabbat.FeedTitle`, `shabbat.Heading` | `'Shabbat Times for ' + compactLocationName` (`src/shabbat.js`); `title` and `h3title` |
| `handler.shabbatWidget` | `shabbatApp()`'s `cfg=i\|i2\|j` branches; `tgt` from `makeOptions()`'s `{tgt: '_top', ...query}`, `utmSource` from `utmSourceFromRef(ctx) \|\| 'shabbat1c'` |
| `shabbat.Widget.Render`, `widget.html.tmpl` | `views/shabbat-js.ejs` (`fragment`), `views/shabbat-iframe.ejs` (`iframe`), `views/partials/shabbat-items.ejs` (the items) |
| `shabbat.Widget.item`, `widgetItem` | `eventToItem()` in `src/shabbat.js` (its widget branch: `appendIsraelAndTracking` with `js-<cfg>` and `s1c-<campaign>`); title and time via the JSON item's `itemTitle` and `clockTime` |
| `geodb.Location.GeoID` | `Location.getGeoId()` (`@hebcal/core`) |
| `shabbat.widgetDate`, `model.DateLanguage` | dayjs `format('dddd, MMM D')` (`MMMM` for Hebrew) in the `localeMap` language (`src/lang.js`) |
| `shabbat.documentWrite` | the `cfg=j` `split('\n').map(... 'document.write("' ...)` |
| `model.ISOWithOffset` | `Zmanim.formatISOWithTimeZone` (`@hebcal/core`) |
| `location.GeoQuery` | the location half of `makeGeoUrlArgs()` (also the fridge page's) |
| `handler.hebcalRSS` | `renderRss()` (`src/hebcal.js`) |
| `hebcalapi.Request.PageURLs`, `pageQuery`, `orderedQuery` | `urlArgs()` + `urlArgsObj()` over the query `makeHebcalOptions()` rewrote (`src/urlArgs.js`, `src/calendar.js`) |
| `hebcalapi.Request.Title`, `titleFor` | `getCalendarTitle()` |
| `download.EventLinkFrom` (non-shortened www.hebcal.com branch) | `appendIsraelAndTracking()` (`@hebcal/rest-api`) |
| `model.Names.MonthsAfterDay` | dayjs `format('D MMMM')` (genitive in ru, uk, pl) |
| `jsutil.CleanQueryValue` | `cleanQuery()`'s character strip |

## `internal/service/fridge/`, `internal/handler/fridge.go` — `src/fridge.js`, `views/fridge.ejs`

| Go | JS source |
|---|---|
| `ParseYear`, `hebrewYear`, `InWindow` | `getStartAndEnd()`, `checkYearInRange()` / `yearIfInRange()`, and `fridgeShabbat()`'s `getDefaultHebrewYear()` default (`src/dateUtil.js`) |
| `New` | `makeProperties()`; the options are `shabbat.Options`, where hebcal-web runs `makeHebcalOptions()` |
| `makeItems`, `reasonFor` | `makeContents()`, rewritten: the next day's events rather than the next event in the list |
| `Calendar.rows`, `cell`, `narrowClass` | `formatItemsAsTable()`, `row()`, `td()` |
| `Calendar.HTML`, `page.html.tmpl` | `formatForHtml()`, `views/fridge.ejs` with `partials/hebrew-font.scss` inlined; `partials/analytics.min.js` left out |
| `Calendar.BaseURL` | `makeGeoUrlArgs()` (`src/urlArgs.js`) |
| `Calendar.CSV`, `CSVFilename` | the `cfg=csv` branch of `fridgeShabbat()` |
| `dateLang` | `localeMap` (`src/lang.js`) |
| `htmlCSP`, `setHTMLSecurityHeaders` | `strictContentSecurityPolicy` (`src/app-www.js`), cut down to what the page loads |
| `handler.fridgeShabbat` | `fridgeShabbat()`'s headers (`cacheControl(3)`, `checkFreshETag`) |

## `internal/service/mcp/` — `@hebcal/mcp` (`../hebcal-mcp`)

`package` / tools ← `@hebcal/mcp`'s seven tools over stateless streamable-HTTP.
The eighth, `zmanim`, has no `@hebcal/mcp` counterpart: it is
`zmanim.DayZmanim`, one day of the `/zmanim2` feed (`src/zmanimDownload.js`).
`torah-portion`'s reading summary and chag reading ←
`getLeyningForParshaHaShavua().summary` / `getLeyningForHoliday()`, via
github.com/hebcal/leyning. **The chag branch deliberately emits
more than the Node original** (`Name in Hebrew:` and `Reading:`). `reISODate` /
`parseISODate` ← JS `isoDateStringToDate`. `doYahrzeit` ← Node `doYahrzeit`.
`hebDayMonthEn` ← Node `hd.render('en', false)`. `renderEn` ← `@hebcal/core`
`render` + smart apostrophe + one-m Tamuz. `daf-yomi`'s brief render ← hebcal-go's
`dafYomiEvent.Render` (already the brief form, no `Daf Yomi:` prefix, ==
Node `renderBrief`). `errorCard` ← Node `errorCard` (non-`IsError` text).
`lines` ← Node `results.join('\n')`. The chag label for want of a reading ← hebcal-go
`sedra`'s chag-week `Parsha.Name`, the counterpart of `@hebcal/core`'s.

## `internal/repository/readings/` — the readings-svc sidecar

Replaces a hebcal-web dependency: a call out through the www front door to
`/hebcal?cfg=json` for daily learning. It answers in `@hebcal/rest-api`'s
classic-API shape. `learning.go` `learningLocale` ← `@hebcal/locales` names
(`ah`/`sh` → `a`/`s`).

## `internal/service/torahreading/`

| Go | JS source |
|---|---|
| `For` | `getLeyningForParshaHaShavua()` / `getLeyningForHoliday()` (`@hebcal/leyning`), via github.com/hebcal/leyning |
| `noReading` | `HOLIDAY_IGNORE_MASK` (`src/torahMemo.js`, later readings-svc's `torahMemo.js`) |
| `Classic`, `aliyot`, `reasonOf`, `withReason` | `formatLeyningResult()`, `formatAliyot()`, `formatReasons()` (`@hebcal/rest-api`), and the `triennial` member readings-svc's `leyning()` added from `getTriennialForParshaHaShavua()` (`@hebcal/triennial`), via github.com/hebcal/leyning/triennial |
| `Memo` | `makeTorahMemoText()` |
| `theme` | `formatHaftarahTheme()` |
| `Items`, `Range` | `getLeyning()`, `makeReadingItem()` (`src/leyning.js`), over `getLeyningOnDate()` (`@hebcal/leyning`), via `leyning.OnDate` |
| `Item`, `newItem`, `reasons`, `remarksAsReasons`, `passages` | the `Leyning` object's own shape (`getLeyningForParshaHaShavua()`, `getLeyningForHolidayKey()`, `getLeyningOnDate()`) |
| `Item.addTriennial` | the `triennial`, `triYear`, `triHaftara` and `triHaft` members `getLeyning()` adds (`src/leyning.js`) from `getTriennialForParshaHaShavua()` (`@hebcal/triennial`), via github.com/hebcal/leyning/triennial |
| `handler.leyning` | `getLeyning()`'s parameter checks and headers (`src/leyning.js`) |

## `internal/jsutil/` — JS-language-semantics compat shims

These keep their `JavaScript …` phrasing because the semantics *are* the
contract (the package is literally named `jsutil`). `ParseInt` / `ParseFloat` /
`IsoDateString` / `ISOString` ← JS `parseInt` / `Number.parseFloat` /
`Date.toISOString` (the date part, and the whole instant).
`SmartApostrophe` ← `@hebcal/core`'s event-title apostrophe. `MakeAnchor` ←
`@hebcal/rest-api` `makeAnchor()` (CSV filename slug). `json.go` `OrderedObj` ←
JS object key order (zmanim `ALL_TIMES`, classic-API items, `/geo`), and
`Marshal` ← `JSON.stringify` (no HTML escaping, nested objects included). `query.go`
`QueryGet` / `QueryEmpty` / `IsOn` ← JS `undefined`/falsy conventions and the
`booleanOpts` loop in `src/calendar.js`. `Unescape` ← JS `unescape()` (the
Latin-1 second layer of a doubly-encoded legacy query); `QueryUnescape` ←
Node's `querystring.unescape()`. `pkg/geodb/parseint.go` is a copy of
`ParseInt`, kept separate so `geodb` has no internal deps.

## `internal/httpx/`

`etag.go` `MakeETag` ← hebcal-web's murmurhash3 weak ETag, minus its
encoding-class vary and library versions (FNV-1a here; weak ETags need not
match). `httpx.go` Cache-Control consts ←
`cacheControl(days)`: 14 (`app-download.js`) and 60 (`holidayPdf.js`). `SetCORS`
← hebcal-web's cfg-param-present rule. `WriteNotFound`'s Markdown body and
`prefersMarkdown` ← `markdownErrors()` / `prefersMarkdown()`
(`src/agentDiscovery.js`), for the bare 404 only: an error with a message of
its own (an unknown location, say) stays plain text or JSON. `middleware.go` `brotliQuality` 6 ←
`app-www.js`. The Vary rule (only on a compressible body over `CompressThreshold`, the only
size that ever varies by encoding) is a **deliberate divergence** from
hebcal-web, which also sent it on small non-JSON responses such as redirects. `logAccess` ← `makeLogInfo()`; the `host`
field is a deliberate addition for the dual vhost.

## `internal/logger/logger.go`

pino-compatible JSON lines, so the access log is interchangeable with the rest
of the Hebcal.com fleet's.

## `internal/model/`

| Go | JS source |
|---|---|
| `locale.go` `AliasLocale` | `lgToLocale` map (`src/lang.js`); the result is lower-cased |
| `locale.go` `LocaleLanguage` | `makeIcalPreamble()`'s `localeMap` (PRODID language) and `localeMap` (`src/lang.js`) for the fridge page's `lang` |
| `locale.go` `LookupMemo` | `Locale.lookupTranslation('MEMO:' + key)` |
| `locale.go` `LocaleSupported` | `@hebcal/core` `Locale.useLocale()`'s accepted set after `lgToLocale` |
| `locale.go` `FixMonthSpelling` | `hdate` `Tammuz` vs `@hebcal/core` `Tamuz`; `Tzom Tammuz` exception |
| `hebdate.go` `IsoDateStringToDate` | JS `isoDateStringToDate` (format-only validate, JS-Date rollover) |
| `hebdate.go` `MakeGregDate` / `MakeHebDate` | `src/dateUtil.js` `makeGregDate()` / `makeHebDate()` |
| `hebdate.go` `YearIsSupported` | `yearIsOutsideGregRange` / `yearIsOutsideHebRange` in `src/dateUtil.js` |
| `hebdate.go` `enMonthNames` | `@hebcal/hdate`'s transliterated names (`Tamuz`, single m) |
| `hebdate.go` `MonthNameEn` / `HDMonthNameEn` / `HDateString` | classic-API `hm` / `HDate.toString()` format |
| `hebdate.go` `NewHDateLenient` | JS `new HDate(day, month, year)` rollover |
| `hebdate.go` `gematriyaMonthNames` | `src/gematriyaDate.js` |
| `calendarnames.go` | dayjs locales (`src/dayjs-locales.js`), generated into the `github.com/hebcal/locales` catalog by po2catalog (`MONTH:`, `MONTH_AFTER_DAY:`, `MONTH_SHORT:`, `WEEKDAY:`); `lg` map via `localeMap` (`src/lang.js`) |
| `gregdate.go` `MaxRangeDays` (399) | hebcal-web's `/converter` + `/zmanim` limit |
| `gregdate.go` `String` / `ReIsoDate` | JS `Date.toISOString` / the route validation regex |
| `gregdate.go` `HDateOf`, `GregDate.HDate`, `GregDateOfHDate`, `GregorianOf` | JS `Date` and `@hebcal/hdate`'s `greg`, both proleptic |
| `fasttimes.go` `SetFastTimes`, `FastTimeParams` | `getFastTimeOpts()` / `fastTimeOpts` (`src/urlArgs.js`) |

## `internal/service/location/` — `getLocationFromQuery` (`src/location.js`)

`package` / `FromQuery` ← `getLocationFromQuery`, the four query methods only
(no GeoIP, no `ladeg`/`lamin` here — those live in `download/v2.go`). `geoposLegacy`
← `src/urlArgs.js`. `fromLatLongLegacy` ← the `hasLatLongLegacy` branch.
`legacyTzToTzid` ← `@hebcal/core` `Location.legacyTzToTzid`. `makeGeoCityName` ←
the `37°25′N 122°5′W America/Los_Angeles` name. `tz.go` `TimezoneAt` ←
hebcal-web's geo-tz shape lookup when a lat/long names no tzid, done here with
`github.com/ringsaturn/tzf/v2` (`NewDefaultFinder`, built lazily); both
lat/long forms and the PDF `geoPos` branch in `params.go` use it, and the
"Timezone required" 400 is left only for a lookup that finds nothing. The two
polygon datasets can disagree near a border or offshore (tzf answers open
ocean with `Etc/GMT±N`). `render.go` `ToGeoJSON` ← Koa's
serialization of an `@hebcal/core` `Location` + `@hebcal/geo-sqlite`
`makeGeonameLocation`'s own-property order. `ToPlainObj` ← `@hebcal/rest-api`
`locationToPlainObj`.

## `pkg/geodb/` — `@hebcal/geo-sqlite` `GeoDb`

`package` / `DB` ← the `GeoDb` class (the LRU sizes are this service's own).
`LookupGeoname`'s `293396`→`293397` ← `@hebcal/geo-sqlite`'s legacy alias fixup.
ZIP `Location` carrying no `asciiname` ← hebcal-web's ZIP `Location`.
`geonameCityDescr` ← `GeoDb.geonameCityDescr`. `foldAccents` ←
`@hebcal/geo-sqlite`'s city-description dedup transliteration. `location.go`
`Is5DigitZip` ← `GeoDb.is5DigitZip`. `statenames.go` `StateNames` ←
`@hebcal/cities`. `tz.go` `ZipcodesTzMap` / `UsaTzid` ← `@hebcal/core`
`Location.ZIPCODES_TZ_MAP` / `getUsaTzid`.

## `pkg/downloadpb/doc.go`

The `Download` message / `download.proto` share a schema with the hebcal.com
download form (the form serializes against it; `downloadHref2` produces the
`/v4/` URLs). Change the two together.
