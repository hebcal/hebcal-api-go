package model

import (
	"strings"
	"time"

	"github.com/hebcal/locales"
)

// CalendarNames holds the localized vocabulary for one language.
type CalendarNames struct {
	// Months are the full Gregorian month names used in a page title.
	Months [12]string
	// MonthsAfterDay are the same names as written after a day number
	// ("29 ноября"), declined where the language declines them.
	MonthsAfterDay [12]string
	// MonthsShort are the abbreviated names used in the Gregorian date range
	// beneath a Hebrew-month title, and the fridge page's date column.
	MonthsShort [12]string
	// Weekdays are the column headings, Sunday first.
	Weekdays [7]string
}

// namesByLocale is keyed by the lower-cased locale name, not by the short `lg`
// code. It holds every catalog locale with a complete set of month and
// weekday names (the catalog's MONTH:, MONTH_AFTER_DAY:, MONTH_SHORT: and
// WEEKDAY: keys). Locales absent here fall back to English, as the
// transliterated locales (`s`, `ashkenazi`) do: their event text is Latin
// script, so English month names are the right pairing.
var namesByLocale = buildCalendarNames()

func buildCalendarNames() map[string]CalendarNames {
	out := make(map[string]CalendarNames)
	for _, locale := range locales.AllLocales {
		if n, ok := calendarNamesFromCatalog(locale); ok {
			out[strings.ToLower(locale)] = n
		}
	}
	return out
}

// calendarNamesFromCatalog reads one locale's names, reporting false unless
// every one of them is in the catalog, so a locale never mixes its own names
// with English ones.
func calendarNamesFromCatalog(locale string) (CalendarNames, bool) {
	var n CalendarNames
	complete := true
	lookup := func(key string) string {
		s, ok := locales.LookupTranslation(key, locale)
		complete = complete && ok
		return s
	}
	for m := range 12 {
		en := time.Month(m + 1).String()
		n.Months[m] = lookup("MONTH:" + en)
		n.MonthsAfterDay[m] = lookup("MONTH_AFTER_DAY:" + en)
		n.MonthsShort[m] = lookup("MONTH_SHORT:" + en)
	}
	for d := range 7 {
		n.Weekdays[d] = lookup("WEEKDAY:" + time.Weekday(d).String())
	}
	return n, complete
}
