# The Yahrzeit feeds

Every Yahrzeit + Anniversary feed is served here, the saved `/v3/` calendars
included, and so is every holiday feed ([holiday-feeds.md](holiday-feeds.md)). The static
`/ical/` calendars are generated here too (see [static-ical.md](static-ical.md)).
The serializer they write through is [icalendar.md](icalendar.md).

`pkg/icalendar` is a port of `@hebcal/icalendar` (hebcal-icalendar 7.0.6), and
`internal/service/yahrzeit` of hebcal-web's `yahrzeitDownload.js`,
`yahrzeitEvents.js` and the parts of `yahrzeitCommon.js` and `app-download.js`
they need. Served as `.ics` and as `.csv` (see "The Yahrzeit `.csv`"
below):

- `/v2/y/<base64 query string>/<name>.ics`
- `/yahrzeit/yahrzeit.cgi/<name>.ics?<query>`
- `/export/[<dir>/]<name>.ics?<query>` and `/hebcal/index.cgi/<name>.ics?<query>`
  when the query names a personal calendar
- `/v3/<ulid>/<name>.ics`, a saved calendar whose query lives in MySQL

`handler.download` (mounted on `/v2/`, `/export/`, `/hebcal/index.cgi/` and
`/yahrzeit/yahrzeit.cgi/`) asks `yahrzeit.ParseRequest` first, and hands
the request to `yahrzeitDownload` when the decoded query's `v` starts with
`y`; everything else falls through to the PDF/CSV path unchanged.

**The bar is the same bytes production serves, UIDs included.**
A subscriber's client matches events by UID, so a changed UID duplicates every
event in their calendar. `internal/service/yahrzeit/testdata/golden/` holds 36
feeds captured from a local hebcal-web (`tools/yahrzeit-goldens.sh`
regenerates them; `testdata/TODAY` pins the day they depend on), and
`TestGolden` requires byte equality. Run the script again -- and read the diff
-- before changing anything in either package.

## Things that look wrong and are not

- **MurmurHash3 is the x86 32-bit variant** (`murmur3.StringSum32` from
  github.com/twmb/murmur3, seed 0), which is `murmur32HexSync`.
  `TestMurmur32Hex` pins eight values taken from `@hebcal/murmurhash3`. The
  one hash that does **not** match is the empty calendar's placeholder UID:
  hebcal-web uses the x86 **128**-bit variant, twmb has only the x64 one, and
  that UID embeds today's date so it changes daily anyway.
- **Reminders are on by default.** `yrem` is tested as "not `0` and not
  `off`", so every legacy URL -- all older than the option -- gets a timed
  "Yahrzeit reminder" event on the eve of each Yahrzeit (4:30pm; 2:30pm on a
  Friday, 8pm on a Saturday) with a `TRIGGER:P0DT0H0M0S` alarm. The Yahrzeit
  itself has no alarm; birthdays, anniversaries and Yizkor get the user-event
  default, noon the day before.
- **The reminder is a floating time** (`DTSTART:20260224T163000`, no TZID),
  except in two cases: `i=on` pins it to Asia/Jerusalem, and the exact
  User-Agent `Google-Calendar-Importer` gets a zone derived from `tzo` (the
  browser's `getTimezoneOffset()` when the calendar was made), because Google
  does not understand floating times. Hence `Vary: User-Agent`, and the
  User-Agent in the ETag. Both cases also write `GEO:` -- `0;0` for Google's
  copy, since that location is a zone and nothing else.
- **That hack needs a `t<N>` parameter.** It is gated on the calendar's set of
  anniversary types containing Yahrzeit, and the set is built from the `t`
  keys alone, so an entry with no `t1` is rendered as a Yahrzeit (the default)
  yet gets floating reminders even for Google.
- **A half-hour `tzo` produces a zone that does not exist** (`tzo=-330` →
  `Etc/GMT+5.5`), and a fractional offset inside the US or European range
  produces none at all. Both are what production emits.
- **The title's 64-character limit is in UTF-16 code units**, so
  `calendarTitle` encodes to UTF-16 to find the cut.
- **Parameter order names the calendar.** The title lists names in the order
  their `n` keys appear in the URL, and a repeated key keeps its *first*
  value -- the opposite of the `v2Query` the PDF path uses, which is why
  `yahrzeit.Query` is its own type.
- **A subscription forgets the past; a download does not.** Without `dl=1`,
  events older than twelve weeks before this week's Sunday are dropped (and
  the feed capped at 1200 events). The ETag therefore includes the week.
- **No Cache-Control on a feed.** hebcal-web sets none for Yahrzeit calendars,
  and Varnish's `vcl_deliver` marks them `private`. The empty calendar's
  one-event placeholder is the exception: `max-age=86400`, no ETag.
- **An entry number is a key, not a count.** hebcal-web loops from 1 to the
  highest entry number; `entryIDs` visits only the numbers present, so
  `n999999999=` costs nothing. Same output.

## Deliberate divergences

- **No `X-LOTUS-CHARSET:UTF-8`.** `@hebcal/icalendar` writes it in every
  preamble; `pkg/icalendar` does not, so no feed here (holiday, Yahrzeit,
  zmanim, static) carries it. The goldens were edited to drop the line; a
  golden regenerated from hebcal-web (`tools/*-goldens.*`) still has it and
  needs it removed.
- **A saved calendar carries `LAST-MODIFIED`**, once on the VCALENDAR (RFC
  7986, section 5.4) and never on an event: the row's `updated` column, in
  UTC. It is there for debugging, to tell which save a client's copy came
  from. Only `/v3/` has such a date; every other feed is a function of its
  URL. The first download bumps `updated` too (see below), so on a calendar
  never edited since it is the time of that download. The `/v3/` goldens
  were edited to add the line.
- **`X-WR-CALDESC` is capped at 255 UTF-16 code units.** hebcal-web lists
  every name in it. Google Calendar fetches such a feed with a 200 and then
  shows neither its events nor its name: a family calendar of 80 entries
  (1,900 characters) failed at any `years=`, and worked with nothing changed
  but `caldesc=Test` (December 2026). Google documents no limit; 255 is what
  Exchange truncates the property to (MS-OXCICAL). A `caldesc=` in the URL is
  not cut. The three `v3-chabad` goldens were edited to match.
- **Line breaks in a value are escaped.** hebcal-web writes a name or `title=`
  containing `%0A` raw, which lets a URL inject properties or whole components
  into the feed. `icalendar.line` writes any CR/LF in content as `\n`.
- **`start=` outside Hebrew years 1-9999 is a 400** rather than whatever the
  date arithmetic makes of it.
- **A Yahrzeit `.csv` is written like the holiday CSVs**, not like
  hebcal-web's -- see the next section.
- **`/yahrzeit/yahrzeit.cgi/` with `v=1`** is a holiday feed on hebcal-web and
  a 404 here.

## The Yahrzeit `.csv`

The same four URL shapes with a `.csv` extension get `Calendar.CSV`: the
events `makeEvents` generates for the feed, as rows of the CSV service's nine
columns, written through `csv.Document` -- so the BOM, `encoding/csv` quoting
and CRLF of the holiday CSVs, not `eventsToCsv`'s always-quoted rows. Three
things that differ from the `.ics` and are what hebcal-web does too:

- **No reminders, and the whole range.** `yrem` is ignored (reminders are
  forced off), the subscription's twelve-week look-back and 1200-event cap do
  not apply, and the subject has no emoji. A calendar with no events is a
  header row, not the placeholder event.
- **`euro` is a bare truthiness test** (`Boolean(query.euro)`), so `euro=0`
  writes day/month/year.
- **No edit-page memo, on any route.** A CSV is a one-time import, not a
  feed, so the "To edit this Hebcal Yahrzeit + Anniversary Calendar" memo
  (and the per-entry edit link) is never written, `dl=1` or not -- `/v3/`,
  `/v2/y/`, `/export/` alike. `makeEvents` takes a `feed` flag for it.
- **Headers:** no Cache-Control and `Content-Disposition` only on `dl=1`, like
  the feed; but no `Vary: User-Agent`, and no ETag: a CSV is a one-time
  download, so there is no conditional request to answer. Content-Type is
  `text/x-csv; charset=utf-8`.

Measured against hebcal-web's own `makeYahrzeitEvents` + `eventsToCsv` over
the 35 golden cases (533 rows): identical in every field once production's
format is undone -- commas deleted from the subject, commas turned into `;`
and `"` into `''` in either column, and the memo's paragraph breaks, which
hebcal-web builds as a literal two-character `\n` (`String.raw`), that
`eventsToCsv`'s newline flattening therefore never sees. Here they are real
newlines in the memo, flattened to `" / "` like every other CSV description.
That format difference is the deliberate divergence, for the reasons the CSV
section gives (Excel, and keeping punctuation people typed into a name).

## Saved calendars: `/v3/` and MySQL

`/v3/<ulid>/<name>.ics` (and `.csv`) is every calendar saved from the
Yahrzeit form. `handler.yahrzeitSaved` reads the row through
`internal/repository/yahrzeitdb`, `yahrzeit.NewSavedRequest` turns it into the
same `Request` a legacy URL produces, and from there it is
`yahrzeitDownload` unchanged -- so `/v3/` needed no new rendering code, only a
lookup in front.

**Parity is measured, not assumed.** `testdata/saved/` holds two real rows
(public figures only: `01m73gh503ng2gfkfbyt3t0a38`, the Israeli prime
ministers, and `01jmt1hef19p1hw6qn48k8p4z9`, the Chabad calendar of 23
entries) exactly as `SELECT contents` returned them, and `cases.tsv` renders
seven `/v3/` URLs from them (Google's copy, `dl=1`, `yrem=0&i=on`,
`an=off&years=3`) against goldens. The reference server for those goldens is
hebcal-web's own download app with `app.context.mysql` replaced by an object
whose `query2` returns `JSON.parse(<file>)` -- mysql2 parses the JSON column
the same way, so key order is what production sees. The same 43 goldens were
then re-checked over a real MariaDB with the binary's own driver: identical.

Things that are not obvious:

- **The JSON key order is MySQL's, and it names the calendar.** MySQL's JSON
  type normalizes an object to keys sorted by length, then bytewise -- `n1 …
  n9, n10 … n23` -- and mysql2 hands that text to `JSON.parse`, which keeps
  it (no key here is integer-like). `queryFromJSON` therefore decodes with
  `json.Decoder.Token()`, never into a map. (MariaDB stores JSON as text and
  keeps insertion order; rows written by MySQL already arrive sorted, so the
  test database gives the same result.)
- **The row is expanded the way `getYahrzeitDetailsFromDb` does it**:
  `x<N>` "1978-12-08" becomes `y`/`m`/`d` without leading zeros, a numeric
  `s<N>` becomes `on`/`off`, and `t<N>` is spelled out for **every** number
  from 1 to the highest entry -- gaps included, which then count as Yahrzeits
  in the calendar's set of types (and so in its title and the Google zone
  hack). `years` is a JSON number. Then `v=yahrzeit`, then the URL's own
  query overrides any key, then `ulid` is set last, so a URL cannot rename
  the calendar.
- **`em` is the owner's email.** It rides in the query like any other key;
  nothing renders it, and the access log logs the URL, not the merged query.
  `TestYahrzeitSavedRealRows` asserts it never reaches the feed.
- **The id is used as the URL spells it**, not lowercased: it goes into
  UIDs, `X-WR-RELCALID` and the edit links, and hebcal-web takes
  `path.substring(4, 30)` verbatim. The collation makes the lookup
  case-insensitive anyway. A non-alphanumeric id is 404 without a query.
- **The ETag covers the row** (`Request.Version`: `updated` plus a hash of
  `contents`), so an edit changes it. The 304 check still needs the SELECT;
  that is one primary-key read.
- **Two writes follow every successful lookup, 304s included**: `UPDATE
  yahrzeit SET downloaded = 1, updated = NOW()` the first time, and an upsert
  into `yahrzeit_atime` always. The upsert moves `ts` only when it is more
  than 20 hours old, so most polls change no row. The first is load-bearing --
  hebcal-shabbat-email's retention job prunes calendars never downloaded --
  and both are kept for compatibility (the database handles the load). They
  run on one background worker behind a 256-deep queue, 3 s each; a full queue drops the write with a warning rather than
  delay a response, and the next poll writes it again. Note the first write
  bumps `updated`, so a calendar's first fetch changes its ETag once.
  A URL whose extension is neither `.ics` nor `.csv` is a 404 before the
  lookup, so it is neither read nor recorded -- unlike hebcal-web, which
  looked the row up (and wrote both) before refusing the format.
- **Failures:** unknown id → 404 with no caching headers; no `-ini` file, no
  `hebcal.mysql.user`/`dbname`, or a database that does not answer within
  7 s → 503 + `Retry-After: 30`, so Varnish's 24 h grace serves the stale
  copy. The cause goes to the access log's `msg`, not the body.
- **The download slot is taken after the lookup.** `/v3/` is mounted
  without `limited(...)`; `yahrzeitSaved` wraps only its `yahrzeitDownload`
  call in `DownloadLimiter`, so a request waiting on a slow database holds
  no slot a PDF/CSV/ICS render needs. `TestYahrzeitSavedLookupHoldsNoSlot`.
- **Connection:** `-ini` (default `/etc/hebcal-dot-com.ini`) is read once at
  startup by `config.ReadINI`, a flat key=value reader -- only the five
  `hebcal.mysql.*` keys are used, so no INI dependency. The pool is
  `MaxOpenConns(8)`, five-minute lifetime, one-minute idle time (the managed
  database drops idle connections), and dials lazily, so the service starts
  whether or not the database is up. TLS is `preferred` (used when the
  server offers it, unverified, since the connection stays on the VPC);
  `hebcal.mysql.tls` overrides it. hebcal-web's mysql2 pool reads the same
  key but uses no TLS unless it is set. The password never appears in a flag, the unit file or the log
  (`yahrzeitdb.Config.String()` omits it).
