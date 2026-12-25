# Torah readings

`internal/service/torahreading` answers "what is read on this event?" for every
route, from [github.com/hebcal/leyning](https://github.com/hebcal/leyning)
in-process:

| function | what it gives | used by |
|---|---|---|
| `Classic(ev, il)` | the classic API's `leyning` object, triennial included | `/shabbat`, `/hebcal?cfg=json` |
| `Memo(ev, il)` | "Torah: … / Haftarah: …" text | the iCalendar feeds, `/hebcal?cfg=fc`, the RSS feeds, static `/ical/` |
| `For(ev, il)` | the `*leyning.Reading` itself | the two above |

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

## When a reading changes upstream

The data lives in the library, copied from the TypeScript packages by `make sync`
in its repository. A correction in `@hebcal/leyning` reaches this service through
that, a release of the Go module, and `go get github.com/hebcal/leyning@latest`
here. The goldens to refresh, if a changed reading is in them, are
`internal/handler/testdata/leyning/` and
`internal/service/torahreading/testdata/`.
