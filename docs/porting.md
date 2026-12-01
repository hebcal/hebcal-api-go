# Porting from JavaScript to Go

How code from hebcal-web, `@hebcal/*` and hebcal-mcp has been ported here, and
the traps that recur. Each area page in this directory records what a specific
port found. This page gathers what they have in common. The harnesses
themselves are described in [tools/README.md](../tools/README.md).

## The bar is parity, measured

A port is done when it matches what production served for the same URL, and
"matches" is checked by a tool rather than argued:

1. **Run the reference.** Start a local hebcal-web (`npm run dev:download` on
   :8081, `node src/app-www.js` on :8080) over the same `zips.sqlite3` /
   `geonames.sqlite3` this service uses, and this service on :8082. When the
   JS reads from a sidecar or database, put a stub in front of the reference
   rather than loosening the comparison. `tools/readings-stub.mjs` runs
   hebcal-web's own `makeTorahMemoText()` behind a unix socket, and the `/v3/`
   goldens replaced `app.context.mysql` with a JSON file.
2. **Sweep many URLs, not a few.** Hand-picked URLs all set the same options.
   Take real URLs from a production access log (`tools/ics-urls.py`,
   `tools/hebcal-compare.py` over production `/hebcal` URLs) plus a cases file that
   covers every locale family, Israel, ZIP, legacy `city=`, lat/long (and a
   high-latitude place such as Tromsø), Hebrew years and months, daily learning,
   and both pre-1900 and far-future years. Commit the cases file next to the
   tool (`tools/ics-cases.txt`, `tools/fridge-cases.txt`).
3. **Compare at the right level.** Byte equality for anything a client keys on
   (iCalendar feeds, whose UIDs and folding matter). Field by field for CSV and
   JSON. Rendered content for HTML (`fridge-compare.py` compares cell text and
   classes, not markup).
4. **Mask only documented differences.** The comparison scripts hide the known
   divergences by default (`STRICT=1` / `TIMES=1` shows them), so whatever is
   left is new. Every mask must have a matching entry in the area page's
   "Known differences" list.
5. **Pin the result.** Capture a dozen or so representative outputs as goldens
   with a script that regenerates them from hebcal-web (`tools/*-goldens.*`),
   and add a `TestGolden` that requires equality. Pin "today" in `testdata/`
   when the output depends on it.
6. **Write it down.** Record in the area page what was measured, when, over how
   many URLs, and how to re-run it, so the next change starts from the same
   baseline.

## Things a subscriber depends on

- **UIDs never change.** A changed UID duplicates every event in a subscriber's
  calendar. The UIDs hash `@hebcal/core`'s `getDesc()` (hebcal-go's `Desc()` with
  one-m Tamuz), not a rendered title, with the x86 32-bit MurmurHash3.
- **Cache headers are behaviour.** Varnish sits in front of everything. Check
  `Cache-Control`, `ETag`, `Vary` and CORS on the 200 *and* on each error
  status. hebcal-web's dispatcher often sets caching before it knows whether a
  request is valid. Here errors are uncached unless they are meant to be (see
  "Caching and error responses" in CLAUDE.md).
- **Legacy URLs are still crawled.** Decode the old spellings (`/v2/`, CGI
  `;`-separated or double-encoded queries, `city=`, degrees/minutes) into the
  current request so there is one code path. Don't add a second decoder.

## Keep the code small: reuse, then libraries, then write it

The goal is the least code to maintain. Before writing anything, look in this
order:

1. **What this repository already has.** A port of another `cfg` or URL shape
   should feed the existing renderer (`ical`, `csv`, `download`) rather than
   grow a second copy; refactor the existing code so it can be called from the
   new place (split a `Prepare` into decode + `Generate`, export a lookup,
   parameterise a medium) instead of duplicating it. Shared helpers live in
   `model` and `jsutil`.
2. **The Go standard library, or a well-maintained module.** `strings.Join`,
   not a private `joinSpace`; `slices`, `maps`, `strconv`, `time` before a
   loop of our own. A small helper that a library already provides is code to
   maintain for nothing.
3. Only then a helper here -- in `jsutil` when it is a JavaScript semantic
   (below), so the next port finds it.

## JavaScript semantics that are easy to lose

`internal/jsutil` holds shims where the JS semantics are the contract. Reach
for them instead of the Go standard library when matching a JS parse:

- **Truthiness.** `if (q.euro)` means any non-empty string, so `euro=0` sets
  euro. `off(q.h12)` is a different test, and `on()` is a third. Don't collapse
  them into one helper (`v2Query.on/off/truthy`, `jsutil.IsOn`, `QueryEmpty`).
- **Numbers.** `parseInt("12abc")` is 12 (`jsutil.ParseInt`). A protobuf
  `float` is 32-bit, and `toPrecision(6)` is what turns 19.799999237 back into
  19.8 (`'g', 6, 32`). `String(number)` has its own formatting (`formatFloat`).
- **Strings.** Lengths and truncation are in UTF-16 code units (the Yahrzeit
  title limit). `unescape()` is a Latin-1 decode that leaves `+` alone
  (`jsutil.Unescape`), unlike `decodeURIComponent`. `encodeURIComponent`
  writes spaces as `%20`.
- **Query strings.** Koa's `ctx.query` keeps a repeated key's *first* value.
  The `v2Query` the download path uses does not. Know which one you are
  porting.
- **Object key order.** JSON output keeps insertion order (`jsutil.OrderedObj`),
  except that integer-like keys iterate first, which is why the `929` learning
  series sorts before every other. MySQL's JSON type re-sorts keys by length,
  and that order names a saved Yahrzeit calendar. Decode with
  `json.Decoder.Token()`, never into a map, when order matters.
- **Dates.** JS `Date` is proleptic Gregorian. Use the `model` helpers, never
  hdate's historical (Julian before 1752) conversions (see CLAUDE.md). `new
  Date(str)` rolls over invalid days (`model.IsoDateStringToDate`).
- **Intl and dayjs.** Go has no CLDR. Generate the tables from the reference
  instead of typing them by hand: with a `tools/dump-*.mjs` script
  (`kldates.go`), or, for strings that vary by locale, in po2catalog so they
  reach the `github.com/hebcal/locales` catalog (the dayjs month and weekday
  names behind `calendarnames.go`).

## hebcal-go is not @hebcal/core

- **Zero means "unset" in hebcal-go**, where `@hebcal/core`'s nullable option
  `=== 0` means "none". So hebcal-go needed explicit flags:
  `SuppressHavdalah`, `CandleLightingAtSunset`, and `event.User` for a mask
  that selects nothing.
- **Zmanim differ by up to a minute** (noaa-go against `@hebcal/core`'s NOAA).
  Every comparison masks it, and it is never a reason to change a UID.
- **Same-day holidays sort alphabetically** in hebcal-go and in creation order
  in `@hebcal/core`.
- **Rosh Hashana's year is gematriya in Hebrew** here. This is deliberate.
- Read events by interface (`event.Timed`, `event.Linked`,
  `hebcal.TimedKindOf`), never by concrete type or description string (see
  CLAUDE.md).

When a difference is a library bug, fix it upstream (hebcal-go, hdate,
github.com/hebcal/learning, github.com/hebcal/locales) rather than working
around it here, and note the gap in the area page until the release lands.

## What Go cannot do: readings-svc

When something exists only in a mature `@hebcal` package (leyning, triennial,
a few learning schedules), add a route to readings-svc instead of
re-porting it. Answer in the classic-API shape, so the Go side can pass objects
through as `json.RawMessage`. **Deploy readings-svc first**: it answers an
unknown route 404 and silently ignores an unknown learning code. See
[readings-svc.md](readings-svc.md).

## Deliberate divergences

Not everything production does is worth keeping. Feeds that allowed
CRLF injection, cookies merged into a JSON API, `X-LOTUS-CHARSET`, and CSV
commas rewritten to `;` were all dropped. A divergence is fine when it is:

- **chosen**, not discovered after the fact;
- **listed** in the area page's "Known differences", with the reason;
- **masked** in that area's comparison script, so it does not hide new
  differences.

## Bookkeeping when a port lands

- Go doc comments describe behaviour in Go terms, with no "port of" lineage
  (CLAUDE.md, "Comments and port lineage").
- Add the Go symbol → JS source rows to [port-provenance.md](port-provenance.md).
- Add or extend the area page in `docs/` and its row in CLAUDE.md's table.
- Add any comparison tool to `tools/` with a section in `tools/README.md`.
