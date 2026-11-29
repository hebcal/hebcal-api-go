package hebcalapi

import (
	"time"

	"github.com/hebcal/hdate"
	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hebcal"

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

// params is the request as the download package's generator reads it.
func (r *Request) params() *download.Params {
	p := &download.Params{
		Opts:            r.Opts,
		YomTovOnly:      r.YomTovOnly,
		NoMinorHolidays: r.NoMinorHolidays,
		LG:              r.LG,
		Locale:          r.Locale,
	}
	return p
}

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
	const none = event.HebrewDate | event.OmerCount | event.Molad | download.LearningFlags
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
