# The JSON APIs

`/converter` (`cfg=json`, `cfg=xml`; the HTML page is in [converter.md](converter.md)), `/zmanim` (`cfg=json`), `/shabbat`, `/geo` and `/complete`. The calendar API (`/hebcal?cfg=json`) has [its own page](calendar-api.md), and `/shabbat?cfg=r`, the RSS form of `/shabbat`, is in [rss.md](rss.md). `/leyning` is in [torah-readings.md](torah-readings.md#the-leyning-api).

`/shabbat` includes the week's **Latest Kiddush Levana** (Maharil's
opinion, category `zmanim`, subcat `kiddushLevana`) whenever Havdalah is
on, as the calendar form does.

## Known differences from hebcal-web

- Same-day events may appear in a slightly different order within the
  `events` array.
- Molad announcements are rendered in hebcal-go's format rather than
  @hebcal/core's.
- `strict=1` validation errors return a clean `{"error": "..."}` object
  without the stack trace that koa-error appends in development mode.
- Zmanim times agree with @hebcal/core to within ~2 seconds (the inherent
  difference between the noaa-go and @hebcal/core NOAA implementations);
  minute-rounded output matches except where a value falls within 2s of a
  rounding boundary.
- `/shabbat` honors `date=` and `start=` as ways of pinning the week;
  hebcal-web reads only `dt=` and `gy`/`gm`/`gd` there and quietly falls
  back to today for the others.
- `/shabbat` answers an unreadable `dt` (`dt=44352`, `dt=DD/MM/YYYY`) 400;
  hebcal-web quietly served this week. Kept on purpose.
- hebcal-web added Kiddush Levana only when the query named a location;
  here the New York default gets it too.
- `/shabbat` with `yto=on` and no Yom Tov in the week returns `200` and an
  empty `items` array; hebcal-web applies the filter before its own
  "no events" check and answers `400`.
