# The readings-svc sidecar

What this service cannot do in Go comes from
[readings-svc](https://github.com/hebcal/readings-svc), a small Node.js process
in a sibling checkout (`../readings-svc`) that wraps the mature `@hebcal`
packages and answers HTTP **over a unix domain socket**
(`-readings`, default `/run/hebcal/readings-svc.sock`):

- `/leyning` — Torah readings, including triennial, for `/shabbat`;
- `/learning` — the eight daily-learning series with no Go schedule, for the PDF
  calendars and the static `/ical/` feeds;
- `/torahMemo` — the finished Torah/Haftarah text of every reading in a date
  range, for the static feeds' descriptions (see [static-ical.md](static-ical.md));
- `/shabbatTorahReading` — one Shabbat's reading summary, for the MCP
  `torah-portion` tool (see [mcp.md](mcp.md)).

`internal/repository/readings` is the whole client: the socket transport, the
`Item` type, the LRU, and the two request builders. Both callers -- `/shabbat`
and `internal/service/download/learning.go` -- share one `*readings.Client`, so
there is one socket, one connection pool and one place that knows the
transport. Keep it that way, the same rule CLAUDE.md states for `httpx`.

`/leyning` and `/learning` answer in `@hebcal/rest-api`'s classic-API item
shape: `eventToClassicApiObject()` has already run, so each item's `leyning`
is exactly the object the `/shabbat` response wants, and it is passed through
as `json.RawMessage` with its key order intact; a learning item's `category`
names its series.

Four things about the client are load-bearing:

- **`/leyning` takes no locale at all**, the same choice `holidayPdf.js`
  makes and for the same reason. Readings are locale-invariant -- book names,
  verse references and the `| Shabbat Shekalim` reasons come out of
  @hebcal/leyning in English whatever the locale (measured: `lg=he`, `a`, `es`
  produce byte-identical `leyning` objects) -- so a locale would only change
  each item's `title`, which nothing reads. hebcal-go's events are matched to
  the sidecar's items by the untranslated event description instead:
  `Item.Desc()` is `title_orig`, falling back to `title` when the classic API
  omitted it, which it does exactly when the two are equal. That is why the
  match would survive a localized sidecar even so -- but the locale is gone
  from `leyning.js` rather than left as something to reason about. A localized
  `/shabbat` request therefore gets English readings, which is what hebcal-web
  does too. The parsha is matched differently -- it is the one item on the day
  whose category is `parashat` -- because `eventToClassicApiObject` tests the
  flag mask for equality, and so does `itemLeyning`. `/learning` does still
  take `lg`, because there the titles *are* the content.
- **The LRU is keyed by `(date, il)` and nothing else.** Every city in Israel
  reads the same portion on a given day, as does every city in the Diaspora, so
  a week's worth of dates is shared by all the requests for that week whatever
  the location. `singleflight` collapses the concurrent misses. A year-long
  `/hebcal?cfg=json` adds about 365 entries at once, and a cache not much
  larger than that would keep little else.
- **Every request is timed** in `readings_request_duration_seconds`, by path
  and result. That is the cost of a cache miss, which a CPU profile does not
  show: the time is spent waiting on the socket.
- **A macOS socket path must stay under ~104 bytes.** `sun_path` is that long,
  and `t.TempDir()` returns a `/var/folders/...` path that overflows it, so
  `internal/repository/readings/readingstest` anchors its socket under `/tmp`
  (as `pkg/geoip`'s test already did). readings-svc itself takes `--socket` for
  the same reason: Debian puts the socket in `/run`, which macOS has no
  equivalent of.

`readingstest.Serve` starts an `httptest.Server` on a unix socket, so the PDF
and `/shabbat` tests exercise the real transport rather than a TCP substitute.
`internal/handler/testdata/leyning/readings.json` holds one day of captured
classic-API items per `YYYY-MM-DD|<0 or 1 for Israel>` key; regenerate it from a
running sidecar when a golden needs a new date.
