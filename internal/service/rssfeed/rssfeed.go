// Package rssfeed builds the website's RSS feeds -- a calendar (/hebcal), a
// Shabbat week (/shabbat), the weekly Torah portion (/sedrot/), today's Hebrew
// date and today's Daf Yomi or Mishna Yomi (/etc/) -- as pkg/rss channels.
//
// An item's guid is what a feed reader recognises it by, so it never changes:
// the event's own page, or the feed's page with the day in dt=, followed by
// "#YYYYMMDD-<anchor of the untranslated description>". A page whose path
// already ends in the item's day ("/sedrot/vayeshev-20261205") is a guid on
// its own and takes no anchor.
package rssfeed

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"
	"golang.org/x/text/unicode/norm"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/ical"
	"github.com/hebcal/hebcal-api-go/internal/service/shabbat"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
	"github.com/hebcal/hebcal-api-go/pkg/rss"
)

// Medium is the utm_medium of every link in a feed.
const Medium = "rss"

// defaultSource is the utm_source of a link to hebcal.com when the feed does
// not name one.
const defaultSource = "shabbat1c"

// Feed holds what every item of one feed shares.
type Feed struct {
	// Locale renders the titles ("en", "he", "ashkenazi", …).
	Locale string
	// Location is the calendar's place, or nil. It gives candle-lighting
	// items their coordinates and the clock its 12- or 24-hour form.
	Location *geodb.Location
	// IL is the Israel schedule: links ask for it.
	IL bool
	// Clock is the h12 override, or event.ClockAuto.
	Clock event.ClockFormat
	// MainURL is the feed's page, without tracking. An event without a page
	// of its own links to it, with its day in dt=.
	MainURL string
	// Source is the utm_source of the links. Empty credits hebcal.com's
	// pages to "shabbat1c" and the external ones to hebcal.com.
	Source string
	// EventPubDate dates each item by its event (its time, or midnight GMT of
	// its day) rather than by BuildDate.
	EventPubDate bool
	// BuildDate is when the feed was made.
	BuildDate time.Time
	// TorahMemos holds the readings appended to a weekly portion.
	TorahMemos ical.TorahMemos
}

// Channel is the feed's header around items: title, its page (tracked), the
// feed's own URL, a description (the title when empty) and the language.
func (f *Feed) Channel(title, description, selfURL, language string, items []rss.Item) *rss.Channel {
	if description == "" {
		description = title
	}
	source := f.Source
	if source == "" {
		source = defaultSource
	}
	return &rss.Channel{
		Title:         title,
		Link:          download.EventLinkFrom(f.MainURL, 0, "", source, Medium, f.IL),
		SelfURL:       selfURL,
		Description:   description,
		Language:      language,
		Copyright:     Copyright(f.BuildDate),
		LastBuildDate: f.BuildDate,
		Items:         items,
	}
}

// Copyright is the feeds' copyright line for the year of t.
func Copyright(t time.Time) string {
	return "Copyright (c) " + strconv.Itoa(t.Year()) + " Michael J. Radwin. All rights reserved."
}

// Language is the RSS language of a feed in locale: its ISO code, or en-US
// for English and the transliterated locales.
func Language(locale string) string {
	if l := model.LocaleLanguage(locale); l != "en" {
		return l
	}
	return "en-US"
}

// entry is an item before it is written: what the event says, and when.
type entry struct {
	title    string
	desc     string // untranslated description, for the guid's anchor
	url      string // the event's page, or ""
	hd       hdate.HDate
	when     time.Time // an event time, or zero
	memo     string
	category string
}

// Items writes events as feed items, the fetched daily-learning rows merged
// into their days.
func (f *Feed) Items(events []event.CalEvent, learning []readings.Item) []rss.Item {
	return download.MergeLearning(events, learning,
		func(ev event.CalEvent) rss.Item { return f.item(f.eventEntry(ev)) },
		func(it *readings.Item, hd hdate.HDate) (rss.Item, bool) {
			return f.item(learningEntry(it, hd)), true
		})
}

// eventEntry reads an event. A candle-lighting or Havdalah title carries its
// time in the location's clock and no memo; anything else has the weekly
// portion's summary and reading, or its own memo, or its holiday description.
func (f *Feed) eventEntry(ev event.CalEvent) entry {
	flags := ev.Flags()
	e := entry{
		title: download.RenderSubject(ev, f.Locale, false),
		desc:  download.UntranslatedDesc(ev),
		url:   ev.URL(),
		hd:    ev.Date(),
	}
	if flags.Has(event.HebrewDate) {
		e.url = "" // the date converter is not an event's page
	}
	if cats := download.EventCategories(ev); len(cats) > 0 {
		e.category = cats[0]
	}
	if timed, ok := ev.(event.Timed); ok {
		e.when = timed.Time()
	}
	kind, _ := hebcal.TimedKindOf(ev)
	switch kind {
	case hebcal.ChanukahCandles:
		// the candles' time is the item's date, not part of its title
		e.title = download.RenderSubject(ev, f.Locale, true)
	case hebcal.KiddushLevana:
		return e // its memo, the four reckonings, is for the feeds
	}
	if kind == hebcal.CandleLighting || kind == hebcal.Havdalah {
		if before, _, ok := strings.Cut(e.title, ": "); ok {
			e.title = before + ": " + event.ReformatTimeStr(e.when.Format("15:04"), "pm", f.countryCode(), f.Clock)
		}
		return e
	}
	e.memo = f.memo(ev, flags)
	return e
}

// memo is a weekly portion's prose summary and Torah reading, or an event's
// own memo, or its holiday description (in English when the locale has none).
func (f *Feed) memo(ev event.CalEvent, flags event.Flags) string {
	if flags.Has(event.ParshaHashavua) {
		memo := f.TorahMemos.For(ev)
		if summary := download.ParshaSummary(ev, f.Locale); summary != "" {
			if memo == "" {
				return summary
			}
			return summary + "\n\n" + memo
		}
		return memo
	}
	var s string
	if flags.Has(event.ShabbatMevarchim) {
		s = shabbat.MevarchimMoladMemo(ev.Date(), f.Locale, f.countryCode(), f.IL, f.Clock)
	} else {
		s = model.FixMonthSpelling(event.Memo(ev, f.Locale))
	}
	if s == "" {
		s = HolidayDescription(ev, f.Locale)
	}
	return norm.NFC.String(s)
}

// HolidayDescription is an event's holiday description in locale, in English
// when it has none there.
func HolidayDescription(ev event.CalEvent, locale string) string {
	flags := ev.Flags()
	if s := download.HolidayDescription(ev, flags, locale, false); s != "" {
		return s
	}
	return download.HolidayDescription(ev, flags, "en", false)
}

// learningEntry reads a daily-learning row from readings-svc.
func learningEntry(it *readings.Item, hd hdate.HDate) entry {
	desc := it.TitleOrig
	if desc == "" {
		desc = it.Title
	}
	return entry{
		title:    it.Title,
		desc:     desc,
		url:      download.CanonicalLearningURL(it.Link),
		hd:       hd,
		memo:     it.Memo,
		category: it.Category,
	}
}

// countryCode picks the clock: the location's country, or Israel for an
// Israel calendar without one.
func (f *Feed) countryCode() string {
	if f.Location != nil && f.Location.CC != "" {
		return f.Location.CC
	}
	if f.IL {
		return "IL"
	}
	return ""
}

// datedPage reports whether rawURL's path ends in "-YYYYMMDD" for the day
// yyyymmdd: a weekly portion's page holds one event, so its URL alone
// identifies the item.
func datedPage(rawURL, yyyymmdd string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && strings.HasSuffix(u.Path, "-"+yyyymmdd)
}

// item writes an entry: its link and guid, its memo or else its date, its
// publication date, and a candle-lighting item's coordinates.
func (f *Feed) item(e entry) rss.Item {
	day := model.IsoGreg(e.hd)
	if !e.when.IsZero() {
		day = e.when.Format("2006-01-02")
	}
	yyyymmdd := strings.ReplaceAll(day, "-", "")
	anchor := yyyymmdd + "-" + jsutil.MakeAnchor(e.desc)
	it := rss.Item{Title: e.title, Category: e.category, Description: e.memo}
	if e.url != "" {
		source := f.Source
		if source == "" && strings.HasPrefix(e.url, "https://www.hebcal.com/") {
			source = defaultSource
		}
		it.Link = download.EventLinkFrom(e.url, e.hd.Year(), "", source, Medium, f.IL)
		it.GUID = e.url
		if !datedPage(e.url, yyyymmdd) {
			it.GUID += "#" + anchor
		}
	} else {
		source := f.Source
		if source == "" {
			source = defaultSource
		}
		page := f.MainURL + "&dt=" + day
		it.Link = download.EventLinkFrom(page, e.hd.Year(), "", source, Medium, f.IL) + "#" + anchor
		it.GUID = page + "#" + anchor
	}
	if it.Description == "" {
		it.Description = model.GregorianOf(e.hd).Format("Monday, January 02, 2006")
	}
	switch {
	case !f.EventPubDate:
		it.PubDate = f.BuildDate
	case !e.when.IsZero():
		it.PubDate = e.when
	default:
		it.PubDate = model.GregorianOf(e.hd)
	}
	if e.category == "candles" && f.Location != nil {
		it.Geo = &rss.Point{Lat: f.Location.Latitude, Long: f.Location.Longitude}
	}
	return it
}
