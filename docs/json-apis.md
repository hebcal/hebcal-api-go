# The JSON APIs

`/converter`, `/zmanim` (`cfg=json`), `/shabbat`, `/geo` and `/complete`. The calendar API (`/hebcal?cfg=json`) has [its own page](calendar-api.md).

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
- `/shabbat` with `yto=on` and no Yom Tov in the week returns `200` and an
  empty `items` array; hebcal-web applies the filter before its own
  "no events" check and answers `400`.
