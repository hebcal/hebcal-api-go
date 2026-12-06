package rssfeed

import (
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/dailylearning"
	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"
	_ "github.com/hebcal/learning/dafyomi"    // registers dafYomi
	_ "github.com/hebcal/learning/mishnayomi" // registers mishnaYomi

	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/ical"
	"github.com/hebcal/hebcal-api-go/pkg/rss"
)

// Site is the website the feeds are served from.
const Site = "https://www.hebcal.com"

// dayMonthYear formats a day as "8 December 2026" in locale's month names.
func dayMonthYear(d model.GregDate, locale string) string {
	return strconv.Itoa(d.Day) + " " + model.NamesFor(locale).MonthsAfterDay[d.Month-1] + " " + strconv.Itoa(d.Year)
}

// SedrotEvents are the events of a week that can have a Torah reading: the
// weekly portion and the holidays, on either schedule.
func SedrotEvents(start, end model.GregDate, il bool) ([]event.CalEvent, error) {
	return hebcal.HebrewCalendar(&hebcal.Options{
		Start:    start.HDate(),
		End:      end.HDate(),
		IL:       il,
		Sedrot:   true,
		NoJulian: true,
	})
}

// Sedrot is the weekly Torah reading feed (/sedrot/index-<lang>.xml,
// /sedrot/israel-<lang>.xml): one item for each of the week's events that has
// a reading, titled with its date, its description the portion's summary (or
// the holiday's description) and the reading, as HTML paragraphs.
func Sedrot(events []event.CalEvent, memos ical.TorahMemos, il bool, lang, selfURL string, build time.Time) *rss.Channel {
	suffix := " (Diaspora)"
	source := "sedrot-diaspora"
	page := Site + "/sedrot/"
	if il {
		suffix = " (Israel)"
		source = "sedrot-israel"
		page += "?i=on"
	}
	title := "Hebcal Parashat ha-Shavua" + suffix
	if il && lang == "he" {
		title = "פרשת השבוע בישראל"
	}
	f := &Feed{IL: il, MainURL: page, Source: source, EventPubDate: true, BuildDate: build}
	var items []rss.Item
	for _, ev := range events {
		reading := memos.For(ev)
		if reading == "" {
			continue
		}
		d := model.GregDateOfHDate(ev.Date())
		name := ev.Render(lang) + " - " + dayMonthYear(d, lang)
		e := entry{
			title: name,
			desc:  download.UntranslatedDesc(ev),
			url:   ev.URL(),
			hd:    ev.Date(),
			when:  time.Date(d.Year, d.Month, d.Day, 12, 0, 0, 0, time.UTC),
			memo:  sedrotMemo(ev, reading, lang),
		}
		if cats := download.EventCategories(ev); len(cats) > 0 {
			e.category = cats[0]
		}
		items = append(items, f.item(e))
	}
	return f.Channel(title, "Torah reading of the week from Hebcal.com"+suffix, selfURL, lang, items)
}

// sedrotMemo is a reading item's HTML: the portion's prose summary (one
// paragraph per portion when doubled) or the holiday's description, then the
// reading, one paragraph per line.
func sedrotMemo(ev event.CalEvent, reading, lang string) string {
	paras := func(s string) string {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			lines[i] = "<p>" + strings.TrimSpace(l) + "</p>"
		}
		return strings.Join(lines, "\n")
	}
	if !ev.Flags().Has(event.ParshaHashavua) {
		return "<p>" + HolidayDescription(ev, lang) + "</p>\n" + paras(reading)
	}
	if summary := download.ParshaSummary(ev, lang); summary != "" {
		return paras(summary) + "\n" + paras(reading)
	}
	return paras(reading)
}

// hdateMonthArg spells a month the way the converter's hm parameter does.
var hdateMonthArg = map[string]string{"Sh'vat": "Shvat", "Adar I": "Adar1", "Adar II": "Adar2"}

// HebrewDate is today's Hebrew date feed (/etc/hdate-<lang>.xml): one item,
// the date in lang (in Hebrew letters for "he"), linking to the converter.
func HebrewDate(hd hdate.HDate, lang, selfURL string, build time.Time) *rss.Channel {
	title := event.NewHebrewDateEvent(hd).Render(model.AliasLocale(lang))
	if lang == "he" {
		title = model.GematriyaDate(hd)
	}
	hm := model.FixMonthSpelling(hd.MonthName("en"))
	if s, ok := hdateMonthArg[hm]; ok {
		hm = s
	}
	link := Site + "/converter?hd=" + strconv.Itoa(hd.Day()) + "&hm=" + hm +
		"&hy=" + strconv.Itoa(hd.Year()) + "&h2g=1&utm_medium=rss&utm_source=rss-hdate-" + lang
	return &rss.Channel{
		Title:         "Hebrew Date",
		Link:          Site + "/converter",
		SelfURL:       selfURL,
		Description:   "Today’s Hebrew Date from Hebcal.com",
		Language:      lang,
		Copyright:     Copyright(build),
		LastBuildDate: build,
		Items: []rss.Item{{
			Title:       title,
			Link:        link,
			Description: title,
			PubDate:     build,
		}},
	}
}

// Learning is a daily-learning feed (/etc/dafyomi-<lang>.xml,
// /etc/myomi-<lang>.xml): one item, the day's Daf Yomi or Mishna Yomi,
// linking to its text. ok is false on a day the series has no reading.
func Learning(dafYomi bool, d model.GregDate, lang, selfURL string, build time.Time) (ch *rss.Channel, ok bool) {
	name, title, home, what := "mishnaYomi", "Mishna Yomi", "https://www.sefaria.org/texts/Mishnah", "Mishna"
	if dafYomi {
		name, title, home, what = "dafYomi", "Daf Yomi", "https://www.sefaria.org/daf-yomi", "Talmud"
	}
	ev := dailylearning.Lookup(name, d.HDate(), false)
	if ev == nil {
		return nil, false
	}
	names := model.NamesFor(lang)
	weekday := names.Weekdays[model.GregorianOf(d.HDate()).Weekday()]
	return &rss.Channel{
		Title:         model.Gettext(title, lang) + " - Hebcal",
		Link:          download.EventLinkFrom(home, 0, "", "", Medium, false),
		SelfURL:       selfURL,
		Description:   "Daily regimen of learning the " + what,
		Language:      lang,
		Copyright:     Copyright(build),
		LastBuildDate: build,
		Items: []rss.Item{{
			Title:       event.RenderBrief(ev, lang),
			Link:        download.EventLinkFrom(ev.URL(), 0, "", "", Medium, false),
			GUID:        selfURL + "?dt=" + d.String(),
			Description: weekday + ", " + dayMonthYear(d, lang),
			PubDate:     build,
		}},
	}, true
}
