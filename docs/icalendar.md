# pkg/icalendar

The RFC 5545 serializer every iCalendar feed here writes through (holiday, Yahrzeit, zmanim, static), a port of `@hebcal/icalendar` (hebcal-icalendar 7.0.6).

## pkg/icalendar is a serializer, not a port of the IcalEvent class

`IcalEvent`'s constructor mixes two jobs: deciding what an event says (brief
or full render, emoji placement, category from flags, the default alarm, the
UID) and writing it down. Only the second lives in `pkg/icalendar`, which
takes a resolved `icalendar.Event` and knows nothing about hebcal-go. The
first belongs to the service that owns the events -- `yahrzeit.ICS` today, a
holiday-feed service later -- because everything it needs
(`shouldRenderBrief`, `renderSubject`, the category table) already lives under
`internal/service/` and `pkg/` deliberately imports nothing from `internal/`.
`AlarmUserEvent`, `AlarmOmer`, `AlarmCandleLighting`, `AbsoluteAlarm` and
`DefaultUID` are exported for those services; `internal/service/ical` (the
static feeds) uses `AlarmOmer` and `DefaultUID`, and Kindness a Day the
`RRule` field.

## Line folding

RFC 5545 limits a physical line to 75 octets. Content is cut at **74**, as
`foldLine` does, because a continuation line spends one octet on its leading
space. The cut never lands inside a UTF-8 sequence or a grapheme cluster
(nikud stays with its letter, a ZWJ family or a flag stays whole, CR stays
with LF). `github.com/rivo/uniseg` does the segmenting, and only at a
candidate break whose neighbours are not both ASCII -- between two ASCII
characters there is always a boundary, which settles most breaks for free.

Two deliberate differences from `foldLine`, neither reachable from a real feed:

- **A cluster too wide for the next line is not carried over.** `foldLine`
  backs a break up to the start of the cluster it would split even when that
  cluster is 73+ octets, and the carried-over part then overflows the next
  line (found by `FuzzFoldLine`: two ASCII characters, 37 combining marks, one
  more). Here such a cluster is cut where it crosses the limit.
- **The all-ASCII fast path keeps CRLF together**; `foldLine`'s cuts at fixed
  offsets.

A 100 KB, three-person, twenty-year feed takes ~0.9 ms end to end
(`BenchmarkICS`), folding about 13% of it; there is nothing in it worth
optimizing.

## VTIMEZONE

`icalendar.ZoneInfo` reads `<dir>/<tzid>.ics` (`-zoneinfo`, default
`/var/www/zoneinfo`), the tree vzic generates; hebcal-devops'
`cloud-config/web-api.yaml` builds it on the api hosts. The cache is unbounded on purpose --
there are ~344 files, only successful reads are stored, and the identifier is
validated before it becomes a path, so a request cannot grow it. A missing
directory or zone is not an error: the feed goes out with `X-WR-TIMEZONE` and
no definition, as hebcal-web's does.
