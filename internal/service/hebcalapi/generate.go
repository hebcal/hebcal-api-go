package hebcalapi

import (
	"strconv"
	"strings"

	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
)

// Generate produces the calendar's events: hebcal-go's, after the yom-tov-only
// and no-minor-holiday filters, cut to the hard cap for a date range.
func (r *Request) Generate() ([]event.CalEvent, error) {
	events, err := download.GenerateCalEvents(r.params())
	if err != nil {
		return nil, model.BadRequest("%s", err.Error())
	}
	if r.StartEnd && len(events) > maxRangeEventsHard {
		events = events[:maxRangeEventsHard]
	}
	// The website has pages only for Hebrew years 5513-6260; a calendar that
	// reaches outside them links nowhere.
	if n := len(events); n > 0 {
		hy1, hy2 := events[0].Date().Year(), events[n-1].Date().Year()
		r.noLinks = !model.YearIsSupported(hy1, true) || !model.YearIsSupported(hy2, true)
	}
	return events, nil
}

// params is the request as the download package's generator and renderers
// read it.
func (r *Request) params() *download.Params {
	p := &download.Params{
		Opts:                 r.Opts,
		YomTovOnly:           r.YomTovOnly,
		NoMinorHolidays:      r.NoMinorHolidays,
		LG:                   r.LG,
		Locale:               r.Locale,
		RTL:                  model.IsHebrewLocale(r.Locale),
		AppendHebrew:         r.AppendHebrew,
		AddAltDates:          r.AddAltDates,
		AddAltDatesForEvents: r.AddAltDatesForEvents,
		Euro:                 r.Euro,
	}
	switch r.Clock {
	case event.Clock12:
		p.Hour12 = 1
	case event.Clock24:
		p.Hour12 = 2
	}
	if r.Location != nil {
		p.SetLocationNames(r.Location)
	}
	return p
}

// DownloadParams is the request as the download calendars' renderers (the
// iCalendar feed, the CSV) read it.
func (r *Request) DownloadParams() *download.Params { return r.params() }

// LearningRange is the span of days to fetch readings-svc's learning rows for.
func (r *Request) LearningRange() (time.Time, time.Time) {
	return download.LearningRange(r.params())
}

// LeyningRange is the span of days whose events can have a Torah reading, and
// false when none can. Timed candle-lighting and Havdalah, Hebrew dates, the
// Omer, the molad and daily learning never do. Nor does a calendar that begins
// before the Gregorian year 100: readings-svc rejects those dates, as hebcal-go
// drops the weekly portion and daily learning there.
func LeyningRange(events []event.CalEvent) (model.GregDate, model.GregDate, bool) {
	const none = event.HebrewDate | event.OmerCount | event.Molad | event.DailyLearning
	var first, last hdate.HDate
	found := false
	for _, ev := range events {
		if ev.Flags().HasAny(none) {
			continue
		}
		if kind, ok := hebcal.TimedKindOf(ev); ok && (kind == hebcal.CandleLighting || kind == hebcal.Havdalah) {
			continue
		}
		if !found {
			first = ev.Date()
			found = true
		}
		last = ev.Date()
	}
	if !found {
		return model.GregDate{}, model.GregDate{}, false
	}
	if gy, _, _ := first.ProlepticGreg(); gy < 100 {
		return model.GregDate{}, model.GregDate{}, false
	}
	return model.GregDateOfHDate(first), model.GregDateOfHDate(last), true
}

// DownloadFilename names a saved calendar, without its extension:
// "hebcal_2026_4_new_york_city", "hebcal_5787h", "hebcal_2026_2027_jerusalem".
func (r *Request) DownloadFilename() string {
	o := &r.Opts
	name := "hebcal"
	switch {
	case o.Year != 0 && !r.StartEnd:
		name += "_" + strconv.Itoa(o.Year)
		if o.IsHebrewYear {
			name += "h"
		}
		if r.month != 0 {
			name += "_" + strconv.Itoa(r.month)
		}
	case r.StartEnd:
		y1, _, _ := o.Start.ProlepticGreg()
		y2, _, _ := o.End.ProlepticGreg()
		name += "_" + strconv.Itoa(y1)
		if y1 != y2 {
			name += "_" + strconv.Itoa(y2)
		}
	}
	if loc := r.Location; loc != nil {
		s := loc.Zip
		if s == "" {
			s = loc.Asciiname
		}
		if s == "" {
			s = loc.ShortName()
		}
		if s != "" {
			name += "_" + strings.ReplaceAll(jsutil.MakeAnchor(s), "-", "_")
		}
	}
	return name
}

// OutOfRange reports a year the website has no calendar for, which a feed or
// script answers 410 Gone.
func (r *Request) OutOfRange() bool {
	return !r.StartEnd && r.Opts.Year != 0 && !model.YearIsSupported(r.Opts.Year, r.Opts.IsHebrewYear)
}
