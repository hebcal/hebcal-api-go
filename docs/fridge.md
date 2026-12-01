# The fridge page (`/shabbat/fridge.cgi`)

`internal/service/fridge` and `internal/handler/fridge.go` serve
www.hebcal.com's printable year of candle-lighting times, and its `cfg=csv`
export. It is a port of hebcal-web's `src/fridge.js` and `views/fridge.ejs`,
and the only full HTML page this service renders apart from the iframe form
of the [Shabbat widgets](shabbat-widgets.md). The `/fridge` form that links to it
stays on www. The page is `noindex` and made for printing, but crawlers are
most of its traffic.

**It is a rewrite, compared as rendered rather than byte for byte.**
`tools/fridge-compare.py tools/fridge-cases.txt` fetches about 420 URLs from
this service and a local hebcal-web and compares each table cell's text and
classes, the heading, the footnotes, the links to other years, and the CSV
rows. Measured (November 2026): everything agrees except the differences
below. Run it again before changing the package.

Things that are not obvious:

- **The page is `html/template`, with the rows as data.** `page.html.tmpl` is
  embedded; `Calendar.rows` hands it cells (month, day, reason, time,
  Havdalah) and the template writes the `<td>`s, so nothing a request or a
  catalog supplies is written unescaped. No `template.HTML` anywhere; keep it
  that way. html/template drops HTML comments, so the page has none.
- **The Content-Security-Policy is minimal, with a nonce per response.**
  `htmlCSP` in `handler/fridge.go` allows only what the page uses:
  `default-src 'none'`, the one inline `<script>` by nonce
  (`fridge.NewNonce`, nine random bytes), inline `<style>`s plus the Google
  Fonts stylesheet, fonts from `'self'` (the Hebrew woff2) and
  fonts.gstatic.com, and `base-uri 'none'`. There are no images, frames or
  reporting endpoints, so none are allowed; add a source here when the
  template gains a resource that needs it. The ETag is the URL's, so a cached
  copy keeps the nonce it was rendered with, header and body together. Only
  the 200 HTML has the policy; errors are plain text and need none.
- **`data-base`, not `data-base-url`.** html/template decides an attribute's
  escaping from its name, and anything containing "url" is filtered as a URL.
  The value is one, but the plainer name keeps the escaping to HTML's.
- **The links to other years have no `href`.** The script builds them from
  `data-base` and `data-year`, so that crawlers that do not run scripts do
  not walk the years. `data-base` is the *resolved* request -- location, `b`,
  Havdalah, `lg` -- so every spelling of a request links to the same URLs.
- **A year is Hebrew unless `yt=G`, and no year is not this year.** With no
  `year` the page shows the Hebrew year in progress, or the next from 16 Av on
  (`ParseYear`), whatever `yt` says; that answer has no Cache-Control and
  an ETag that includes the year. A named year is cached 3 days.
- **The 410 window follows the clock**: 4 years before to 20 after the
  current year (`s.Now()`, New York), checked before the location is looked
  up. The links to a year outside it are left out.
- **A Hebrew year runs Erev Rosh Hashana to Erev Rosh Hashana**, so it opens
  and closes with "Rosh Hashana". The calendar is generated one day past the
  end so that the last evening has a next day to be named for.
- **A row is named for the day after it** (`reasonFor`): on a Friday the
  Torah portion, if one is read; otherwise the Yom Tov that begins (bold);
  otherwise, on a Friday, the festival whose Shabbat Chol haMoed it is (not
  bold). The portion is its rendered name minus the first word ("Parashat"),
  the holiday its `Basename()` translated. Chanukah candles are a different
  `TimedKind` and never listed.
- **A Havdalah belongs to the candle-lighting before it**, so of a two-day
  Yom Tov only the last evening has one.
- **Month abbreviations are dayjs's** (`model.NamesFor(...).MonthsShort`,
  the catalog's `MONTH_SHORT:` keys), in the standalone form `MMM` gives:
  "janv.", "янв.", "ינו". The page's `lang` is the locale's where that table
  has one and `en` otherwise (`dateLang`, from `model.LocaleLanguage` and
  `model.HasCalendarNames`).
- **Hebrew pages load `/i/adobehebrew-*.woff2`**, which www serves; run
  locally against this service alone they 404 and the page falls back to a
  system font.
- **`cfg=csv` is written with `encoding/csv`** after a BOM, as
  `text/csv` (not the `text/x-csv` of the download CSVs), with CORS, named
  `candles-<zip or asciiname>-<year>.csv`.

Known differences from hebcal-web:

1. **"Latest Kiddush Levana" rows.** hebcal-web names a weekday Yom Tov eve
   after whatever event follows the candle-lighting in its list, and when a
   Kiddush Levana deadline falls that night (Erev Pesach and Erev Sukkot;
   302 rows over the sweep's 422 URLs) that is the row's name. Here the
   row says "Pesach" or "Sukkot". A bug there, not reproduced.
2. Times a minute apart, under 1% of them, as everywhere (noaa-go against
   `@hebcal/core`).
3. The base URL always carries `b=`, spells the default Havdalah `M=on`
   where hebcal-web writes `td=8.5`, and keeps `i=on`, which
   hebcal-web drops (so its next-year link lost it).
4. `b=0` reads "at sunset" rather than "0 min before sunset"; `m=0`, no
   Havdalah, drops the checkbox and footnote rather than promising times "0
   min after sunset" in an empty column.
5. Errors are plain text, not www's HTML error page.
6. `h12` is not read: the clock is always `ClockAuto`, following the
   location's country. hebcal-web honours `h12=0`/`1`.
7. No analytics script, on purpose, and no trailing hostname comment
   (`X-Backend` has the hostname).
