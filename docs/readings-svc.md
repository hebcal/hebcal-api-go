# The readings-svc sidecar

What this service cannot do in Go comes from
[readings-svc](https://github.com/hebcal/readings-svc), a small Node.js process
in a sibling checkout (`../readings-svc`) that wraps the mature `@hebcal`
packages and answers HTTP **over a unix domain socket**
(`-readings`, default `/run/hebcal/readings-svc.sock`):

- `/learning` — the eight daily-learning series with no Go schedule, for the PDF,
  CSV and iCalendar calendars, `/hebcal`, and the static `/ical/` feeds.

Torah readings used to come from it as well. They are now computed in-process
([torah-readings.md](torah-readings.md)), and nothing here calls its
`/leyning`, `/torahMemo` or `/shabbatTorahReading`.

`internal/repository/readings` is the whole client: the socket transport, the
`Item` type and the request builder. Every caller shares one `*readings.Client`,
so there is one socket, one connection pool and one place that knows the
transport. Keep it that way, the same rule CLAUDE.md states for `httpx`.

`/learning` answers in `@hebcal/rest-api`'s classic-API item shape; an item's
`category` names its series, and `Item.Desc()` is its untranslated description:
`title_orig`, falling back to `title` when the classic API omitted it, which it
does exactly when the two are equal. It takes `lg`, because the titles are the
content.

Two things about the client are load-bearing:

- **Every request is timed** in `readings_request_duration_seconds`, by path
  and result. A CPU profile does not show that cost: the time is spent waiting
  on the socket.
- **A macOS socket path must stay under ~104 bytes.** `sun_path` is that long,
  and `t.TempDir()` returns a `/var/folders/...` path that overflows it, so
  `internal/repository/readings/readingstest` anchors its socket under `/tmp`
  (as `pkg/geoip`'s test already did). readings-svc itself takes `--socket` for
  the same reason: Debian puts the socket in `/run`, which macOS has no
  equivalent of.

`readingstest.Serve` starts an `httptest.Server` on a unix socket, so the tests
exercise the real transport rather than a TCP substitute.
