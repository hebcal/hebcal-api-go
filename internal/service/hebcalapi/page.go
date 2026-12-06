package hebcalapi

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
)

// pageBase is the website's calendar page.
const pageBase = "https://www.hebcal.com/hebcal?"

// PageURLs are the calendar page this request describes and the request's own
// URL (with its cfg), written as the website writes them: the parameters in
// the order the query gave them (after the form's defaults, without v=1), with
// what the options resolved -- the Havdalah setting, the location's geo and
// candle-lighting minutes, the Israel schedule, the default year -- added
// after, and every holiday group the query left out switched off explicitly.
// rawQuery is the request's query string.
//
// An RSS item without a page of its own links to the calendar page, and its
// guid is built from it, so the order is part of what a feed reader keys on.
func (r *Request) PageURLs(rawQuery string) (page, self string) {
	q := r.pageQuery(rawQuery)
	self = pageBase + q.encode()
	q.del("cfg")
	return pageBase + q.encode(), self
}

// orderedQuery is a query string's parameters, one value each, in order.
type orderedQuery struct {
	keys []string
	vals map[string]string
}

func (q *orderedQuery) get(k string) string { return q.vals[k] }

func (q *orderedQuery) has(k string) bool { _, ok := q.vals[k]; return ok }

func (q *orderedQuery) isOn(k string) bool { return q.vals[k] == "on" || q.vals[k] == "1" }

// set changes a parameter in place, or appends it.
func (q *orderedQuery) set(k, v string) {
	if !q.has(k) {
		q.keys = append(q.keys, k)
	}
	q.vals[k] = v
}

func (q *orderedQuery) del(k string) {
	if q.has(k) {
		delete(q.vals, k)
		q.keys = slices.DeleteFunc(q.keys, func(s string) bool { return s == k })
	}
}

// encode writes the parameters as URLSearchParams does (spaces as "+").
func (q *orderedQuery) encode() string {
	var b strings.Builder
	for i, k := range q.keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(q.vals[k]))
	}
	return b.String()
}

func (r *Request) pageQuery(rawQuery string) *orderedQuery {
	q := &orderedQuery{vals: map[string]string{}}
	raw := firstValues(rawQuery)
	if raw.get("v") != "1" {
		for _, kv := range formDefaults {
			q.set(kv[0], kv[1])
		}
	}
	for _, k := range raw.keys {
		q.set(k, cleanValue(k, raw.get(k)))
	}
	// The option parsing's own rewrites.
	if q.get("nh") == "on" {
		for _, k := range negativeOpts {
			if k != "nx" {
				q.set(k, "on")
			}
		}
		q.del("nh")
	}
	if q.get("m") == "on" {
		q.set("M", "on")
		q.del("m")
	}
	for _, k := range booleanOpts {
		if v := strings.ToLower(q.get(k)); v != "" && v != "on" && v != "1" && v != "off" && v != "0" {
			q.del(k)
		}
	}
	tzeit := q.get("M") == "on" || q.get("M") == "1"
	if q.get("td") != "" && q.get("m") != "" {
		if tzeit || q.get("M") == "" {
			q.del("m")
		} else {
			q.del("td")
			q.set("M", "off")
		}
	}
	if td := q.get("td"); td != "" {
		if deg, err := strconv.ParseFloat(strings.TrimSpace(td), 64); err == nil && deg != 0 {
			tzeit = false
			q.del("m")
			q.set("M", "on")
		} else {
			q.del("td")
		}
	}
	if tzeit {
		q.set("td", "8.5")
		q.del("m")
	}
	for _, k := range numberOpts {
		if v := q.get(k); v != "" {
			if _, ok := jsutil.ParseInt(v); !ok {
				q.del(k)
			}
		}
	}
	if r.StartEnd {
		q.del("year")
		q.del("month")
		q.del("yt")
	}
	if y := q.get("year"); y == "now" || y == "x" {
		q.set("year", strconv.Itoa(r.Opts.Year))
		if q.get("month") == "now" && r.month != 0 {
			q.set("month", strconv.Itoa(r.month))
		}
	}
	if m := q.get("month"); m != "" {
		if n, _ := jsutil.ParseInt(m); n < 1 || n > 12 {
			q.del("month")
		}
	}
	if q.isOn("a") && q.get("lg") == "" {
		q.set("lg", "a")
		q.del("a")
	}
	if loc := r.Location; loc != nil {
		// The location as it was found, written back.
		switch loc.Geo {
		case "zip":
			q.set("zip", loc.Zip)
			q.set("geo", "zip")
		case "pos":
			q.set("latitude", strconv.FormatFloat(loc.Latitude, 'f', -1, 64))
			q.set("longitude", strconv.FormatFloat(loc.Longitude, 'f', -1, 64))
			q.set("tzid", loc.TimeZoneID)
			q.set("geo", "pos")
		default:
			id := strconv.Itoa(loc.GeonameID)
			if q.get("geonameid") != "" {
				q.set("geonameid", id)
				q.set("geo", "geoname")
			} else {
				q.set("geo", "geoname")
				q.set("geonameid", id)
			}
		}
		if q.get("c") == "off" {
			q.set("c", "on")
		}
		// An Israeli city's own candle-lighting minutes replace the default.
		if loc.IsIsrael() {
			offset := location.DefaultCandleMinsFor(loc)
			if b := q.get("b"); b == "" || (offset != location.DefaultCandleMins && b == "18") {
				q.set("b", strconv.Itoa(offset))
			}
		}
	}
	if r.Opts.IL {
		q.set("i", "on")
	}
	if !r.StartEnd && q.get("year") == "" {
		if raw.get("yt") == "" {
			if r.Opts.IsHebrewYear {
				q.set("yt", "H")
			} else {
				q.set("yt", "G")
			}
		}
		q.set("year", strconv.Itoa(r.Opts.Year))
	}
	// The cleanup every page URL gets.
	for _, k := range download.GeoKeysToRemove(q.get("geo")) {
		q.del(k)
	}
	if q.get("M") == "on" || q.get("td") != "" || (q.get("M") == "off" && q.get("m") == "") {
		q.set("M", "on")
		q.del("m")
	}
	q.del(".s")
	q.del("vis")
	for _, k := range negativeOpts {
		if v := q.get(k); v == "" || v == "off" || v == "0" {
			q.set(k, "off")
		}
	}
	return q
}

// firstValues parses a query string keeping each key's first value, in the
// order the keys first appear.
func firstValues(rawQuery string) *orderedQuery {
	q := &orderedQuery{vals: map[string]string{}}
	for _, p := range strings.Split(rawQuery, "&") {
		if p == "" {
			continue
		}
		k, v, _ := strings.Cut(p, "=")
		k, err1 := url.QueryUnescape(k)
		v, err2 := url.QueryUnescape(v)
		if err1 != nil || err2 != nil || q.has(k) {
			continue
		}
		q.set(k, v)
	}
	return q
}

// Title names the calendar: "Hebcal <place>" and the span it covers.
func (r *Request) Title(events []event.CalEvent) string {
	if len(events) == 0 {
		return r.titleFor(0, hdate.HDate{}, hdate.HDate{})
	}
	return r.titleFor(len(events), events[0].Date(), events[len(events)-1].Date())
}
