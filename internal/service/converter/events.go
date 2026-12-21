package converter

import (
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"
	"github.com/hebcal/hebcal-go/omer"
	"github.com/hebcal/hebcal-go/sedra"

	"github.com/hebcal/hebcal-api-go/internal/model"
)

// getEvents returns the list of holidays and other calendar events occurring
// on the given Hebrew date, leaning on hebcal.HebrewCalendar for holiday,
// Shabbat Mevarchim, and Molad events.
func getEvents(hd hdate.HDate, il bool) []calEv {
	// Matan Torah traditionally on 6 Sivan 2448
	if hd.Abs() < -479441 {
		return nil
	}
	// Look up this day's holiday/Shabbat Mevarchim/Molad events from the
	// memoized whole-year computation instead of recomputing the year per day.
	evs := holidayEventsForYear(hd.Year(), il)[hd.Abs()]
	events := make([]calEv, 0, 4)
	for _, ev := range evs {
		if hev, ok := ev.(event.HolidayEvent); ok {
			if hev.Desc() == "Chanukah: 1 Candle" {
				continue
			}
			events = append(events, holidayEv{hev})
		} else {
			events = append(events, genericEv{ev})
		}
	}
	events = append(events, parshaEvents(hd, il)...)
	events = append(events, omerEvents(hd)...)
	return events
}

// hasHolidayReading reports whether the date has a special (non-parsha) full
// Torah reading: major holidays, chol hamoed, Rosh Chodesh, fast days,
// Chanukah, and Purim all have full kriyah readings.
func hasHolidayReading(hd hdate.HDate, il bool) bool {
	const readingFlags = event.Chag | event.CholHamoed | event.RoshChodesh |
		event.MinorFast | event.MajorFast | event.ChanukahCandles
	for _, hev := range hebcal.HolidaysOnDate(hd, il) {
		if hev.Desc() == "Chanukah: 1 Candle" {
			continue // candle-lighting the previous evening; no Torah reading
		}
		if hev.Flags().Has(event.YomKippurKatan) ||
			hev.Desc() == "Ta'anit BeHaB" || hev.Desc() == "Ta'anit Bechorot" {
			continue // fast-day flag but no special Torah reading in leyning
		}
		if hev.Flags().HasAny(readingFlags) {
			return true
		}
		if hev.Desc() == "Purim" || hev.Desc() == "Shushan Purim" {
			return true
		}
	}
	return false
}

// parshaEvents returns the upcoming Torah reading for the date.
func parshaEvents(hd hdate.HDate, il bool) []calEv {
	saturday := hd.OnOrAfter(time.Saturday)
	hy := saturday.Year()
	s := sedra.New(hy, il)
	parsha := s.Lookup(saturday)
	if !parsha.Chag {
		return []calEv{parshaEv{event.NewParshaEvent(saturday, parsha, il)}}
	}
	if hasHolidayReading(hd, il) {
		return nil
	}
	mm := hd.Month()
	dd := hd.Day()
	if mm == hdate.Tishrei && dd > 2 && dd < 15 {
		st := model.SimchatTorahDate(hy, il)
		p := sedra.Parsha{Name: []string{"Vezot Haberakhah"}}
		return []calEv{parshaEv{event.NewParshaEvent(st, p, il)}}
	}
	var events []calEv
	for _, hev := range hebcal.HolidaysOnDate(saturday, il) {
		events = append(events, pseudoParshaEv{holidayEv{hev}})
	}
	return events
}

// omerEvents returns the Sefirat HaOmer count for the date, if within the
// Omer. Appended after the parsha so the events array matches the documented
// API output order.
func omerEvents(hd hdate.HDate) []calEv {
	if day := omerDay(hd); day != 0 {
		// the day is between 1 and 49 by construction
		return []calEv{omerEv{omer.MustNewOmerEvent(hd, day)}}
	}
	return nil
}

// omerDay returns the day of the Omer (1-49) for a Hebrew date, or 0 if the
// date is not during the Omer. The Omer runs from 16 Nisan through 5 Sivan;
// Nisan always has 30 days and Iyyar always has 29, so the count follows from
// the month and day alone.
func omerDay(hd hdate.HDate) int {
	dd := hd.Day()
	switch hd.Month() {
	case hdate.Nisan:
		if dd >= 16 {
			return dd - 15 // 1-15
		}
	case hdate.Iyyar:
		return dd + 15 // 16-44
	case hdate.Sivan:
		if dd <= 5 {
			return dd + 44 // 45-49
		}
	}
	return 0
}
