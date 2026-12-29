# Torah readings

`internal/service/torahreading` answers "what is read on this event?" for every
route, from [github.com/hebcal/leyning](https://github.com/hebcal/leyning)
in-process:

| function | what it gives | used by |
|---|---|---|
| `Classic(ev, il)` | the classic API's `leyning` object, triennial included | `/shabbat`, `/hebcal?cfg=json` |
| `Memo(ev, il)` | "Torah: … / Haftarah: …" text | the iCalendar feeds, `/hebcal?cfg=fc`, the RSS feeds, static `/ical/` |
| `For(ev, il)` | the `*leyning.Reading` itself | the two above |
| `Items(start, end, il, tri)` | every reading of a range of days, structured | `/leyning` |

The MCP `torah-portion` tool asks the library directly ([mcp.md](mcp.md)).

Things that are not obvious:

- **Nothing is cached.** A reading takes a few microseconds. There is no
  sidecar in it either, so a Torah reading is never the reason for a 501 or
  503.
- **Readings are English whatever `lg` is**, as they always were on hebcal-web:
  book names, verses and the `| Shabbat Shekalim` reasons.
- **The object's key order is part of the API**: "1" through "7" first, then
  `torah`, the Haftarot, `maftir` and `triennial`. That is the order JavaScript
  gives an object with integer-like keys, which production served.
- **An empty object is not the same as none.** Shushan Purim on Shabbat (Israel,
  2025-03-15) has `"leyning":{}`: a reading with nothing in it. It is kept
  because it has always been served.
- **The triennial aliyot carry no reasons**, though a special Shabbat's maftir
  does replace theirs. They begin in Hebrew year 5745.
- **A remark is not a reason.** An aliyah's `Reason` is the occasion that
  replaced it, and goes after the `|`; its `Note` ("some sources use
  4:19-26", on Bereshit and Terumah) is never served.
- **No timed event has a reading**, Chanukah's candles included, nor do the
  Omer, Shabbat Mevarchim, the molad, Hebrew dates or daily learning, even on a
  day that has one.
- **Years before Gregorian 100** have holiday readings (they had none while
  readings-svc, which refuses those dates, supplied them). hebcal-go gives no
  weekly portion there.

**Measured (December 2026)** against the previous release with a live
readings-svc, on both schedules, some 14,000 responses: `/shabbat` JSON for
every week of 1995-2049 (its RSS every seventh week), `/sedrot/` every fifth
week, the MCP tool every week, `/hebcal` JSON for Hebrew 5700-5859 and for years
from 3900 to 9000, with `fc`, `rss` and `ics` for a sample of those years, and
all 74 static files. Everything was byte-identical but the years before 100
above.

## The `/leyning` API

`/leyning?cfg=json` (`handler/leyning.go`, `items.go`) serves the readings
themselves rather than a calendar event's. It is `leyning.OnDate` for each day,
rewritten into the object `@hebcal/leyning` gives, which production served
as is and which `leyning.Reading`'s own JSON is not:

- **One passage is an object, several are a list** (`haft`, `seph`, `chabad`,
  `triHaft`), and `parshaNum` is a number or a list of two. `summaryParts` is
  always a list.
- **`consolation` is a number, or the string `"3,5"`** for Ki Teitzei when Rosh
  Chodesh displaced Re'eh's Haftarah (2029-08-25).
- **A remark is a `reason` here**: "some sources use 4:19-26" is served as the
  aliyah's `reason`, unlike in the `leyning` object above. It is not in the
  item's own `reason` map, which has only occasions.
- **Key order is not part of this API**, unlike the `leyning` object's. It is
  `Item`'s, whatever the type of reading; hebcal-web's differed by type.
- **`Item` lists its fields** rather than embedding `leyning.Reading`, so a field
  added to the library is not served until it is added there.
- **`i=on` only**: `i=1` is the Diaspora.
- **The triennial cycle goes by the start of the range**: one that starts in 5744
  has none, even for its Shabbatot in 5745.
- **`triHaftara` and `triHaft`** are the triennial Haftarah in words and by
  passage. There is none on a Shabbat with a special Haftarah. A few passages
  divide a verse ("9:5a").
- The body's `date` is when it was rendered, and its `version` the build that
  rendered it, so a revalidated copy keeps old ones. The `ETag` is the URL's, as everywhere.

Known differences from hebcal-web:

- A `400` has no `Cache-Control` or `ETag`; hebcal-web sent an unreadable date's
  with the 200's seven days. It also always has the CORS headers.
- Re'eh's `triHaft` in the first year of the cycle has no `note2`, a second
  remark that no other passage has and a `leyning.Aliyah` does not hold.
- In the Gregorian year 0000 hebcal-web takes a Shabbat for a weekday.
- A path that only begins with `/leyning` (`/leyningx`) is 404; `/leyning/…` is
  served.

**Measured (December 2026)** with `tools/leyning-compare.py` against hebcal-web
with @hebcal/leyning 10.1.1 and @hebcal/triennial 6.4.1: every day of 1700-2400
and of every 23rd year of 1-9999, on both schedules, some 444,000 readings, and
the parameter edge cases. Every body was
the same JSON but for its `date` and that `note2`. The body has since gained a
`version` (after `date`), which the harness and the goldens' test ignore.

## When a reading changes upstream

The data lives in the library, copied from the TypeScript packages by `make sync`
in its repository. A correction in `@hebcal/leyning` reaches this service through
that, a release of the Go module, and `go get github.com/hebcal/leyning@latest`
here. The goldens to refresh, if a changed reading is in them, are
`internal/handler/testdata/leyning/`, `internal/handler/testdata/leyning-api/`
(`tools/leyning-goldens.sh`) and
`internal/service/torahreading/testdata/`.
