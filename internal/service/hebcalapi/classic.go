package hebcalapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/hebcal/hdate"
	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hebcal"
	"github.com/hebcal/hebcal-go/omer"
	"golang.org/x/text/unicode/norm"

	"github.com/hebcal/hebcal-api-go/internal/config"
	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	"github.com/hebcal/hebcal-api-go/internal/service/shabbat"
)

// Response builds the classic-API object: the header (title, date, version,
// location, range) and one item per event, the fetched learning rows merged
// into their days. leyning is nil when readings were not asked for.
func Response(r *Request, events []event.CalEvent, learning []readings.Item,
	leyning map[string][]readings.Item, now time.Time) jsutil.OrderedObj {
	items := download.MergeLearning(events, learning,
		func(ev event.CalEvent) item { return newItem(r, ev, leyning) },
		func(it *readings.Item, hd hdate.HDate) (item, bool) { return r.learningItem(it, hd), true })

	body := jsutil.OrderedObj{
		{Key: "title", Val: r.itemsTitle(items)},
		{Key: "date", Val: jsutil.ISOString(now)},
		{Key: "version", Val: config.APIVersion},
	}
	if r.Location != nil {
		body = append(body, jsutil.KV{Key: "location", Val: location.ToPlainObj(r.Location, true)})
	} else {
		body = append(body, jsutil.KV{Key: "location", Val: jsutil.OrderedObj{{Key: "geo", Val: "none"}}})
	}
	if n := len(items); n > 0 {
		body = append(body, jsutil.KV{Key: "range", Val: jsutil.OrderedObj{
			{Key: "start", Val: model.IsoGreg(items[0].hd)},
			{Key: "end", Val: model.IsoGreg(items[n-1].hd)},
		}})
	}
	objs := make([]jsutil.OrderedObj, len(items))
	for i := range items {
		objs[i] = items[i].obj
	}
	body = append(body, jsutil.KV{Key: "items", Val: objs})
	return body
}

// item is one rendered event and its date, which the header's title and
// range read.
type item struct {
	hd  hdate.HDate
	obj jsutil.OrderedObj
}

// itemsTitle is the title of a calendar of items.
func (r *Request) itemsTitle(items []item) string {
	if len(items) == 0 {
		return r.titleFor(0, hdate.HDate{}, hdate.HDate{})
	}
	return r.titleFor(len(items), items[0].hd, items[len(items)-1].hd)
}

// titleFor is "Hebcal <place>" followed by the calendar's span: a multi-year
// span, a Hebrew year, or else the Gregorian years, month and year, or year
// covered by n items from first to last.
func (r *Request) titleFor(n int, first, last hdate.HDate) string {
	o := &r.Opts
	title := "Hebcal"
	switch {
	case r.Location != nil:
		title += " " + r.Location.ShortName()
	case o.IL:
		title += " Israel"
	default:
		title += " Diaspora"
	}
	year := o.Year
	if r.StartEnd {
		year = 0
	}
	month := r.month != 0
	switch {
	case year != 0 && o.NumYears > 1 && !month:
		return fmt.Sprintf("%s %d-%d", title, year, year+o.NumYears-1)
	case year != 0 && (o.IsHebrewYear || n == 0):
		return fmt.Sprintf("%s %d", title, year)
	case n > 0:
		sy, sm, _ := first.ProlepticGreg()
		ey, em, _ := last.ProlepticGreg()
		switch {
		case sy != ey:
			return fmt.Sprintf("%s %d-%d", title, sy, ey)
		case sm == em:
			return fmt.Sprintf("%s %s %d", title, sm, sy)
		default:
			return fmt.Sprintf("%s %d", title, sy)
		}
	}
	return title
}

// newItem serializes one event as a classic-API item, keys in the classic
// API's order.
func newItem(r *Request, ev event.CalEvent, leyning map[string][]readings.Item) item {
	flags := ev.Flags()
	hd := ev.Date()
	desc := download.UntranslatedDesc(ev)
	cats := download.EventCategories(ev)
	timed, isTimed := ev.(event.Timed)
	kind, _ := hebcal.TimedKindOf(ev)
	candles := kind == hebcal.CandleLighting || kind == hebcal.Havdalah
	isMolad := flags.Has(event.Molad)

	title := download.RenderSubject(ev, r.Locale, download.ShouldRenderBrief(ev, flags, isTimed))
	if isMolad {
		// the announcement and the Shabbat Mevarchim memo are one string
		title = r.moladMemo(hd)
	}
	obj := jsutil.OrderedObj{}
	if isTimed {
		// hebcal-go has rounded the time as the calendar shows it (Kiddush
		// Levana keeps its seconds).
		t := timed.Time()
		if candles {
			title += ": " + event.ReformatTimeStr(t.Format("15:04"), "pm", r.countryCode(), r.Clock)
		}
		obj = append(obj, jsutil.KV{Key: "title", Val: title},
			jsutil.KV{Key: "date", Val: isoWithOffset(t)})
	} else {
		obj = append(obj, jsutil.KV{Key: "title", Val: title},
			jsutil.KV{Key: "date", Val: model.IsoGreg(hd)},
			jsutil.KV{Key: "hdate", Val: model.HDateString(hd)})
	}
	if len(cats) > 0 {
		obj = append(obj, jsutil.KV{Key: "category", Val: cats[0]})
	}
	if len(cats) > 1 {
		obj = append(obj, jsutil.KV{Key: "subcat", Val: cats[1]})
	}
	if len(cats) > 0 && cats[0] == "holiday" && flags.Has(event.Chag) {
		obj = append(obj, jsutil.KV{Key: "yomtov", Val: true})
	}
	if title != desc {
		obj = append(obj, jsutil.KV{Key: "title_orig", Val: desc})
	}
	if !isMolad {
		if he := download.StripEmoji(event.RenderBrief(ev, "he-x-NoNikud")); he != "" {
			obj = append(obj, jsutil.KV{Key: "hebrew", Val: he})
		}
	}
	if !candles {
		// No timed event has a reading, not even Chanukah's candles.
		if ley := itemLeyning(hd, flags, desc, leyning); len(ley) != 0 && !isTimed {
			obj = append(obj, jsutil.KV{Key: "leyning", Val: ley})
		}
		if link := r.link(ev, "api"); link != "" {
			obj = append(obj, jsutil.KV{Key: "link", Val: link})
		}
	}
	if oe, ok := ev.(omer.OmerEvent); ok {
		obj = append(obj, jsutil.KV{Key: "omer", Val: omerObj(oe)})
	}
	if isMolad {
		obj = append(obj, jsutil.KV{Key: "molad", Val: shabbat.MoladObj(hd)})
	}
	if (r.HeDateParts && !isTimed) || flags.Has(event.HebrewDate) {
		obj = append(obj, jsutil.KV{Key: "heDateParts", Val: model.MakeHeDateParts(hd)})
	}
	if memo := r.memo(ev, flags); memo != "" {
		obj = append(obj, jsutil.KV{Key: "memo", Val: memo})
	} else if linked := download.LinkedEvent(ev); linked != nil {
		obj = append(obj, jsutil.KV{Key: "memo", Val: download.RenderSubject(linked, r.Locale, false)})
	}
	return item{hd, obj}
}

// countryCode is the location's country, which picks the 12- or 24-hour
// clock; with none, Israel for an Israel calendar.
func (r *Request) countryCode() string {
	if r.Location != nil && r.Location.CC != "" {
		return r.Location.CC
	}
	if r.Opts.IL {
		return "IL"
	}
	return ""
}

func (r *Request) moladMemo(hd hdate.HDate) string {
	return shabbat.MevarchimMoladMemo(hd, r.Locale, r.countryCode(), r.Opts.IL, r.Clock)
}

// memo is the event's own memo, or else its holiday description.
func (r *Request) memo(ev event.CalEvent, flags event.Flags) string {
	return r.memoIn(ev, flags, r.Locale)
}

// memoIn is memo with the holiday description in descLocale.
func (r *Request) memoIn(ev event.CalEvent, flags event.Flags, descLocale string) string {
	var s string
	if kind, _ := hebcal.TimedKindOf(ev); kind == hebcal.KiddushLevana {
		return "" // its memo, the four reckonings, is for the feeds
	}
	if flags.Has(event.ShabbatMevarchim) {
		s = r.moladMemo(ev.Date())
	} else {
		s = model.FixMonthSpelling(event.Memo(ev, r.Locale))
	}
	if s == "" {
		s = download.HolidayDescription(ev, flags, descLocale, false)
	}
	return norm.NFC.String(s)
}

// link is the event's page, shortened and tracked: us=js&um=<medium> on
// hebcal.com's pages, utm_source=hebcal.com&utm_medium=<medium> elsewhere.
// Events of years outside the website's range have no page, nor does a
// Hebrew date.
func (r *Request) link(ev event.CalEvent, medium string) string {
	// A Hebrew date links nowhere: hebcal-go's converter URL is not used.
	if r.noLinks || ev.Flags().Has(event.HebrewDate) {
		return ""
	}
	raw := ev.URL()
	if raw == "" {
		return ""
	}
	source := ""
	if u, err := url.Parse(raw); err == nil && u.Host == "www.hebcal.com" {
		source = "js"
	}
	return download.EventLinkFrom(raw, ev.Date().Year(), "", source, medium, r.Opts.IL)
}

// itemLeyning is the reading readings-svc reported for the event: the parsha
// for a weekly portion, otherwise the holiday with the same description.
func itemLeyning(hd hdate.HDate, flags event.Flags, desc string,
	leyning map[string][]readings.Item) json.RawMessage {
	if leyning == nil {
		return nil
	}
	onDate := leyning[model.IsoGreg(hd)]
	if len(onDate) == 0 {
		return nil
	}
	if flags.Has(event.ParshaHashavua) {
		return readings.FindParsha(onDate)
	}
	return readings.FindHoliday(onDate, desc)
}

// omerObj is an Omer day's count, sefira and the words said on it.
func omerObj(ev omer.OmerEvent) jsutil.OrderedObj {
	return jsutil.OrderedObj{
		{Key: "count", Val: jsutil.OrderedObj{
			{Key: "he", Val: ev.TodayIs("he")},
			{Key: "en", Val: ev.TodayIs("en")},
		}},
		{Key: "sefira", Val: jsutil.OrderedObj{
			{Key: "he", Val: ev.Sefira("he")},
			{Key: "translit", Val: ev.Sefira("translit")},
			{Key: "en", Val: ev.Sefira("en")},
		}},
		{Key: "anaBekoachWord", Val: ev.AnaBekoachWord()},
		{Key: "lamnatzeachWord", Val: ev.LamnatzeachWord()},
		{Key: "lamnatzeachLetter", Val: ev.LamnatzeachLetter()},
	}
}

// learningItem serializes a daily-learning row fetched from readings-svc,
// which arrives already in the classic API's terms.
func (r *Request) learningItem(it *readings.Item, hd hdate.HDate) item {
	obj := jsutil.OrderedObj{
		{Key: "title", Val: it.Title},
		{Key: "date", Val: it.Date},
		{Key: "hdate", Val: model.HDateString(hd)},
		{Key: "category", Val: it.Category},
	}
	if it.TitleOrig != "" {
		obj = append(obj, jsutil.KV{Key: "title_orig", Val: it.TitleOrig})
	}
	if it.Hebrew != "" {
		obj = append(obj, jsutil.KV{Key: "hebrew", Val: it.Hebrew})
	}
	if it.Link != "" {
		obj = append(obj, jsutil.KV{Key: "link", Val: learningLink(it, hd, "api")})
	}
	if r.HeDateParts {
		obj = append(obj, jsutil.KV{Key: "heDateParts", Val: model.MakeHeDateParts(hd)})
	}
	if it.Memo != "" {
		obj = append(obj, jsutil.KV{Key: "memo", Val: it.Memo})
	}
	return item{hd, obj}
}

// learningLink is a readings-svc row's page, tracked with medium.
func learningLink(it *readings.Item, hd hdate.HDate, medium string) string {
	return download.EventLinkFrom(download.CanonicalLearningURL(it.Link), hd.Year(), "", "", medium, false)
}

// isoWithOffset writes a time as "2026-11-20T15:46:00-05:00", with a zero
// offset written "-00:00", as the classic API has always written it.
func isoWithOffset(t time.Time) string {
	s := t.Format("2006-01-02T15:04:05-07:00")
	if _, off := t.Zone(); off == 0 {
		s = s[:len(s)-6] + "-00:00"
	}
	return s
}
