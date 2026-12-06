package hebcalapi

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
)

// LegacyJSYears is how many years a cfg=e or cfg=e2 script covers.
const LegacyJSYears = 2

// legacyEvent is one line of a legacy script: the day as YYYYMMDD, the full
// title and the event's page, "" for none.
type legacyEvent struct {
	day   int
	title string
	link  string
}

// LegacyJS renders the calendar as one of the two old embeddable scripts:
// cfg=e calls DefineEvent() once per event, cfg=e2 defines HEBCAL.eraw2 and
// HEBCAL.jec2events. Links are the events' pages untracked (a Hebrew date has none), and in e2
// hebcal.com's pages are written as paths.
func LegacyJS(r *Request, cfg string, events []event.CalEvent, learning []readings.Item, now time.Time) []byte {
	lines := download.MergeLearning(events, learning,
		func(ev event.CalEvent) legacyEvent {
			link := ""
			if !r.noLinks && !ev.Flags().Has(event.HebrewDate) {
				link = ev.URL()
			}
			return legacyEvent{ymd(ev.Date()), r.fullTitle(ev), link}
		},
		func(it *readings.Item, hd hdate.HDate) (legacyEvent, bool) {
			return legacyEvent{ymd(hd), it.Title, download.CanonicalLearningURL(it.Link)}, true
		})
	var b bytes.Buffer
	b.WriteString("/*! " + jsutil.ISOString(now) + " */\n")
	if cfg == "e" {
		for i, l := range lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("DefineEvent(" + strconv.Itoa(l.day) + "," + jsString(l.title) + "," + jsString(l.link) + `,"",0,0);`)
		}
		return b.Bytes()
	}
	b.WriteString("if(typeof HEBCAL==\"undefined\"||!HEBCAL){var HEBCAL={};}\nHEBCAL.eraw2=[\n")
	for i, l := range lines {
		if i > 0 {
			b.WriteString(",\n")
		}
		obj := jsutil.OrderedObj{{Key: "d", Val: l.day}, {Key: "s", Val: l.title}}
		if l.link != "" {
			obj = append(obj, jsutil.KV{Key: "u", Val: shortenURL(l.link)})
		}
		b.Write(jsutil.Marshal(obj))
	}
	b.WriteString(`];
HEBCAL.jec2events=HEBCAL.eraw2.map(function(e){
var f={eventDate:''+e.d,eventDescription:e.s};
if(e.u){f.eventLink=e.u[0]=="/"?"https://www.hebcal.com"+e.u:e.u}
return f;
});
`)
	return b.Bytes()
}

// fullTitle is an event's full title. A timed event's carries its time
// ("Candle lighting: 4:22pm"), except Chanukah's candles.
func (r *Request) fullTitle(ev event.CalEvent) string {
	kind, _ := hebcal.TimedKindOf(ev)
	return download.RenderSubject(ev, r.Locale, kind == hebcal.ChanukahCandles)
}

// ymd is a day as the number YYYYMMDD.
func ymd(hd hdate.HDate) int {
	y, m, d := hd.ProlepticGreg()
	return y*10000 + int(m)*100 + d
}

// shortenURL writes a page of www.hebcal.com as its path, without tracking.
func shortenURL(link string) string {
	const prefix = "https://www.hebcal.com/"
	if !strings.HasPrefix(link, prefix) {
		return link
	}
	link = link[len(prefix)-1:]
	if i := strings.Index(link, "utm_source="); i != -1 {
		link = link[:i-1]
	}
	return link
}

// jsString is s as a JavaScript string literal.
func jsString(s string) string { return string(jsutil.Marshal(s)) }
