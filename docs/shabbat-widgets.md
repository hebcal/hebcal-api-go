# The Shabbat widgets (`/shabbat?cfg=i|i2|j|j2`)

Synagogues and other sites embed a week of candle-lighting times on their own
pages. www.hebcal.com's `/link` page hands out the current form:

```html
<div id="hebcal-shabbat"></div>
<script>
fetch('https://www.hebcal.com/shabbat?cfg=i2&geonameid=281184&ue=off&M=on&lg=s&tgt=_top')
  .then(response => response.text())
  .then(data => document.getElementById('hebcal-shabbat').innerHTML = data);
</script>
```

or, in one line, the script form `cfg=j2`:

```html
<script async src="https://www.hebcal.com/shabbat?cfg=j2&geonameid=281184&ue=off&M=on&lg=s&tgt=_top"></script>
```

Two older forms are still in the wild and still served:

| cfg | body | used as |
|---|---|---|
| `i2` | an HTML fragment (`text/html`) | `fetch()` + `innerHTML`, as above |
| `j2` | a script that inserts the `i2` fragment (`text/javascript`) | `<script async src>`, as above |
| `i` | a whole HTML document (`text/html`), the same fragment inside `<body>` | an `<iframe>` |
| `j` | the fragment as one `document.write("…");` per line (`text/javascript`) | `<script src>` |

`j2` is this service's own, with no hebcal-web original; `cfg=j` is left as
it is for its existing embedders.

**Until hebcal-devops' Varnish VCL routes `cfg=j2` to this service** (as it
does `cfg=i|i2|j`), a `cfg=j2` request on www.hebcal.com does not reach it.

The code is `handler.shabbatWidget` and `internal/service/shabbat/widget.go`
with its `widget.html.tmpl`; it is a port of hebcal-web's `shabbatApp()`
widget branches, `views/shabbat-js.ejs`, `views/shabbat-iframe.ejs` and
`views/partials/shabbat-items.ejs`, all removed from hebcal-web (the partial
stays there for the HTML page).

## `cfg=j2`

A replacement for `cfg=j` that never calls `document.write()` (which a
browser ignores in an `async` script and warns about otherwise). The body is
one IIFE (`insertScript`):

```js
(function () {
  var html = "\u003cdiv class=\"hebcal-container\"\u003e…";
  var s = document.currentScript;
  var id = s && s.getAttribute('data-target');
  var t = (id && document.getElementById(id)) || null;
  if (t) { t.innerHTML = html; }
  else if (s) { s.insertAdjacentHTML('beforebegin', html); }
})();
```

- **The HTML is exactly `cfg=i2`'s** for the same query and `Referer`, the
  same template and data, except that the links' `um=`/`utm_medium=` is
  `js-j2`, so analytics can tell the two apart. `TestShabbatWidgetInsertGolden`
  pins this over every golden case.
- **Where it goes**: before the `<script>` element itself, or, with
  `data-target="some-id"` on the `<script>` and an element of that id on the
  page, as that element's content. A `data-target` naming no element falls
  back to before the script. `document.currentScript` is set for a classic
  script whether synchronous, `async` or `defer`; as a module, or with no
  `currentScript` at all, the script does nothing.
- **The string literal** is `jsutil.ScriptString`: `encoding/json` with its
  HTML escaping, so `<`, `>` and `&` are `\u003c`, `\u003e`, `\u0026` (a
  `</script>` or `<!--` from `tgt` or a translation cannot end the element
  in an inline copy), and U+2028/U+2029 are `\u2028`/`\u2029` (which
  `encoding/json` escapes whatever its HTML setting).
- **Errors are JavaScript too** (`httpx.WriteScriptError`): one
  `console.error("Hebcal: …");` with the status `cfg=i2` would answer (400,
  404, 503) and no caching headers, so the embedding page gets neither a
  syntax error nor our error text in its content. A browser does not run a
  script served with an error status, so the message appears only for the
  few clients that do; what matters is that nothing breaks. The one
  exception is a **429 from Varnish's rate limiting**, which is Varnish's
  own (non-JavaScript) body: with `nosniff` the browser refuses it as a
  script, and the page is left as it was. This service does not rate-limit
  `/shabbat` itself.
- **Headers** are `cfg=i2`'s apart from `Content-Type: text/javascript;
  charset=utf-8` (it must be a JavaScript type: Varnish sets `nosniff`):
  the same Expires/Last-Modified/ETag or 7-day Cache-Control, CORS and
  `Cross-Origin-Resource-Policy: cross-origin`. Whatever rate-limit headers
  Varnish adds to `/shabbat` it adds here.

## Same request, same week as `cfg=json`

The widgets share everything up to the events with `/shabbat?cfg=json`: the
location, date (`dt`, `date`, `start`, `gy`/`gm`/`gd`), `lg`, `b`, `m`, `M`,
`td`, `ue`, `i`, `molad`, `h12`, `yto`, the year range, caching (7 days for a
dated week, Expires at the end of Shabbat otherwise, the URL's weak ETag with
the week mixed in) and CORS. So every known difference in
[json-apis.md](json-apis.md) applies here too. Only two parameters are the
widgets' own:

- **`tgt`** is the `target` of every link, `_top` when absent. It is any
  string at all, not cleaned (hebcal-web's `cleanQuery` never listed it):
  html/template escapes it as an attribute, and a `cfg=j` or `cfg=j2` script
  escapes it again as a JavaScript string.
- **The `Referer` header**, not a parameter, is the links' `utm_source`: the
  embedding site's hostname without `www.`, or `shabbat1c` for none, a
  hebcal.com or local referrer, or one that is not an absolute URL
  (`utmSourceFromRef`, shared with the short-URL redirects). The body
  therefore depends on a header the ETag does not cover, exactly as it did in
  hebcal-web: a cache shares the first embedding site's copy.

Readings-svc is not used: the widgets have no Torah readings, so they never
answer 503 for it.

## Things that are not obvious

- **The page is `html/template`, with the items as data**, as on the fridge
  page: no `template.HTML`. Each item is a timed event (title, time, date),
  the weekly portion (its own sentence, "This week’s Torah portion is"), or
  anything else (title and date).
- **An item is the JSON item, drawn differently**: the same title
  (`itemTitle`, the brief form for a timed event or Shabbat Mevarchim, the
  announcement for a molad), category (`categoriesOf`) and rounded time in
  the location's clock (`clockTime`); only the link (`download.EventLinkFrom`,
  tracked for the widget) and the date are the widget's own. So
  candle-lighting reads "Candle lighting" with its time in `<strong>`, and
  Havdalah keeps "(50 min)" with `m=50`. Keep it that way: a small difference
  from what hebcal-web served is preferred over a second title or time
  function.
- **Dates are dayjs's**: "Friday, Dec 4" (`MONTH_SHORT:` and `WEEKDAY:` from
  the locales catalog), with the month spelled out in Hebrew
  ("שישי, דצמבר 4"), and English for the transliterated locales.
  `model.DateLanguage` picks the language, as on the fridge page.
- **A zero UTC offset is `-00:00`** in `datetime` (`model.ISOWithOffset`), as
  the classic API writes it. `cfg=json` on `/shabbat` writes `+00:00`.
- **Links are tracked**: a holiday or portion page is shortened to
  hebcal.com with `us=<source>&um=js-<cfg>&uc=s1c-<city anchor>`; the
  "Powered by" link is the Shabbat page (`shabbat.PageQuery`, as the RSS feed
  builds it) with full `utm_*` parameters. Israel adds `i=on`.
- **`<html lang="en">`** on the iframe document whatever `lg` is, and the
  "Powered by Hebcal … Times" line is English apart from the translated
  "Shabbat". Kept as served.
- **The fragment has no `id="hebcal"`** on its outer `<div>`, nor does
  `cfg=j2`'s; the iframe and `cfg=j` forms do.
- **The iframe document carries a minimal Content-Security-Policy**
  (`widgetCSP`: nothing but its inline `<style>`). The fragment and script
  are parsed into someone else's page, where a header of ours has no effect.
  There is no `frame-ancestors`: being framed anywhere is the point.
- **Errors are plain text** and uncached, as for `cfg=r` (`cfg=j2`'s are a
  script; see above). hebcal-web sent its
  HTML error page, which `innerHTML` then put on the synagogue's site.
- **download.hebcal.com serves them too**, like `cfg=json` and `cfg=r`; only
  the HTML page (no `cfg`, `cfg=s`, …) is a 421 there.
- **Route label**: `shabbat-widget` in the latency histogram.

## Parity

`tools/shabbat-widget-compare.py` compares this service with a local
hebcal-web as a stream of HTML tokens (a `cfg=j` body is turned back into its
HTML first), so html/template's `&#43;` for `+` is not a difference. Measured
(December 2026), with full databases on both sides:

- `tools/shabbat-widget-cases.txt` (115 URLs, before the ZIP cases were
  added: the production log's, every
  language, coordinates, options, holiday weeks): identical except the
  json-apis.md differences (`date=`/`start=` honored, an unreadable or
  out-of-range `dt` a 400, `yto=on` with no Yom Tov 200, pre-1800 local mean
  time), a `tgt` containing a backslash (which hebcal-web wrote unescaped into
  its `document.write` string), and Chanukah 2499's link (hebcal-web gave
  none);
- a sweep of every week from September 2026 to October 2028, New York and
  Jerusalem `cfg=i2` plus six cities as `cfg=j`, rotating 17 languages and
  eight option sets (336 URLs): no differences, 8 with a time a minute apart.

The full zips download used had no ZIP codes, so the ZIP cases were compared
over this repository's test databases (`internal/handler/testdata/*.sqlite3`
on both sides: 90210, 90035, 02906, 85226, 62704, 01109 and an unknown ZIP):
identical.

Since then, Achrei Mot-Kedoshim links take the short form (`/s/5788/29d`)
where hebcal-web wrote `/s/achrei-mot-kedoshim-20280506`; see
[download.md](download.md#links-and-campaigns).

`TestShabbatWidgetGolden` requires byte equality (after `&#43;` → `+`) with
ten responses hebcal-web served, two of them for ZIP codes, over this repository's test databases,
listed in `internal/handler/testdata/shabbat-widget/cases.tsv` and captured by
`tools/shabbat-widget-goldens.sh`. hebcal-web no longer serves these formats,
so regenerating them means checking out a hebcal-web from before the move.
