package converter

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/webconfig"
)

// chromeSource holds the parts every page of the website has (the head's
// stylesheets, the navbar, the footer); pageSource is the converter page.
var (
	//go:embed chrome.html.tmpl
	chromeSource string
	//go:embed page.html.tmpl
	pageSource string
)

var pageTemplate = template.Must(
	template.Must(template.New("converter").Parse(chromeSource)).Parse(pageSource))

// The Gregorian years for which the page links to the holiday calendar and
// the CSV download.
const (
	minLinkedYear = 1752
	maxLinkedYear = 2499
)

// The latest years that carry each of the two accuracy warnings: a general
// one for early years, and one about the Gregorian Reformation.
const (
	lastEarlyYear  = 1178
	lastJulianYear = 1752
)

// ParsePageQuery parses the query string of the HTML page. Unlike the API it
// has no strict mode and converts no date ranges.
func ParsePageQuery(q url.Values, today model.GregDate) (Props, error) {
	if !jsutil.QueryEmpty(q, "start") && !jsutil.QueryEmpty(q, "end") ||
		q.Has("h2g") && !jsutil.QueryEmpty(q, "ndays") {
		return Props{}, model.BadRequest("Date range conversion is only available with cfg=json")
	}
	q.Del("strict")
	return ParseQuery(q, today)
}

// dateLink is a link to the conversion of a Hebrew date.
type dateLink struct {
	Title, URL string
}

// pageItem is one holiday, Torah portion or Omer day in the results.
type pageItem struct {
	Emoji, Title string
	URL          string // "" for no link
	Where        string // "Israel", "the Diaspora", or "" for both
	Hebrew       bool
}

// option is one choice of a month menu.
type option struct {
	Value, Label string
	Selected     bool
}

// yearRow is one line of a future-years table.
type yearRow struct {
	ISODate, Date string
	Hebrew        dateLink
}

// page is the template's data.
type page struct {
	Nonce       string
	Assets      webconfig.SiteAssets
	CriticalCSS template.CSS
	Today       model.GregDate

	Title     string
	Message   string // the error, when the request was refused
	NoFollow  bool
	Canonical string
	Prev      *dateLink
	Next      *dateLink
	EarlyYear bool
	Year1752  bool

	// The conversion: From = To, with AfterSunset qualifying From.
	RTL         bool
	From, To    string
	AfterSunset string
	Hebrew      string // To or From in Hebrew letters, with nikud
	HebrewPlain string // and without
	Items       []pageItem
	LeapNote    string // "is a leap year", "" outside Adar

	DT         model.GregDate
	GregMonth  int // DT.Month, for the script
	HD         hdate.HDate
	MonthName  string
	GS, IL     bool
	GregMonths []option
	HebMonths  []option

	HolidaysURL string
	YahrzeitURL string
	CSVURL      string
	HebTitle    string // the Hebrew date without its year
	GregTitle   string // the Gregorian date without its year
	HebYears    []yearRow
	GregYears   []yearRow
}

// RenderPage builds the HTML page for a conversion. A non-nil refused is the
// error that made the request a bad one; the page shows it over p, which is
// then today's date, and offers no links to other dates. Every script on the
// page carries nonce.
func RenderPage(p Props, q url.Values, today model.GregDate, refused error, nonce string) ([]byte, error) {
	lg := q.Get("lg")
	if !model.LocaleSupported(lg) {
		lg = ""
	}
	locale := model.AliasLocale(lg)
	lang := model.DateLanguage(locale)
	names := model.NamesFor(lang)
	dt, hd := p.DT, p.HD
	il := q.Get("i") == "on"
	gregYear := formatYear(dt.Year)
	gregDate := fmt.Sprintf("%s, %d %s %s", weekdaysShort[lang][dt.Midnight(time.UTC).Weekday()], dt.Day,
		names.MonthsAfterDay[dt.Month-1], gregYear)
	hebDate := event.NewHebrewDateEvent(hd).Render(locale)

	v := page{
		Nonce:       nonce,
		Assets:      webconfig.Assets,
		CriticalCSS: template.CSS(webconfig.CriticalConverterCSS),
		Today:       today,
		NoFollow:    dt.Year <= lastJulianYear || dt.Year > today.Year+100,
		RTL:         lang == "he",
		Hebrew:      model.GematriyaDate(hd),
		HebrewPlain: plainHebrewDate(hd),
		DT:          dt,
		GregMonth:   int(dt.Month),
		HD:          hd,
		MonthName:   model.HDMonthNameEn(hd),
		GS:          p.GS,
		IL:          il,
		GregMonths:  gregMonthOptions(dt),
		HebMonths:   hebMonthOptions(hd),
		HebTitle:    hebrewDayMonth(hd, lang),
	}
	sunset := ""
	if p.GS {
		sunset = " after sunset"
		v.AfterSunset = model.Gettext("after sunset", lang)
	}
	v.Title = fmt.Sprintf("Hebrew Date Converter - %s %d, %s%s / %s",
		names.Months[dt.Month-1], dt.Day, gregYear, sunset, hebDate)
	if p.H2G {
		v.From, v.To = hebDate, gregDate
		v.Canonical = converterURL(hd, il)
	} else {
		v.From, v.To = gregDate, hebDate
		v.Canonical = gregorianURL(dt, p.GS, il)
	}
	v.Items = pageItems(hd, lg, lang)
	if strings.HasPrefix(v.MonthName, "Adar") {
		verb, not := "is", ""
		if hd.Year() < today.HDate().Year() {
			verb = "was"
		}
		if !hd.IsLeapYear() {
			not = "not "
		}
		v.LeapNote = verb + " " + not + "a leap year"
	}
	linked := dt.Year >= minLinkedYear && dt.Year <= maxLinkedYear
	if linked {
		v.HolidaysURL = fmt.Sprintf("/holidays/%d-%d", hd.Year()-3761, hd.Year()-3760)
		if il {
			v.HolidaysURL += "?i=on"
		}
	}
	if refused != nil {
		v.Message = refused.Error()
	} else {
		v.EarlyYear = dt.Year <= lastEarlyYear
		v.Year1752 = !v.EarlyYear && dt.Year <= lastJulianYear
		// 1 Tishrei 1 has no day before it
		if hd.Year() != 1 || hd.Month() != hdate.Tishrei || hd.Day() != 1 {
			v.Prev = newDateLink(hd.Prev(), il)
		}
		v.Next = newDateLink(hd.Next(), il)
		if model.YearIsSupported(hd.Year(), true) {
			for _, h := range FutureYearsHeb(hd, 25) {
				v.HebYears = append(v.HebYears, newYearRow(h, model.GregDateOfHDate(h), lang, il))
			}
			for _, d := range futureYearsGreg(dt, 25) {
				v.GregYears = append(v.GregYears, newYearRow(d.HDate(), d, lang, il))
			}
			v.GregTitle = fmt.Sprintf("%d %s", dt.Day, names.MonthsAfterDay[dt.Month-1])
			if linked {
				v.CSVURL = strings.Replace(converterURL(hd, false), "/converter?", "/converter/csv?", 1)
			}
			if !everyYearHas(hd) {
				gs := "off"
				if p.GS {
					gs = "on"
				}
				v.YahrzeitURL = fmt.Sprintf("/yahrzeit?y1=%d&m1=%d&d1=%d&s1=%s",
					dt.Year, int(dt.Month), dt.Day, gs)
			}
		}
	}
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, &v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// converterURL is the page for a Hebrew date.
func converterURL(hd hdate.HDate, il bool) string {
	u := fmt.Sprintf("/converter?hd=%d&hm=%s&hy=%d", hd.Day(), monthArg(model.HDMonthNameEn(hd)), hd.Year())
	if il {
		u += "&i=on"
	}
	return u + "&h2g=1"
}

// gregorianURL is the page for a Gregorian date.
func gregorianURL(dt model.GregDate, gs, il bool) string {
	return "/converter?" + GregorianQuery(dt, gs, il)
}

// GregorianQuery is the query string that converts a Gregorian date.
func GregorianQuery(dt model.GregDate, gs, il bool) string {
	s := fmt.Sprintf("gd=%d&gm=%d&gy=%d", dt.Day, int(dt.Month), dt.Year)
	if gs {
		s += "&gs=on"
	}
	if il {
		s += "&i=on"
	}
	return s + "&g2h=1"
}

// monthArg is the spelling of a month name in a URL: "Shvat", "Adar1".
func monthArg(name string) string {
	switch name {
	case "Sh'vat":
		return "Shvat"
	case "Adar I":
		return "Adar1"
	case "Adar II":
		return "Adar2"
	}
	return name
}

func newDateLink(hd hdate.HDate, il bool) *dateLink {
	return &dateLink{
		Title: fmt.Sprintf("%d %s", hd.Day(), model.HDMonthNameEn(hd)),
		URL:   converterURL(hd, il),
	}
}

func newYearRow(hd hdate.HDate, dt model.GregDate, lang string, il bool) yearRow {
	months, ok := monthsShortAfterDay[lang]
	if !ok {
		months = model.NamesFor(lang).MonthsShort
	}
	return yearRow{
		ISODate: dt.String(),
		Date: fmt.Sprintf("%s, %d %s %s", weekdaysShort[lang][hd.Weekday()], dt.Day,
			months[dt.Month-1], formatYear(dt.Year)),
		Hebrew: dateLink{jsutil.SmartApostrophe(model.HDateString(hd)), converterURL(hd, il)},
	}
}

// formatYear writes a Gregorian year in at least four digits, "0070", and one
// before year 1 as "0101 B.C.E.".
func formatYear(year int) string {
	if year > 0 {
		return fmt.Sprintf("%04d", year)
	}
	return fmt.Sprintf("%04d B.C.E.", 1-year)
}

// plainHebrewDate is the date in Hebrew letters without nikud, "כ׳ תמוז תשפ״ו".
func plainHebrewDate(hd hdate.HDate) string {
	parts := model.MakeHeDateParts(hd)
	return parts.D + " " + parts.M + " " + parts.Y
}

// hebrewDayMonth renders a date without its year, "13th of Tevet". The event's
// brief form does that for every date but 1 Tishrei.
func hebrewDayMonth(hd hdate.HDate, locale string) string {
	s := event.NewHebrewDateEvent(hd).RenderBrief(locale)
	if hd.Month() == hdate.Tishrei && hd.Day() == 1 {
		s = strings.TrimSuffix(s, ", "+strconv.Itoa(hd.Year()))
		s = strings.TrimSuffix(s, " "+model.MakeHeDateParts(hd).Y)
	}
	return s
}

// pageItems lists the date's events, those observed everywhere first. Molad
// and Shabbat Mevarchim announcements, which the API reports, are left out.
func pageItems(hd hdate.HDate, lg, lang string) []pageItem {
	var items []pageItem
	add := func(evs []calEv, where string) {
		for _, ev := range evs {
			if _, ok := ev.(genericEv); ok {
				continue
			}
			it := pageItem{Emoji: ev.Emoji(), Title: renderEvent(ev, lg), Where: where, Hebrew: lang == "he"}
			if model.YearIsSupported(hd.Year(), true) {
				it.URL = ev.URL()
			}
			items = append(items, it)
		}
	}
	both, diasporaOnly, israelOnly := splitEvents(hd)
	add(both, "")
	add(diasporaOnly, "the Diaspora")
	add(israelOnly, "Israel")
	return items
}

func gregMonthOptions(dt model.GregDate) []option {
	out := make([]option, 12)
	for i, abbrev := range model.NamesFor("en").MonthsShort {
		out[i] = option{strconv.Itoa(i + 1), fmt.Sprintf("%02d-%s", i+1, abbrev), int(dt.Month) == i+1}
	}
	return out
}

// hebMonthOptions lists the months from Nisan, with both an Adar and an Adar I
// so that either kind of year can be entered.
func hebMonthOptions(hd hdate.HDate) []option {
	var out []option
	for _, name := range [...]string{"Nisan", "Iyyar", "Sivan", "Tamuz", "Av", "Elul", "Tishrei",
		"Cheshvan", "Kislev", "Tevet", "Sh'vat", "Adar", "Adar I", "Adar II"} {
		out = append(out, option{monthArg(name), name, name == model.HDMonthNameEn(hd)})
	}
	return out
}

// everyYearHas reports whether the date's month and day occur in every Hebrew
// year; 30 Cheshvan, 30 Kislev and 30 Adar I do not.
func everyYearHas(hd hdate.HDate) bool {
	if hd.Day() != 30 {
		return true
	}
	switch hd.Month() {
	case hdate.Cheshvan, hdate.Kislev, hdate.Adar1:
		return false
	}
	return true
}

// futureYearsGreg returns the same Gregorian date from 5 years before to
// numYears after the original; 29 February is the 28th in a common year.
func futureYearsGreg(orig model.GregDate, numYears int) []model.GregDate {
	var out []model.GregDate
	for year := orig.Year - 5; year <= orig.Year+numYears; year++ {
		d := orig
		d.Year = year
		d.Day = min(orig.Day, model.DaysInGregMonth(year, orig.Month))
		out = append(out, d)
	}
	return out
}
