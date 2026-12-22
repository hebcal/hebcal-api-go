package converter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/omer"
	"github.com/hebcal/locales"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
)

// calEv is a calendar event on a specific Hebrew date, as /converter reports
// it. Render receives the raw `lg` query-string value. Desc and URL answer as
// the hebcal-go event behind the adapter does (event.CalEvent's Desc and URL);
// only the pseudo-parsha of a holiday week, which hebcal-go has no event for,
// answers for itself.
type calEv interface {
	// Desc is the canonical, untranslated description.
	Desc() string
	// Render returns the localized title for the given `lg` value.
	Render(lg string) string
	// URL is the event's page on hebcal.com, or "" when it has none.
	URL() string
	// ChanukahDay is the 1-based day of Chanukah, or 0 for other events.
	ChanukahDay() int
	// Emoji is the symbol shown beside the title, or "" for none.
	Emoji() string
}

// chanukahEmoji stands beside every day of Chanukah. The events' own emoji
// count that evening's candles, which are one more than the day.
const chanukahEmoji = "🕎"

// renderEvent renders an event description, renaming "Chanukah: N Candles"
// events to "Chanukah Day N" style.
func renderEvent(ev calEv, lg string) string {
	if day := ev.ChanukahDay(); day > 0 {
		locale := model.AliasLocale(lg)
		if !model.IsEnLocale(locale) {
			if str, ok := locales.LookupTranslation(fmt.Sprintf("Chanukah Day %d", day), locale); ok {
				return str
			}
		}
		return model.Gettext("Chanukah", locale) + " " + model.Gettext("day", locale) + " " + strconv.Itoa(day)
	}
	return ev.Render(lg)
}

// ------------------------------------------------------------------ holiday

// holidayEv adapts a hebcal-go HolidayEvent.
type holidayEv struct {
	Ev event.HolidayEvent
}

func (h holidayEv) Desc() string     { return h.Ev.Desc() }
func (h holidayEv) URL() string      { return h.Ev.URL() }
func (h holidayEv) ChanukahDay() int { return h.Ev.ChanukahDay }

func (h holidayEv) Emoji() string {
	if h.Ev.ChanukahDay > 0 {
		return chanukahEmoji
	}
	return h.Ev.Emoji()
}

func (h holidayEv) Render(lg string) string {
	locale := model.AliasLocale(lg)
	if h.Ev.Flags().Has(event.RoshChodesh) {
		// look up the month translation with the "Tamuz" spelling, which is
		// what the locale catalogues use
		month := strings.ReplaceAll(strings.TrimPrefix(h.Ev.Desc(), "Rosh Chodesh "), "Tammuz", "Tamuz")
		return jsutil.SmartApostrophe(model.Gettext("Rosh Chodesh", locale) + " " + model.Gettext(month, locale))
	}
	return h.Ev.Render(locale)
}

// genericEv adapts any other hebcal-go event (Molad, Shabbat Mevarchim)
// unchanged. Neither has a page, so URL is empty for every event this wraps
// today.
type genericEv struct {
	Ev event.CalEvent
}

func (g genericEv) Desc() string     { return g.Ev.Desc() }
func (g genericEv) URL() string      { return g.Ev.URL() }
func (g genericEv) ChanukahDay() int { return 0 }
func (g genericEv) Emoji() string    { return "" }

func (g genericEv) Render(lg string) string {
	return jsutil.SmartApostrophe(g.Ev.Render(model.AliasLocale(lg)))
}

// ------------------------------------------------------------------- parsha

// parshaEv adapts the weekly Torah portion read on a given Saturday.
type parshaEv struct {
	Ev event.ParshaEvent
}

func (p parshaEv) Desc() string     { return p.Ev.Desc() }
func (p parshaEv) URL() string      { return p.Ev.URL() }
func (p parshaEv) ChanukahDay() int { return 0 }
func (p parshaEv) Emoji() string    { return "" }

func (p parshaEv) Render(lg string) string {
	locale := model.AliasLocale(lg)
	prefix := model.Gettext("Parashat", locale)
	return jsutil.SmartApostrophe(prefix + " " + p.Ev.Parsha.Render(locale))
}

// pseudoParshaEv represents "Parashat <holiday>" when the upcoming Saturday
// has a special holiday Torah reading instead of a regular parsha.
type pseudoParshaEv struct {
	H holidayEv
}

func (p pseudoParshaEv) Desc() string     { return "Parashat " + p.H.Ev.Basename() }
func (p pseudoParshaEv) ChanukahDay() int { return 0 }
func (p pseudoParshaEv) Emoji() string    { return "" }
func (p pseudoParshaEv) URL() string      { return p.H.URL() }

func (p pseudoParshaEv) Render(lg string) string {
	locale := model.AliasLocale(lg)
	return model.Gettext("Parashat", locale) + " " + model.Gettext(p.H.Ev.Basename(), locale)
}

// --------------------------------------------------------------------- omer

// omerEv is the Sefirat HaOmer count for a date.
type omerEv struct {
	Ev omer.OmerEvent
}

func (o omerEv) Desc() string     { return o.Ev.Desc() }
func (o omerEv) URL() string      { return o.Ev.URL() }
func (o omerEv) ChanukahDay() int { return 0 }
func (o omerEv) Emoji() string    { return "" }

func (o omerEv) Render(lg string) string {
	return o.Ev.Render(model.AliasLocale(lg))
}
