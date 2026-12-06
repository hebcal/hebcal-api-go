package hebcalapi

import (
	"strings"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
)

// fcMedium tags the links of a FullCalendar answer.
const fcMedium = "fc"

// TorahReading is the Torah reading text of an event, "" for none.
type TorahReading func(ev event.CalEvent) string

// FullCalendar renders the calendar as FullCalendar.io event objects, the
// fetched learning rows merged into their days. torah supplies a weekly
// portion's reading, its description.
func FullCalendar(r *Request, events []event.CalEvent, learning []readings.Item, torah TorahReading) []jsutil.OrderedObj {
	return download.MergeLearning(events, learning,
		func(ev event.CalEvent) jsutil.OrderedObj { return r.fcEvent(ev, torah) },
		func(it *readings.Item, hd hdate.HDate) (jsutil.OrderedObj, bool) { return fcLearning(it, hd), true })
}

// fcEvent is one event: its title, start (a date, or a time with its
// offset), the categories as CSS classes, the Hebrew title, the tracked page,
// a description and the emoji.
func (r *Request) fcEvent(ev event.CalEvent, torah TorahReading) jsutil.OrderedObj {
	flags := ev.Flags()
	cats := download.EventCategories(ev)
	classes := append([]string(nil), cats...)
	if len(cats) > 0 && cats[0] == "holiday" && flags.Has(event.Chag) {
		classes = append(classes, "yomtov")
	}
	if flags.Has(event.DailyLearning) {
		classes = append(classes, "learning")
	}
	timed, isTimed := ev.(event.Timed)
	start := model.IsoGreg(ev.Date())
	if isTimed {
		start = model.ISOWithOffset(timed.Time())
	}
	obj := jsutil.OrderedObj{
		{Key: "title", Val: download.RenderSubject(ev, r.Locale, download.ShouldRenderBrief(ev, flags, isTimed))},
		{Key: "start", Val: start},
		{Key: "allDay", Val: !isTimed},
		{Key: "className", Val: strings.Join(classes, " ")},
	}
	if he := download.StripEmoji(event.RenderBrief(ev, "he-x-NoNikud")); he != "" {
		obj = append(obj, jsutil.KV{Key: "hebrew", Val: he})
	}
	if link := r.link(ev, fcMedium); link != "" {
		obj = append(obj, jsutil.KV{Key: "url", Val: link})
	}
	if kind, _ := hebcal.TimedKindOf(ev); kind != hebcal.CandleLighting && kind != hebcal.Havdalah {
		if desc := r.fcDescription(ev, flags, torah); desc != "" {
			obj = append(obj, jsutil.KV{Key: "description", Val: desc})
		} else if linked := download.LinkedEvent(ev); linked != nil {
			obj = append(obj, jsutil.KV{Key: "description", Val: download.RenderSubject(linked, r.Locale, false)})
		}
	}
	if emoji := ev.Emoji(); emoji != "" {
		obj = append(obj, jsutil.KV{Key: "emoji", Val: emoji})
	}
	return obj
}

// fcDescription is a weekly portion's Torah reading, or else the event's own
// memo, or else its holiday description in English.
func (r *Request) fcDescription(ev event.CalEvent, flags event.Flags, torah TorahReading) string {
	if flags.Has(event.ParshaHashavua) && torah != nil {
		if s := torah(ev); s != "" {
			return s
		}
	}
	return r.memoIn(ev, flags, "en")
}

// fcLearning is a daily-learning row fetched from readings-svc.
func fcLearning(it *readings.Item, hd hdate.HDate) jsutil.OrderedObj {
	obj := jsutil.OrderedObj{
		{Key: "title", Val: it.Title},
		{Key: "start", Val: it.Date},
		{Key: "allDay", Val: true},
		{Key: "className", Val: it.Category + " learning"},
	}
	if it.Hebrew != "" {
		obj = append(obj, jsutil.KV{Key: "hebrew", Val: it.Hebrew})
	}
	if it.Link != "" {
		obj = append(obj, jsutil.KV{Key: "url", Val: learningLink(it, hd, fcMedium)})
	}
	if it.Memo != "" {
		obj = append(obj, jsutil.KV{Key: "description", Val: it.Memo})
	}
	return obj
}
