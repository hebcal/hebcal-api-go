# The converter page (`/converter`)

`internal/handler/converter_page.go` and `internal/service/converter/page.go`
serve www.hebcal.com's Hebrew date converter as HTML. It is a port of
hebcal-web's `src/converter.js` and `views/converter.ejs`. The JSON and XML
forms of the same URL are in [json-apis.md](json-apis.md); the query parsing
(`ParseQuery`), the ranges it accepts, the date and event types and the
Diaspora/Israel split (`splitEvents`) are shared with them, so a date rule
changed for one changes for all three.

**Every date is proleptic Gregorian.** 29 February 1700 does not exist (400),
14 September 1752 follows the 13th, and year 0 is 1 B.C.E. Count the days of
a month with `model.DaysInGregMonth`, never `greg.DaysIn`, whose Februaries
before 1752 are Julian.

`tools/converter-compare.py` compares the page with a local hebcal-web's as a
document -- every tag, attribute and text outside scripts and styles, the
status, the headers and the redirects -- over 3,516 URLs from Hebrew year 1 to
Gregorian 9999, before and after sunset, in Israel and the Diaspora, in every
locale. Measured (December 2026): everything agrees except the differences
below. Run it again before changing the page.

Things that are not obvious:

- **This page has the site's chrome.** `chrome.html.tmpl` holds the head,
  navbar, footer and closing scripts every page of www has; `page.html.tmpl`
  is the converter. Both are `html/template` with no `template.HTML`. When
  hebcal-web's navbar or footer changes, `chrome.html.tmpl` must follow by
  hand.
- **The stylesheet and sprite names come from hebcal-web.** `make
  sync-webconfig` copies its `package.json` config to
  `internal/webconfig/siteAssets.json` and its critical CSS to
  `critical-converter.css`; `make check-webconfig` reports drift. The files
  themselves, under `/i/`, and `/favicon.*` are not served here. A release of
  hebcal-web that bumps `mainCss` or `sprite` needs a sync here **before the
  old file is removed**, or the page loses its styles.
- **No date means a redirect to today's**, `private, max-age=1200`. The bare
  `/converter` goes by the caller's location: the `C` preferences cookie, else
  the place nearest the IP address, else New York. It adds `gs=on` after
  sunset there, and `i=on` in Israel. With any other parameter (`?lg=he`)
  it goes by New York. A POST renders today's date instead.
- **A bad request gets the page, with a 400**: the message, over today's date
  and the forms. It is not cached.
- **The ETag includes the release and the Hebrew year**, unlike a download's:
  the page names versioned assets, and says "is" or "was a leap year".
- **`i=on` changes links, not the list of events.** An event that differs is
  labelled "in Israel" or "in the Diaspora", whatever `i` says.
- **`cfg=html` and no `cfg` are the page; any other value is a 400.** On
  download.hebcal.com the page is a 421, since its links and assets are www's.
- **`;` separates parameters as `&` does** (`withAmpersands`), for old links.
- **There is no 12/24-hour option**; the page shows no times.
- **Route labels**, in the latency histogram: `converter-api` (`cfg=json`,
  `cfg=xml`), `converter-csv` (`/converter/csv`) and `converter-html` for the
  rest, which includes the redirect to today, an invalid `cfg`, the 421 and
  `/converter/junk`.

## Known differences from hebcal-web

- **In Hebrew the date is in Hebrew letters** ("כ״ו טֵבֵת תשפ״ו"; hebcal-web
  writes "26 טֵבֵת, 5786"), as hebcal-go renders it. So is Rosh Hashana's year.
- 29 February of year 0 is that day; hebcal-web shows 1 March.
- Holiday links at the two ends of the linked range (Hebrew 5513-6260): Erev
  Rosh Hashana 5513 has none here, and Erev Rosh Hashana 6261 has one.
- An unknown `lg` is English throughout ("20th of Tamuz", not "20. Tamuz").
- `ashkenazi_romanian` writes the Omer "27. ziuă", not "27th ziuă".
- The wording of some error messages.
- `strict=1` is ignored: it belongs to the API.
- The sign-in link is always there; hebcal-web leaves it out when no login
  provider is configured, which production has.
- The footer's date has no time of day, and the analytics script is reduced to
  what this page needs.
- `/converter/junk` is a plain 400.
