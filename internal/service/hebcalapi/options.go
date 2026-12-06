// Package hebcalapi implements the /hebcal JSON API (cfg=json): a calendar of
// holidays, candle-lighting times, Torah readings, daily learning and the
// rest, for a year, a month or a date range, as classic-API items.
package hebcalapi

import (
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/greg"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// Request is a /hebcal query resolved into calendar options and the settings
// that shape the response.
type Request struct {
	Opts hebcal.Options
	// Location is the resolved location, or nil for a calendar without one.
	Location *geodb.Location
	// Locale is the resolved locale name ("en", "he", "ashkenazi"); LG the
	// raw `lg`.
	Locale string
	LG     string
	// AppendHebrew is lg=ah / lg=sh.
	AppendHebrew bool
	// Clock is the h12 override, or ClockAuto.
	Clock event.ClockFormat
	// YomTovOnly and NoMinorHolidays are filters applied after generation.
	YomTovOnly      bool
	NoMinorHolidays bool
	// AddAltDates and AddAltDatesForEvents are d=on and D=on.
	AddAltDates          bool
	AddAltDatesForEvents bool
	// Fallback lists, by EventCategory, the daily-learning series readings-svc
	// supplies.
	Fallback []string
	// StartEnd reports a start/end date range rather than a year.
	StartEnd bool
	// Leyning is false for leyning=off or leyning=0.
	Leyning bool
	// HeDateParts is hdp=1.
	HeDateParts bool
	// Euro is euro=on: day before month in a CSV's dates.
	Euro bool
	// Query is the request's parameters as the options were read from them:
	// one value each, the form's defaults laid under a query without v=1.
	Query map[string]string

	yearNow       bool // no year in the URL, or year=now / month=now
	month         int  // 1-12, or 0
	hebMonth      bool // month is a Hebrew month, set as Start/End
	learningCount int  // daily-learning series selected
	learningAsked int  // daily-learning series the query names, before any is dropped
	qOffAll       bool // every holiday group switched off
	noLinks       bool // set by Generate: events outside the website's years
}

// formDefaults are the website form's defaults, applied to a query that
// lacks v=1.
var formDefaults = [][2]string{
	{"maj", "on"}, {"min", "on"}, {"nx", "on"}, {"mf", "on"}, {"ss", "on"},
	{"mod", "on"}, {"i", "off"}, {"yt", "G"}, {"lg", "s"}, {"b", "18"},
	{"M", "on"}, {"mm", "0"},
}

// negativeOpts are the holiday groups switched off by "off" or "0" (or by
// being absent).
var negativeOpts = []string{"maj", "min", "nx", "mod", "mf", "ss"}

// booleanOpts are the parameters read as "on" or "1".
var booleanOpts = []string{"d", "D", "o", "a", "c", "i", "s", "euro", "M",
	"ykk", "molad", "yto", "ue", "yzkr", "mvch", "bhb"}

// numberOpts are the parameters read as integers.
var numberOpts = []string{"m", "b", "ny"} // cleaned like the rest

// maskOpts are the parameters that add to the holiday mask, read as "on" or
// "1".
var maskOpts = []struct {
	key  string
	bits event.Flags
}{
	{"maj", event.YomTovEnds | event.MajorFast | event.LightCandles |
		event.LightCandlesTzeis | event.MinorHoliday | event.Erev |
		event.CholHamoed | event.ChanukahCandles},
	{"nx", event.RoshChodesh},
	{"mod", event.ModernHoliday},
	{"mf", event.MinorFast},
	{"ss", event.SpecialShabbat},
	{"o", event.OmerCount},
	{"s", event.ParshaHashavua},
	{"ykk", event.YomKippurKatan},
	{"molad", event.Molad},
	{"min", event.MinorHoliday},
	{"yzkr", event.Yizkor},
	{"mvch", event.ShabbatMevarchim},
	{"bhb", event.BeHaB},
}

var allGeoKeys = []string{"geonameid", "zip", "city", "latitude", "longitude",
	"elev", "tzid", "ladeg", "lamin", "lodeg", "lomin", "city-typeahead"}

// cleanKeys are the parameters whose values lose the characters <>&"'` before
// anything reads them.
var cleanKeys = func() map[string]bool {
	m := map[string]bool{"ulid": true, "cfg": true, "start": true, "end": true,
		"id": true, "v": true, "em": true, "mm": true}
	for _, list := range [][]string{allGeoKeys, booleanOpts, negativeOpts,
		numberOpts, download.LearningQueryParams()} {
		for _, k := range list {
			m[k] = true
		}
	}
	for _, kv := range formDefaults {
		m[kv[0]] = true
	}
	return m
}()

// query is the request's parameters, one value per key: the first, as the
// website's own lookups read them.
type query map[string]string

func (q query) empty(k string) bool { return q[k] == "" }

// isOn is "on" or "1".
func (q query) isOn(k string) bool { return q[k] == "on" || q[k] == "1" }

// off is absent, "off" or "0".
func (q query) off(k string) bool {
	v, ok := q[k]
	return !ok || v == "off" || v == "0"
}

func (q query) values() url.Values {
	v := url.Values{}
	for k, s := range q {
		v.Set(k, s)
	}
	return v
}

// newQuery applies the form defaults (unless v=1) and the character cleanup.
func newQuery(raw url.Values) query {
	in := query{}
	for k, v := range raw {
		if len(v) > 0 {
			in[k] = v[0]
		}
	}
	// Only the query string is read, never a cookie: a cfg=json answer is a
	// function of its URL.
	q := in
	if in["v"] != "1" {
		q = withDefaults(in)
	}
	for k, v := range q {
		q[k] = cleanValue(k, v)
	}
	return q
}

// cleanValue drops the characters <>&"'` from the value of a parameter the
// options read.
func cleanValue(k, v string) string {
	if !cleanKeys[k] {
		return v
	}
	return jsutil.CleanQueryValue(v)
}

// withDefaults lays the query over the website form's defaults, which a
// query without v=1 is read against.
func withDefaults(in query) query {
	q := query{}
	for _, kv := range formDefaults {
		q[kv[0]] = kv[1]
	}
	for k, v := range in {
		q[k] = v
	}
	return q
}

// Parse resolves a /hebcal query. now is the current time (New York), which
// picks the default year.
func Parse(raw url.Values, db *geodb.DB, now time.Time) (*Request, error) {
	ytOrig := raw.Get("yt")
	yearOrig, yearOrigSet := raw["year"]
	monthOrig := raw.Get("month")
	q := newQuery(raw)
	r := &Request{Query: q}
	if err := r.parseOptions(q, db, now); err != nil {
		return nil, err
	}
	o := &r.Opts
	// No year and no range: the year the website would show today.
	if !r.StartEnd && q.empty("year") {
		hy, gy, isHebrew := defaultYear(now)
		if ytOrig == "" {
			o.IsHebrewYear = isHebrew
			if isHebrew {
				o.Year = hy
			} else {
				o.Year = gy
			}
		} else if ytOrig == "H" {
			o.Year = hy
		} else {
			o.Year = now.Year()
			if now.Month() == time.December {
				o.Year++
			}
		}
		r.finishYear(q)
	}
	if !o.IsHebrewYear && o.Year > 9999 {
		return nil, model.BadRequest("Gregorian year cannot be greater than 9999: %d", o.Year)
	}
	if o.IsHebrewYear && o.Year > 13760 {
		return nil, model.BadRequest("Hebrew year cannot be greater than 13760: %d", o.Year)
	}
	if err := r.checkLearningBudget(); err != nil {
		return nil, err
	}
	_ = yearOrig
	r.yearNow = !yearOrigSet || (len(yearOrig) > 0 && yearOrig[0] == "now") || monthOrig == "now"
	return r, nil
}

// LongCache reports whether the answer may be cached for a week: a date
// range, or a year the URL names. A calendar for "this year" is cached
// briefly, since this year changes.
func (r *Request) LongCache() bool { return r.StartEnd || !r.yearNow }

// defaultYear is the year the website shows by default on date now: the
// Gregorian year for the first seven months (the next one from 10 December),
// and the Hebrew year in late summer and autumn, the next Hebrew year from 15
// Av. hy is that Hebrew year either way.
func defaultYear(now time.Time) (hy, gy int, isHebrew bool) {
	hd := model.HDateOf(now)
	today := hd.Abs()
	av15 := hdate.MustNew(hd.Year(), hdate.Av, 15).Abs()
	hy = hd.Year()
	if today > av15 {
		hy++
	}
	gm := int(now.Month())
	if hd.Month() != hdate.Tishrei &&
		(gm < 8 || (gm <= 9 && today <= av15) || (gm == 12 && now.Day() >= 10)) {
		gy = now.Year()
		if gm == 12 {
			gy++
		}
		return hy, gy, false
	}
	return hy, hy - 3761, true
}

// parseOptions is the query → calendar options conversion.
func (r *Request) parseOptions(q query, db *geodb.DB, now time.Time) error {
	o := &r.Opts
	o.NoJulian = true
	// very old nh=on: every negative option but Rosh Chodesh
	if q["nh"] == "on" {
		for _, k := range negativeOpts {
			if k != "nx" {
				q[k] = "on"
			}
		}
		delete(q, "nh")
	}
	// lowercase m=on is the old spelling of M=on
	if q["m"] == "on" {
		q["M"] = "on"
		delete(q, "m")
	}
	on := map[string]bool{}
	for _, k := range booleanOpts {
		v, ok := q[k]
		if q.isOn(k) {
			on[k] = true
		} else if ok && v != "" {
			if lv := strings.ToLower(v); lv != "off" && lv != "0" {
				delete(q, k)
			}
		}
	}
	learningOn := map[string]bool{}
	for _, k := range download.LearningQueryParams() {
		v, ok := q[k]
		if q.isOn(k) {
			learningOn[k] = true
		} else if ok && v != "" {
			if lv := strings.ToLower(v); lv != "off" && lv != "0" {
				delete(q, k)
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(q["yye"]), "s") {
		learningOn["yys"] = true
	}
	var mask event.Flags
	for _, m := range maskOpts {
		if q.isOn(m.key) {
			mask |= m.bits
		}
	}
	switch q["h12"] {
	case "":
		r.Clock = event.ClockAuto
	case "off", "0":
		r.Clock = event.Clock24
	default:
		r.Clock = event.Clock12
	}
	o.Clock = r.Clock
	noMajor := q.off("maj")
	r.NoMinorHolidays = q.off("min")
	o.NoRoshChodesh = q.off("nx")
	o.NoModern = q.off("mod")
	o.NoMinorFast = q.off("mf")
	o.NoSpecialShabbat = q.off("ss")
	r.qOffAll = noMajor && r.NoMinorHolidays && o.NoRoshChodesh && o.NoModern &&
		o.NoMinorFast && o.NoSpecialShabbat

	r.AddAltDates = on["d"]
	r.AddAltDatesForEvents = on["D"]
	o.Omer = on["o"]
	o.CandleLighting = on["c"]
	o.IL = on["i"]
	o.Sedrot = on["s"]
	o.YomKippurKatan = on["ykk"]
	o.Molad = on["molad"]
	r.YomTovOnly = on["yto"]
	r.Euro = on["euro"]
	o.UseElevation = on["ue"]
	o.Yizkor = on["yzkr"]
	o.ShabbatMevarchim = on["mvch"]
	o.BeHaB = on["bhb"]

	if mask.Has(event.RoshChodesh) && mask.Has(event.SpecialShabbat) && mask.Has(event.ParshaHashavua) {
		mask |= event.ShabbatMevarchim
	}

	if ny := q["ny"]; ny != "" {
		if n, ok := jsutil.ParseInt(ny); ok {
			o.NumYears = min(max(n, 1), 10)
		}
	}
	model.SetFastTimes(o, func(k string) string { return q[k] })

	// date range
	if !q.empty("start") {
		d, err := model.IsoDateStringToDate(q["start"])
		if err != nil {
			return err
		}
		o.Start = d.HDate()
	}
	if !q.empty("end") {
		d, err := model.IsoDateStringToDate(q["end"])
		if err != nil {
			return err
		}
		o.End = d.HDate()
	}
	hasStart, hasEnd := !q.empty("start"), !q.empty("end")
	if hasStart != hasEnd {
		return model.BadRequest("If one of 'start' or 'end' is specified, both are required")
	}
	if hasStart {
		r.StartEnd = true
		delete(q, "year")
		delete(q, "month")
		delete(q, "yt")
	}
	if !q.empty("yt") {
		o.IsHebrewYear = q["yt"] == "H"
	}
	if !q.empty("year") {
		if q["year"] == "now" || q["year"] == "x" {
			if o.IsHebrewYear {
				o.Year = model.HDateOf(now).Year()
			} else {
				o.Year = now.Year()
				if q["month"] == "now" {
					q["month"] = strconv.Itoa(int(now.Month()))
				}
			}
			q["year"] = strconv.Itoa(o.Year)
		} else {
			y, ok := jsutil.ParseInt(q["year"])
			switch {
			case !ok:
				return model.BadRequest("Sorry, invalid year %s", q["year"])
			case o.IsHebrewYear && y < 1:
				return model.BadRequest("Sorry, Hebrew year must be 1 or later")
			case !o.IsHebrewYear && y < -3759:
				return model.BadRequest("Sorry, Gregorian year must be -3759 or later")
			}
			o.Year = y
		}
	}
	schedules, fallback := download.LearningFromQuery(func(p string) bool { return learningOn[p] })
	r.learningAsked = len(schedules) + len(fallback)
	// Daily learning is computed by walking from each cycle's start, so it is
	// dropped for a year far from today rather than computed at great cost.
	if o.Year != 0 && !model.YearIsSupported(o.Year, o.IsHebrewYear) {
		schedules, fallback = nil, nil
	}
	o.DailyLearning = schedules
	r.Fallback = fallback
	r.learningCount = len(schedules) + len(fallback)
	if !q.empty("month") {
		if m, ok := jsutil.ParseInt(q["month"]); ok && m >= 1 && m <= 12 {
			r.month = m
		} else {
			delete(q, "month")
		}
	}

	// locale
	if on["a"] && q.empty("lg") {
		q["lg"] = "a"
		delete(q, "a")
	}
	r.LG = q["lg"]
	if !model.LocaleSupported(r.LG) {
		return model.BadRequest("Locale '%s' not found", r.LG)
	}
	r.Locale = model.AliasLocale(r.LG)
	r.AppendHebrew = r.LG == "ah" || r.LG == "sh"

	// location
	if db == nil {
		return model.Unavailable("Location database is not available")
	}
	loc, err := location.FromQuery(db, q.values())
	if err != nil {
		return err
	}
	if loc != nil {
		r.Location = loc
		zl := loc.ZmanimLocation()
		if !o.UseElevation {
			zl.Elevation = 0
		}
		o.Location = &zl
		o.CandleLighting = true
		if loc.IsIsrael() {
			o.IL = true
		}
		model.SetCandleHavdalah(o, func(k string) string { return q[k] },
			location.DefaultCandleMinsFor(loc), loc.IsIsrael())
		// Candle-lighting is off for years before the zmanim tables begin.
		if o.Year != 0 && ((o.IsHebrewYear && o.Year < 5661) || o.Year < 1900) {
			o.CandleLighting = false
		}
		// A calendar with candle-lighting, Rosh Chodesh and Havdalah also
		// shows Kiddush Levana (the Maharil's reckoning).
		if o.CandleLighting && mask.Has(event.RoshChodesh) && !o.SuppressHavdalah {
			mask |= event.KiddushLevana
			o.KiddushLevanaMaharil = true
		}
	} else {
		o.CandleLighting = false
	}
	// mm (Hebrew-month pages) lays out a printed calendar; a list of events
	// has no months to count, so it is ignored and d/D always mean Hebrew
	// dates.
	o.AddHebrewDates = r.AddAltDates
	o.AddHebrewDatesForEvents = r.AddAltDatesForEvents
	if mask == 0 {
		// A mask of zero means "unset" to hebcal-go; a query that selects no
		// holiday group selects none.
		mask = event.User
	}
	o.Mask = mask
	r.Leyning = !(q["leyning"] == "off" || q["leyning"] == "0")
	r.HeDateParts = q["hdp"] == "1"
	if r.StartEnd {
		r.clampRange()
	} else if q.empty("year") {
		// filled in by Parse once the default year is known
	} else {
		r.finishYear(q)
	}
	return nil
}

// finishYear applies the month and the numYears cap once the year is known.
func (r *Request) finishYear(q query) {
	o := &r.Opts
	if r.month != 0 {
		if o.IsHebrewYear {
			// A Hebrew month (Nisan is 1) runs from its 1st through the 1st
			// of the month after.
			start := hdate.MustNew(o.Year, hdate.HMonth(r.month), 1)
			o.Start = start
			o.End = hdate.MustFromRD(start.Abs() + greg.RD(start.DaysInMonth()))
			r.hebMonth = true
		} else {
			o.Month = time.Month(r.month)
		}
	}
	if o.NumYears != 0 {
		maxYears := int(math.Max(1, math.Floor(r.maxRangeYears())))
		if o.NumYears > maxYears {
			o.NumYears = maxYears
		}
	}
}

// maxLearningSeries is the most daily-learning series a request for a whole
// year may name; each adds an event to every day of the calendar.
const maxLearningSeries = 8

// learningBudget is the most daily-learning events (series × days) one
// request may ask for: maxLearningSeries for the longest Hebrew year.
const learningBudget = maxLearningSeries * 385

// checkLearningBudget rejects a request whose daily-learning series times
// the days of its range exceed learningBudget. It counts the series the query
// names and the range it asks for, so the answer depends only on the URL:
// a single day may name every series, a year at most maxLearningSeries.
func (r *Request) checkLearningBudget() error {
	if r.learningAsked <= maxLearningSeries {
		return nil
	}
	days := r.rangeDays()
	if r.learningAsked*days <= learningBudget {
		return nil
	}
	return model.BadRequest("Too many daily learning series for this date range: %d series × %d days exceeds %d; ask for fewer series or a shorter range",
		r.learningAsked, days, learningBudget)
}

// rangeDays is the number of days the calendar covers.
func (r *Request) rangeDays() int {
	o := &r.Opts
	switch {
	case r.StartEnd || r.hebMonth:
		return max(1, int(o.End.Abs()-o.Start.Abs())+1)
	case o.Month != 0:
		return time.Date(o.Year, o.Month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	}
	days := 0
	for y := o.Year; y < o.Year+max(1, o.NumYears); y++ {
		if o.IsHebrewYear {
			days += hdate.DaysInYear(y)
		} else {
			days += time.Date(y, time.December, 31, 0, 0, 0, 0, time.UTC).YearDay()
		}
	}
	return days
}

// Range limits: a start/end request is narrowed so that it produces about
// maxRangeEvents events at most, whatever it asks for.
const (
	maxRangeEvents     = 3600
	maxRangeYears      = 10
	minRangeDays       = 365
	maxRangeEventsHard = 5400
)

// estimateEventsPerYear is a rough count of the events one year of this
// calendar holds.
func (r *Request) estimateEventsPerYear() float64 {
	o := &r.Opts
	noHolidays := r.qOffAll
	n := 90
	if noHolidays {
		n = 0
	}
	if o.CandleLighting {
		n += 130
	}
	if o.Sedrot {
		n += 50
	}
	if o.Omer {
		n += 49
	}
	if o.Molad {
		n += 12
	}
	if o.YomKippurKatan {
		n += 10
	}
	if o.Yizkor {
		n += 10
	}
	if r.AddAltDates {
		n += 365
	} else if r.AddAltDatesForEvents {
		n += 190
	}
	n += 365 * r.learningCount
	if n < 1 {
		n = 1
	}
	return float64(n)
}

func (r *Request) maxRangeYears() float64 {
	return math.Min(maxRangeYears, maxRangeEvents/r.estimateEventsPerYear())
}

// clampRange narrows the end of a start/end request.
func (r *Request) clampRange() {
	o := &r.Opts
	days := math.Max(minRangeDays, math.Floor(r.maxRangeYears()*365.25))
	maxEnd := o.Start.Abs() + greg.RD(days)
	if o.End.Abs() > maxEnd {
		o.End = hdate.MustFromRD(maxEnd)
	}
}
