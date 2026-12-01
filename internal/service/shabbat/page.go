package shabbat

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// PageURL is the base of the Shabbat page's URLs.
const PageURL = "https://www.hebcal.com/shabbat"

// PageQuery is the Shabbat page's query for the request: the location, the
// elevation setting, the candle-lighting minutes when the query gave them (or
// an Israeli city's own), the Havdalah setting and the language. The RSS
// feed's page and its items' guids are built from it.
func PageQuery(loc *geodb.Location, q url.Values, o *hebcal.Options) string {
	clean := func(k string) string { return jsutil.CleanQueryValue(q.Get(k)) }
	s := location.GeoQuery(loc, clean("city-typeahead"), o.UseElevation)
	add := func(k, v string) { s += "&" + k + "=" + url.QueryEscape(v) }
	if _, ok := jsutil.ParseInt(q.Get("b")); ok || loc.IsIsrael() {
		add("b", strconv.Itoa(o.CandleLightingMins))
	}
	switch {
	case o.SuppressHavdalah:
		add("M", "off")
		add("m", "0")
	case o.HavdalahMins > 0:
		add("M", "off")
		add("m", strconv.Itoa(o.HavdalahMins))
	case o.HavdalahDeg != 0 && havdalahDegAsked(q):
		add("td", strconv.FormatFloat(o.HavdalahDeg, 'f', -1, 64))
	default:
		add("M", "on")
	}
	lg := clean("lg")
	switch {
	case lg == "" && jsutil.IsOn(q.Get("a")):
		lg = "a" // the old spelling of lg=a
	case lg == "":
		lg = "s"
	}
	add("lg", lg)
	return s
}

// havdalahDegAsked reports whether the query chose Havdalah by the sun's
// depression -- td, M=on, or nothing at all -- rather than leaving the
// default to stand in for an unusable choice (M=off without minutes).
func havdalahDegAsked(q url.Values) bool {
	m, td, bigM := q.Get("m"), q.Get("td"), q.Get("M")
	if deg, err := jsutil.ParseFloat(td); err == nil && deg != 0 {
		return true
	}
	return m == "on" || jsutil.IsOn(bigM) || (bigM == "" && m == "" && td == "")
}

// FeedTitle is the RSS feed's title and the iframe widget's, the Heading
// followed by " - Hebcal".
func FeedTitle(loc *geodb.Location, locale string) string {
	return Heading(loc, locale) + " - Hebcal"
}

// Heading is "Shabbat Times for New York City, New York, USA": the full name
// in the US and Canada, else the city and its country ("London, UK").
func Heading(loc *geodb.Location, locale string) string {
	name := loc.Name
	if loc.CC != "US" && loc.CC != "CA" {
		name = loc.ShortName()
		switch country := strings.TrimSpace(loc.Country); country {
		case "":
		case "United Kingdom":
			name += ", UK"
		default:
			name += ", " + country
		}
	}
	return model.Gettext("Shabbat Times for", locale) + " " + name
}
