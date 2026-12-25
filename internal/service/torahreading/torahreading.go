// Package torahreading says what is read from the Torah on a calendar event:
// as the "leyning" object of the JSON APIs, and as the text the iCalendar
// feeds, RSS feeds and FullCalendar events carry.
//
// The readings are github.com/hebcal/leyning's, computed in-process in a few
// microseconds, so nothing here is cached and nothing can fail. They depend only on the event and the schedule: the text is English
// whatever language the calendar is in.
package torahreading

import (
	"strings"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/leyning"
	"github.com/hebcal/leyning/triennial"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
)

// noReading are the events that never have a Torah reading of their own, even
// on a day that has one.
const noReading = event.OmerCount | event.ShabbatMevarchim | event.Molad |
	event.User | event.HebrewDate | event.DailyLearning

// For is the reading of an event on the schedule of Israel or the Diaspora:
// the weekly portion's or the holiday's. It is nil for an event without one,
// which every event with a clock time is.
func For(ev event.CalEvent, il bool) *leyning.Reading {
	if ev.Flags().HasAny(noReading) {
		return nil
	}
	if _, timed := ev.(event.Timed); timed {
		return nil
	}
	if pe, ok := ev.(event.ParshaEvent); ok {
		r, err := leyning.ForParshaHaShavua(pe)
		if err != nil {
			return nil // not a portion the readings know
		}
		return r
	}
	return leyning.ForHoliday(ev, il)
}

// Classic is an event's reading as the classic API's "leyning" object: each
// aliyah as "Genesis 1:1-2:3", the whole Torah reading, the Haftarot and the
// maftir, with " | " and the occasion after each part a special Shabbat
// replaces, and for a weekly portion the triennial cycle's aliyot (from Hebrew
// year 5745). It is nil for an event without a reading, and empty but not nil
// for Shushan Purim on Shabbat, which displaces nothing.
func Classic(ev event.CalEvent, il bool) jsutil.OrderedObj {
	r := For(ev, il)
	if r == nil {
		return nil
	}
	// The keys' order is part of the API: the numbered aliyot, the
	// summaries, the maftir, and the triennial cycle.
	numbered, maftir := aliyot(r.FullKriyah, true)
	obj := append(jsutil.OrderedObj{}, numbered...)
	for _, s := range []struct{ key, text, reason string }{
		{"torah", r.Summary, ""},
		{"haftarah", r.HaftarahSummary, reasonOf(r.Haftarah)},
		{"haftarah_sephardic", r.SephardicSummary, reasonOf(r.Sephardic)},
		{"haftarah_chabad", leyning.Summarize(r.Chabad), reasonOf(r.Chabad)},
	} {
		if s.text != "" {
			obj = append(obj, jsutil.KV{Key: s.key, Val: withReason(s.text, s.reason)})
		}
	}
	obj = append(obj, maftir...)
	if pe, ok := ev.(event.ParshaEvent); ok {
		if tri, err := triennial.ForParshaHaShavua(pe); err == nil {
			numbered, maftir := aliyot(tri.Aliyot, false)
			obj = append(obj, jsutil.KV{Key: "triennial", Val: append(numbered, maftir...)})
		}
	}
	return obj
}

// aliyot renders a Torah reading's numbered aliyot, and its maftir, with
// the occasion of each that a special Shabbat replaces if reasons is set.
func aliyot(a leyning.Aliyot, reasons bool) (numbered, maftir jsutil.OrderedObj) {
	for _, num := range a.Keys() {
		text := a[num].String()
		if reasons {
			text = withReason(text, a[num].Reason)
		}
		if num == "M" {
			maftir = jsutil.OrderedObj{{Key: "maftir", Val: text}}
		} else {
			numbered = append(numbered, jsutil.KV{Key: num, Val: text})
		}
	}
	return numbered, maftir
}

// reasonOf is the occasion a Haftarah is read for in place of the weekly
// portion's own, or "". All of its passages have the same one.
func reasonOf(haftarah []leyning.Aliyah) string {
	if len(haftarah) == 0 {
		return ""
	}
	return haftarah[0].Reason
}

func withReason(text, reason string) string {
	if reason == "" {
		return text
	}
	return text + " | " + reason
}

// Memo is an event's reading as text, a line to each part, or "" when it has
// none:
//
//	Torah: Genesis 18:1-22:24
//	Haftarah: II Kings 4:1-37
//	Haftarah for Sephardim: II Kings 4:1-23
//
// The Haftarah is followed by its occasion and by its place among the Haftarot
// around Tish'a B'Av, if it has either.
func Memo(ev event.CalEvent, il bool) string {
	r := For(ev, il)
	if r == nil {
		return ""
	}
	var lines []string
	if r.Summary != "" {
		lines = append(lines, "Torah: "+r.Summary)
	}
	if r.HaftarahSummary != "" {
		s := withReason(r.HaftarahSummary, reasonOf(r.Haftarah))
		lines = append(lines, "Haftarah: "+withReason(s, theme(r.HaftarahTheme)))
	}
	if r.SephardicSummary != "" {
		lines = append(lines, "Haftarah for Sephardim: "+r.SephardicSummary)
	}
	return strings.Join(lines, "\n")
}

var ordinals = [...]string{"", "First", "Second", "Third", "Fourth", "Fifth", "Sixth", "Seventh"}

// theme is "Second Haftarah of Admonition" or "Third and Fifth Haftarah of
// Consolation", or "".
func theme(t leyning.HaftarahTheme) string {
	if t.Admonition != 0 {
		return ordinals[t.Admonition] + " Haftarah of Admonition"
	}
	if len(t.Consolation) == 0 {
		return ""
	}
	names := make([]string, len(t.Consolation))
	for i, n := range t.Consolation {
		names[i] = ordinals[n]
	}
	return strings.Join(names, " and ") + " Haftarah of Consolation"
}
