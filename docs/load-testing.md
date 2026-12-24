# Load testing and profiling

The production hosts have **one vCPU** each (`sar` reports `(1 CPU)`), so
the question under load is almost always CPU, not memory or disk. This page
covers the two tools for answering it: `-pprof-addr`, which profiles a running
server, and `cmd/hebcal-replay`, which replays a real access log against a
test server with the original timing.

## What a slow minute in production looks like

The first spike investigated with these tools (2026-12-03, about 12:15–12:40
UTC) had every symptom of a single saturated core, and none of a stall:

- Bursts of **25–48 requests per second for about 15 seconds**, against a
  baseline of 5–8, nearly all of them CSV downloads from a crawler sweeping
  random geonameids and years (distinct IPs, browser user agents, a
  hebcal.com form referer). Each URL was unique, so Varnish had nothing to
  serve from cache. To count arrivals per second from the access log (the
  logged `time` is when the response *finished*):

  ```sh
  jq -r 'select(.time >= T0 and .time <= T1) | (.time - .duration)/1000 | floor' \
      /var/log/hebcal/api.log | sort | uniq -c
  ```

- A CSV costs roughly 25–30 ms of CPU on the production vCPU: 3–4 times what
  `BenchmarkCSVDownload` measures on a development machine. One core
  therefore drains about 35 CSVs a second, so a 15-second burst at 40 a second
  builds a backlog of a few hundred requests, and latency climbs to 2–4
  seconds.
- Go time-slices every runnable request, so **every route slows down at
  once**: `/converter` and `/complete`, which render almost nothing, showed
  the same 2–3 s P99 as the CSVs. In the access log, the requests of a burst
  finish together.
- `sar`'s 5-minute averages (25–42 % user) hide this completely. iowait stayed
  near 0.1 % and memory was flat; GC pauses were around 100 µs.
- The flat ~2 s plateaus in Grafana's P99 panels are a charting effect:
  `histogram_quantile` over a 5-minute `rate()` window holds a single burst's
  latencies for exactly that window.

### What `-download-max-concurrency` does on one core

Replaying a burst shaped like the one above (`-speed 4` on a faster core
pinned with `taskset -c 0`, to get the production ratio of load to capacity)
gave:

| cap | CSV p50 / p99 | `/converter` p50 / p99 |
|---|---|---|
| 16 | 1.2 s / 3.4–4.4 s | 1.1 s / 2.2–4.2 s |
| 2  | 1.2–1.9 s / 2.9–3.5 s | 0.19 s / 0.6–1.3 s |

Under a sustained overload the backlog sets the download latency whatever the
cap. A low cap stops the backlog from spilling onto every other route, because
the queued downloads wait in the limiter instead of competing for the CPU. The
cap of 16 in `etc/hebcal-api.service` was sized for memory (about 30 MiB of
live heap per PDF render), which is not the limit on a one-vCPU host. What
does shorten the download latency is less CPU per render, more cores, or
shedding sooner (`-download-queue-timeout`).

### CPU per render

`go test -run XXX -bench CSVDownload -cpuprofile cpu.out ./internal/handler/`
(with the sqlite build tags) profiles the CSV path. On hebcal-go v0.51.0 and
hebcal/locales v1.2.0, two library costs stood out, and together they are
about a third of a CSV render:

- `hebcal.HebrewCalendar` scans the whole year's holiday list for every day
  of the range (`for _, holidayEv := range holidaysYear { if hd ==
  holidayEv.Date() …`), which is about 14 % of the CPU. An index by date,
  built once next to the `HolidaysForYear` cache, removes it.
- `locales.LookupTranslation` goes through x/text's `Printer.Sprintf` and its
  catalog decoder on every call: about 16 % of the CPU and half of all
  allocations, much of it copying long `MEMO:` paragraphs. A plain
  `map[string]string` per language, emitted by the catalog generator, removes
  it.

Prototyped through `replace` directives, the two together took a four-year
candle-lighting CSV from 7.3 ms to 4.8 ms, 2.43 MB to 1.61 MB and 42k to 26k
allocations, and the whole test suite still passed. They belong upstream.

## Profiling a running server: `-pprof-addr`

```sh
hebcal-api … -pprof-addr 127.0.0.1:6060
```

This starts `net/http/pprof` on a listener of its own, never on the API port,
so nothing Varnish routes to can reach it. It is off by default. Keep it on
loopback and reach it over ssh (`ssh -L 6060:127.0.0.1:6060 api4`): a
profile shows request URLs, and taking one costs CPU on a one-CPU host. With
the listener it also turns on mutex profiling (1 event in 100) and block
profiling (events of 1 ms or more, which includes requests waiting for a
download slot).

```sh
go tool pprof -http :8000 http://127.0.0.1:6060/debug/pprof/profile?seconds=20   # CPU
go tool pprof http://127.0.0.1:6060/debug/pprof/heap
go tool pprof http://127.0.0.1:6060/debug/pprof/block
curl -s 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=1' | less              # what every goroutine is doing
curl -so trace.out 'http://127.0.0.1:6060/debug/pprof/trace?seconds=5' && go tool trace trace.out
```

A CPU profile taken during a burst answers "where does the time go under
load"; a goroutine dump answers "what is everyone waiting for".

## Sizing the LRU caches

`pkg/lrucache` counts what each cache does, under the label `cache`:
`geoname` and `zip` (`pkg/geodb`), `leyning` (`readings`) and `torah-memo`
(`ical`). hebcal-go's own holiday cache is not among them.

```promql
# hit rate
sum by (cache) (rate(cache_lookups_total{result="hit"}[1h])) / sum by (cache) (rate(cache_lookups_total[1h]))
# evictions a second, and how full each cache is
sum by (cache) (rate(cache_evictions_total[1h]))
cache_entries / cache_capacity
# mean cost of a readings-svc miss, by path
sum by (path) (rate(readings_request_duration_seconds_sum[1h])) / sum by (path) (rate(readings_request_duration_seconds_count[1h]))
```

A cache that evicts nothing is big enough, whatever its hit rate: its misses
are first requests, which no size avoids. One that evicts steadily with a poor
hit rate may gain from more room. Judge it after a day, since every restart
empties the caches (and the 10-minute geonames check empties `geoname` when
the file was replaced).

Lookups are not requests: `leyning` is asked once per day of the range, seven
times for a week, and requests that share one fetch each count their own
misses.

On 2026-12-23 one host's log had 77,784 requests by `geonameid` and 7,811 by
`zip` (a `/v4/` URL encodes its location, so those are in neither count). The
100 most popular geonameids were 23 % of the first; no other id appeared more
than 17 times, so there were at least 3,500 more. The 50 most popular ZIP codes
were 59 % of the second.

The same day, `leyning` at 1,500 entries and `torah-memo` at 32 were full
within minutes of a restart and turned over about every 3 and 10 minutes, so
they went to 20,000 and 256. Of the `/hebcal?cfg=json` requests that name a
year, about four in five asked for the current one and most of the rest for
2017-2045.

Overnight on 2026-12-24, across all hosts, `geoname` at 10,000 entries hit
about 27 % of the time once full. While it filled, it had hit about 20 % at
3,000-5,500 entries and 25 % just after it was full, so it went to 5,000: a
crawler working through every place in the sitemap defeats any size worth
having. `leyning` filled in four hours and then evicted steadily, but still hit
80-98 % outside short sweeps of many years. `torah-memo` evicted almost
nothing.

## Replaying production: `cmd/hebcal-replay`

```sh
go build -o hebcal-replay ./cmd/hebcal-replay
hebcal-replay -target http://TEST_HOST:8082 \
    -from 2026-12-03T12:10:00Z -to 2026-12-03T12:45:00Z \
    -out results.jsonl api.log.1.gz
```

It sends each access-log line as a request at the moment it originally
*started* (finish time less duration), scaled by `-speed`. Sends are
open-loop: a slow response never holds up the next one, so a flood arrives as
a flood and queueing shows in the latencies, as it did in production. A
replay that waited for each response would hide exactly the effect it is meant
to reproduce.

What makes a replayed request do what the original did:

| from the log | sent as | why |
|---|---|---|
| `host` | `Host` | routing, and the 421 for `/converter` on download.hebcal.com |
| `ua` | `User-Agent` | the Yahrzeit routes vary on it |
| `ip` | `X-Client-IP` | GeoIP lookups and the access log on the test server |
| `enc` (the response's `Content-Encoding`) | `Accept-Encoding`, else `identity` | compression costs what it did |
| `inm`, `ims` | `If-None-Match`, `If-Modified-Since` | a logged 304 is a 304 again, not a render |
| `postBody` | the POST body | `POST /mcp`, only with `-methods GET,HEAD,POST` |

The log is read in a streaming pass and reordered by start time within
`-window` (2 minutes by default), so a day's log is never held in memory, and
`.gz` files are read directly. `-match` and `-skip` filter by URL regexp,
`-limit` stops early, `-dry-run` reports what would be sent, and
`-max-inflight` drops (and counts) requests rather than let the generator
itself run away.

At the end it prints, for each route group (`csv`, `ics`, `pdf`, `xml`, or
the first path segment), the replayed latencies beside the ones logged for
the same requests, the status codes that came out differently, and the
sender's lag behind its schedule. If that lag is more than a few
milliseconds, the load generator was the bottleneck and the run says nothing
about the server.

### Setting up a test server

- **Same size as production**: a one-vCPU droplet, with the same
  `GOMEMLIMIT`, `MemoryHigh`/`MemoryMax` and `-download-max-concurrency`
  (`etc/hebcal-api.service`). Shared vCPUs have steal time that varies, so
  repeat each run.
- **Run the replay from a second machine.** On a one-CPU target, a
  co-located load generator takes the CPU the measurement is about.
- **Give it every dependency production has**: the real `zips.sqlite3`
  and `geonames.sqlite3` (the test databases only know a handful of places,
  and an unknown geonameid answers a cheap 404), `-zoneinfo`, readings-svc
  (for `/shabbat` and the daily-learning PDFs) and ideally a MySQL copy for
  `/v3/`. A request that hits a missing dependency answers fast and flatters
  the results; watch the "status changed" list for it.
- **Start it with `-pprof-addr`**, and take a CPU profile and a goroutine
  dump during the burst.
- **Sweep one variable at a time**: `-speed` (1, 2, 4) to find where the
  service falls over, then `-download-max-concurrency` (1, 2, 4, 8, 16) and
  `-download-queue-timeout` at the speed that hurts.

What a replay cannot reproduce: the access log holds only Varnish misses, so
it replays the load that reached this service and nothing about Varnish
itself. `POST /mcp` requests that depend on an MCP session may answer
differently, and the response bodies and request bodies other than MCP's are
not logged.
