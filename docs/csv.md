# The CSV calendars (`/v4/…csv`)

`internal/service/csv` serves `download.hebcal.com/v4/<data>/<name>.csv` (and
the `/v2/h/` and `/hebcal/index.cgi/` spellings of it), the
Outlook-compatible export of the same `/v4/` calendar the PDF draws. It is a
port of `@hebcal/rest-api`'s `src/csv.ts` (`eventToCsv()`) and of hebcal-web's
`eventsWithParshaToCsv()` / `getCsvParshaMemo()` (`src/parshaCommon.js`), and
it shares everything up to the event list with the PDF through
`internal/service/download`: `Decode(ctx, u, ".csv")`, `ParamsFromMessage`,
and `GenerateCalEvents` (the raw, category-filtered hebcal-go events that
`pdf.Generate` flattens into cells). `handler.download`, mounted on all three
download URL shapes, sends `.csv` to `csvDownload`, `.ics` to `icsDownload`,
`.pdf` to `pdfDownload`, and answers any other extension 404; all three go
through the one download concurrency limiter (`-download-max-concurrency`), and
the CSV path needs no fonts.

The bar is the same bytes production serves, and it was measured that way: a scratch harness ran hebcal-web's own
`deserializeDownload` → `makeHebcalOptions` → `makeHebrewCalendar` →
`eventsWithParshaToCsv` against the handler test databases and diffed the
result row by row with this service's output. Across about 40 URLs (the samples
from the access log, every locale family, euro dates, `h12`, Israel, ZIP and
lat/long locations, alternate dates in both month modes, omer, Yom Kippur
Katan, Shabbat Mevarchim, fast-time options, yom-tov-only, no-minor) every row
matched except the cases listed below. It is worth re-running that harness
before changing anything here.

Things that are not obvious:

- **Rows are written with `encoding/csv`** (`UseCRLF`). A field is quoted only
  when it needs to be (a comma, a quote, a leading space), `"` is doubled, and
  commas are no longer deleted from the subject or turned into `;` in the
  description -- a deliberate divergence from production's always-quoted,
  comma-rewritten rows. Newlines in a description are still flattened to
  `" / "`, which a CSV writer would otherwise have to quote.
- **Every document starts with a UTF-8 BOM** -- a deliberate divergence.
  hebcal-web writes one only for a non-English locale, but an English
  calendar is not ASCII either ("Sukkot III (CH’’M)", "Sh’vat"), and without
  the BOM Excel reads it as Windows-1252. Lines end in CRLF, the last one
  included.
- **A CSV spans several years, a PDF one.** hebcal-web applies
  `getNumYears()` to `.ics`/`.csv` only: 7 by default, capped by candle-lighting
  (4), sedrot or omer (5), omer+sedrot (4), alternate dates (2–4) and any daily
  learning (2), and 1 with two or more daily series. `numYears` ports it.
- **The description's priority** is: the special-Shabbat / Rosh Chodesh names
  for a weekly portion (`" + "`-joined, or "Machar Chodesh" before a new month);
  then the event's own memo (hebcal-go's `event.Memo`) -- the molad for
  Shabbat Mevarchim (via `shabbat.MevarchimMoladMemo`, for this service's
  clock rules), "Minor Day of Atonement on the day preceeding Rosh Chodesh
  <month>" (sic, untranslated) for Yom Kippur Katan, the coming portion or
  festival reading for erev-Shabbat candle-lighting; then the first sentence of the
  `MEMO:` catalog entry (Hebrew for Hebrew locales, English otherwise); then,
  for a timed event, its linked event rendered in full ("Fast begins" →
  "Tzom Gedaliah", erev-Yom-Tov candles → "Erev Sukkot").
- **Erev-Shabbat candle-lighting in a festival week names the festival
  reading** ("Sukkot Shabbat Chol ha-Moed", "Pesach I" -- but plain "Pesach" in
  Israel), which hebcal-go's `sedra` reports as the chag week's name.
- **Yizkor's description is the holiday it is recited on** ("Yom Kippur"), as
  for a timed event's linked event.
- **Kiddush Levana carries no description**, deliberately: hebcal-web's memo
  for it is going away, so the CSV starts without it.
- **Brief vs full subjects** follow `shouldRenderBrief()`: timed events,
  Hebrew dates other than the 1st, daily learning, Shabbat Mevarchim and Yom
  Kippur Katan are brief, through hebcal-go's `event.RenderBrief` and the
  learning events' own `RenderBrief`; descriptions come from their `Memo`. The
  appended Hebrew (`lg=ah`/`sh`) is always the brief form.
- **Rosh Hashana's year is gematriya in Hebrew** ("רֹאשׁ הַשָּׁנָה תשפ״ז") and a
  number elsewhere, as hebcal-go renders it -- deliberately unlike
  `@hebcal/core`, which writes a number in Hebrew too. This applies to every
  output (CSV, PDF, `/shabbat`, `/converter`).
- **Daily-learning subjects keep typewriter apostrophes** ("Fourth Year's
  Fruit"); every other subject is smartened.
- **A Hebrew date leads its day**, and the readings-svc learning rows sit in
  the learning slot, interleaved with the series hebcal-go generated in
  `download.LearningOrder` (see [daily-learning.md](daily-learning.md#daily-learning-order)): the download form's,
  with **929 first** -- hebcal-web keeps the selected series in a JavaScript
  object, whose integer-like key `929` iterates before every other. That order
  fixed the same cells in the PDF.

Known differences from production (every other row of the sweep is
byte-identical):

1. Zmanim about a minute off on some times (noaa-go vs @hebcal/core), as in
   the PDFs.
2. Hebrew Nach Yomi spells Amos "עָמוּס" where production writes "עָמוֹס":
   `@hebcal/learning` and `@hebcal/leyning` translate it differently, the
   website loads leyning's catalog last, and the generated
   github.com/hebcal/locales kept learning's. A catalog-precedence question for
   that generator.
3. `lg=ah` Shabbat Mevarchim: production appends "מְבָרְכִים חוֹדֶשׁ Teves",
   because `MevarchimChodeshEvent` translates the month into the calendar's
   locale in its constructor; this service writes "טֵבֵת". Not reproduced.
4. Hebrew-month (`mm=1`/`mm=2`) is ignored, as in the iCalendar feeds (see
   [holiday-feeds.md](holiday-feeds.md)): production appends the next Tishrei from `year+1`
   and adds Gregorian-date rows; here the request is read as a Gregorian-month
   one.
