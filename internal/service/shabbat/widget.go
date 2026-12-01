package shabbat

import (
	"bytes"
	_ "embed"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

//go:embed widget.html.tmpl
var widgetSource string

var widgetTemplate = template.Must(template.New("widget").Parse(widgetSource))

// The widget formats a site embeds the week in.
const (
	// WidgetIframe (cfg=i) is a whole HTML document, for an <iframe>.
	WidgetIframe = "i"
	// WidgetFragment (cfg=i2) is the list alone, an HTML fragment a page
	// fetches and inserts.
	WidgetFragment = "i2"
	// WidgetScript (cfg=j) is the fragment written out by document.write()
	// calls, for a <script src>.
	WidgetScript = "j"
)

// IsWidget reports whether cfg names one of the embeddable widgets.
func IsWidget(cfg string) bool {
	return cfg == WidgetIframe || cfg == WidgetFragment || cfg == WidgetScript
}

// Widget is what one widget response shows.
type Widget struct {
	// Cfg is WidgetIframe, WidgetFragment or WidgetScript.
	Cfg      string
	Events   []event.CalEvent
	Location *geodb.Location
	IL       bool
	// Locale renders the titles; Clock is the h12 override.
	Locale string
	Clock  event.ClockFormat
	// Target is every link's target attribute, "_top" unless the query
	// names another (tgt=).
	Target string
	// Source is the utm_source of the links: the embedding site, or
	// "shabbat1c".
	Source string
	// PageURL is the Shabbat page for the request, untracked: the "Powered
	// by" link.
	PageURL string
}

// widgetItem is one event as the list draws it. An item with a Time is a
// timed event; Parsha marks the weekly portion, which gets a sentence of its
// own; anything else is shown with its date.
type widgetItem struct {
	ID, Class, Desc, URL string
	DateTime, Time       string
	Date, ISODate        string
	Parsha               bool
}

type widgetPage struct {
	Lang, Title, Heading string
	// ContainerID gives the outer <div> id="hebcal", which only the
	// fragment does without.
	ContainerID bool
	GeoID       string
	Items       []widgetItem
	Target      string
	On          string
	TorahIntro  string
	Shabbat     string
	PoweredBy   string
}

// Render writes the widget: an HTML document, an HTML fragment, or a
// script.
func (wg *Widget) Render() ([]byte, error) {
	loc := wg.Location
	campaign := "s1c-" + jsutil.MakeAnchor(loc.ShortName())
	medium := "js-" + wg.Cfg
	p := widgetPage{
		Lang:        "en",
		Title:       FeedTitle(loc, wg.Locale),
		Heading:     Heading(loc, wg.Locale),
		ContainerID: wg.Cfg != WidgetFragment,
		GeoID:       loc.GeoID(),
		Target:      wg.Target,
		On:          model.Gettext("on", wg.Locale),
		TorahIntro:  model.Gettext("This week’s Torah portion is", wg.Locale),
		Shabbat:     model.Gettext("Shabbat", wg.Locale),
		PoweredBy:   download.EventLinkFrom(wg.PageURL, 0, campaign, wg.Source, medium, wg.IL),
	}
	lang := model.DateLanguage(wg.Locale)
	for _, ev := range wg.Events {
		p.Items = append(p.Items, wg.item(ev, lang, campaign, medium))
	}
	name := "fragment"
	if wg.Cfg == WidgetIframe {
		name = "iframe"
	}
	var buf bytes.Buffer
	if err := widgetTemplate.ExecuteTemplate(&buf, name, p); err != nil {
		return nil, err
	}
	if wg.Cfg == WidgetScript {
		return documentWrite(buf.Bytes()), nil
	}
	return buf.Bytes(), nil
}

// item reads one event: the title and category the JSON item has, its
// tracked page, and its time or date.
func (wg *Widget) item(ev event.CalEvent, lang, campaign, medium string) widgetItem {
	hd := ev.Date()
	desc := descOf(ev)
	cat, _ := categoriesOf(ev, desc, ev.Flags())
	it := widgetItem{
		ID:      strings.ReplaceAll(model.IsoGreg(hd), "-", "") + "-" + jsutil.MakeAnchor(desc),
		Class:   cat,
		Desc:    itemTitle(ev, wg.Location, wg.IL, wg.Locale, wg.Clock),
		ISODate: model.IsoGreg(hd),
		Date:    widgetDate(model.GregorianOf(hd), lang),
		Parsha:  cat == "parashat",
	}
	if timed, ok := ev.(event.Timed); ok {
		var t time.Time
		t, it.Time = clockTime(timed, wg.Location, wg.IL, wg.Clock)
		it.DateTime = model.ISOWithOffset(t)
	}
	if u := ev.URL(); u != "" {
		it.URL = download.EventLinkFrom(u, hd.Year(), campaign, wg.Source, medium, wg.IL)
	}
	return it
}

// widgetDate is "Friday, Dec 4" in the page's language; Hebrew spells the
// month out ("שישי, דצמבר 4").
func widgetDate(d time.Time, lang string) string {
	names := model.NamesFor(lang)
	month := names.MonthsShort[d.Month()-1]
	if lang == "he" {
		month = names.Months[d.Month()-1]
	}
	return names.Weekdays[d.Weekday()] + ", " + month + " " + strconv.Itoa(d.Day())
}

// documentWrite turns HTML into a script that writes it, one
// document.write() call per line (the empty line after the final newline
// included).
func documentWrite(html []byte) []byte {
	var b bytes.Buffer
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	for _, line := range strings.Split(string(html), "\n") {
		b.WriteString(`document.write("`)
		b.WriteString(esc.Replace(line))
		b.WriteString("\");\n")
	}
	return b.Bytes()
}
