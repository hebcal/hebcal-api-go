package download

import (
	"testing"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
)

// The Rosh Hashana year is whatever hebcal-go renders: a number, except in
// Hebrew, which writes it in gematriya.
func TestRenderSubjectRoshHashanaYear(t *testing.T) {
	ev := event.NewHolidayEvent(hdate.MustNew(5787, hdate.Tishrei, 1), "Rosh Hashana 5787", event.Chag, "")
	for locale, want := range map[string]string{
		"en": "Rosh Hashana 5787",
		"he": "רֹאשׁ הַשָּׁנָה תשפ״ז",
	} {
		if got := RenderSubject(ev, locale, false); got != want {
			t.Errorf("%s: got %q, want %q", locale, got, want)
		}
	}
}

// TestHolidayDescriptionSkipsDatedEvents pairs a Hebrew date's and a molad's
// flag with a holiday that does have a description, so that an empty answer
// shows the catalog was not asked.
func TestHolidayDescriptionSkipsDatedEvents(t *testing.T) {
	ev := event.NewHolidayEvent(hdate.MustNew(5787, hdate.Adar2, 14), "Purim", event.MinorHoliday, "")
	if HolidayDescription(ev, ev.Flags(), "en", false) == "" {
		t.Fatal("Purim has no description")
	}
	for _, flags := range []event.Flags{event.HebrewDate, event.Molad} {
		if got := HolidayDescription(ev, flags, "en", false); got != "" {
			t.Errorf("%v: description = %q, want the lookup skipped", flags, got)
		}
	}
}
