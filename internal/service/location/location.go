// Package location resolves an HTTP request's query parameters to a geographic
// location, and renders a resolved location in the two JSON shapes the API
// uses: the full Location object returned by /geo, and the trimmed "location"
// object embedded in /zmanim and /shabbat responses.
package location

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/hebcal/hebcal-go/hebcal"
	"github.com/hebcal/hebcal-go/zmanim"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

var reTrailingZip = regexp.MustCompile(` \d\d\d\d\d$`)
var reGmtOffset = regexp.MustCompile(`^([ +-])(\d\d):00$`)
var reGmtSpace = regexp.MustCompile(`^Etc/GMT (\d{1,2})$`)

// FromQuery resolves an HTTP request's query parameters to a geodb.Location,
// supporting the four documented ways to specify a location for the Hebcal
// APIs. The GeoIP and legacy ladeg/lamin degree-minute forms are out of scope
// here.
//
// It returns (nil, nil)
// when no location parameters are present (the caller decides whether that is
// an error), or a non-nil *model.HTTPError for malformed or unresolvable input.
func FromQuery(db *geodb.DB, q url.Values) (*geodb.Location, error) {
	if loc, err := FromNamedQuery(db, q); loc != nil || err != nil {
		return loc, err
	}
	cityTypeahead := strings.TrimSpace(q.Get("city-typeahead"))
	switch {
	case !jsutil.QueryEmpty(q, "latitude") && !jsutil.QueryEmpty(q, "longitude"):
		return fromLatLong(q, cityTypeahead)

	case hasLatLongLegacy(q):
		return fromLatLongLegacy(q, cityTypeahead)
	}
	return nil, nil
}

// FromNamedQuery resolves the forms of FromQuery that name a place in the
// databases -- geonameid, zip (or a ZIP code typed into city-typeahead) and a
// legacy city -- and ignores the coordinate forms. It returns (nil, nil) when
// none of those is present, a 404 *model.HTTPError when the place is not found
// and a 400 for a malformed ZIP code.
func FromNamedQuery(db *geodb.DB, q url.Values) (*geodb.Location, error) {
	cityTypeahead := strings.TrimSpace(q.Get("city-typeahead"))
	if geodb.Is5DigitZip(cityTypeahead) {
		q.Set("zip", cityTypeahead)
	} else if cityTypeahead != "" && jsutil.QueryEmpty(q, "zip") && reTrailingZip.MatchString(cityTypeahead) {
		q.Set("zip", cityTypeahead[len(cityTypeahead)-5:])
	}

	switch {
	case !jsutil.QueryEmpty(q, "geonameid"):
		geonameid, ok := jsutil.ParseInt(q.Get("geonameid"))
		if !ok {
			return nil, model.NotFound("Sorry, can't find geonameid: %s", q.Get("geonameid"))
		}
		loc := db.LookupGeoname(geonameid)
		if loc == nil {
			return nil, model.NotFound("Sorry, can't find geonameid: %s", q.Get("geonameid"))
		}
		return loc, nil

	case !jsutil.QueryEmpty(q, "zip"):
		zip := q.Get("zip")
		if !geodb.Is5DigitZip(zip) {
			return nil, model.BadRequest("Sorry, invalid ZIP code: %s", zip)
		}
		zip = strings.TrimSpace(zip)[:5]
		loc := db.LookupZip(zip)
		if loc == nil {
			return nil, model.NotFound("Sorry, can't find ZIP code: %s", q.Get("zip"))
		}
		return loc, nil

	case !jsutil.QueryEmpty(q, "city"):
		loc := db.LookupLegacyCity(strings.TrimSpace(q.Get("city")))
		if loc == nil {
			return nil, model.NotFound("Invalid legacy city specified: %s", q.Get("city"))
		}
		return loc, nil
	}
	return nil, nil
}

// FromLegacyLatLong resolves the ladeg/lamin/ladir + lodeg/lomin/lodir
// degree-minute-direction form on its own, for a caller that has already ruled
// out the named location forms ahead of it. It returns (nil, nil) when the six
// parameters are not all present, and the same errors FromQuery would.
//
// The PDF service's legacy /v2/ URLs are the caller: they reach that branch
// through a different route than a query string, but the form is identical and
// there is no reason for a second copy of it.
func FromLegacyLatLong(q url.Values) (*geodb.Location, error) {
	if !hasLatLongLegacy(q) {
		return nil, nil
	}
	return fromLatLongLegacy(q, strings.TrimSpace(q.Get("city-typeahead")))
}

// geoposLegacy lists the legacy degree/minute parameters and their maximum
// values.
var geoposLegacy = []struct {
	key string
	max int
}{
	{"ladeg", 90}, {"lamin", 60}, {"lodeg", 180}, {"lomin", 60},
}

// hasLatLongLegacy reports whether all of the legacy degree/minute/direction
// parameters are present.
func hasLatLongLegacy(q url.Values) bool {
	if jsutil.QueryEmpty(q, "ladir") || jsutil.QueryEmpty(q, "lodir") {
		return false
	}
	for _, g := range geoposLegacy {
		if jsutil.QueryEmpty(q, g.key) {
			return false
		}
	}
	return true
}

// fromLatLongLegacy builds a geo=pos location from the legacy
// ladeg/lamin/ladir + lodeg/lomin/lodir degree-minute-direction form.
// Unlike the decimal form, west/south are expressed as positive magnitudes
// with a direction letter rather than negative numbers.
func fromLatLongLegacy(q url.Values, cityTypeahead string) (*geodb.Location, error) {
	for _, g := range geoposLegacy {
		v := q.Get(g.key)
		if n, ok := jsutil.ParseInt(v); !ok || n > g.max {
			return nil, model.BadRequest("Sorry, %s=%s out of valid range 0-%d", g.key, v, g.max)
		}
	}
	ladeg, _ := jsutil.ParseInt(q.Get("ladeg"))
	lamin, _ := jsutil.ParseInt(q.Get("lamin"))
	lodeg, _ := jsutil.ParseInt(q.Get("lodeg"))
	lomin, _ := jsutil.ParseInt(q.Get("lomin"))
	latitude := float64(ladeg) + float64(lamin)/60
	longitude := float64(lodeg) + float64(lomin)/60
	if q.Get("ladir") == "s" {
		latitude = -latitude
	}
	if q.Get("lodir") == "w" {
		longitude = -longitude
	}
	tzid := RequestedTzid(q.Get("tzid"))
	if tzid == "" && !jsutil.QueryEmpty(q, "tz") && !jsutil.QueryEmpty(q, "dst") {
		tzid = legacyTzToTzid(q.Get("tz"), q.Get("dst"))
	}
	if tzid == "" {
		tzid = TimezoneAt(latitude, longitude)
	}
	if tzid == "" {
		return nil, model.BadRequest("Timezone required")
	}
	if _, err := zmanim.LoadLocation(tzid); err != nil {
		return nil, model.BadRequest("Invalid time zone specified: %s", tzid)
	}
	il := q.Get("i") == "on"
	if tzid == "Asia/Jerusalem" {
		il = true
	}
	cityName := cityTypeahead
	if cityName == "" {
		cityName = makeGeoCityName(latitude, longitude, tzid)
	}
	return &geodb.Location{
		Name:       cityName,
		Latitude:   latitude,
		Longitude:  longitude,
		TimeZoneID: tzid,
		Geo:        "pos",
		IL:         il,
	}, nil
}

// legacyTzToTzid resolves a legacy numeric timezone plus DST rule to an IANA
// tzid. It returns "" when the combination is unrecognized. Note the reversed
// Etc/GMT sign convention (tz=-5 becomes "Etc/GMT-5", i.e. UTC+5).
func legacyTzToTzid(tz, dst string) string {
	tzNum, _ := jsutil.ParseInt(tz)
	switch {
	case dst == "none":
		if tzNum == 0 {
			return "UTC"
		}
		plus := ""
		if tzNum > 0 {
			plus = "+"
		}
		return fmt.Sprintf("Etc/GMT%s%d", plus, tzNum)
	case tzNum == 2 && dst == "israel":
		return "Asia/Jerusalem"
	case dst == "eu":
		switch tzNum {
		case -2:
			return "Atlantic/Cape_Verde"
		case -1:
			return "Atlantic/Azores"
		case 0:
			return "Europe/London"
		case 1:
			return "Europe/Paris"
		case 2:
			return "Europe/Athens"
		}
	case dst == "usa":
		return geodb.ZipcodesTzMap[tzNum*-1]
	}
	return ""
}

// fromLatLong builds a geo=pos location from latitude/longitude/tzid.
func fromLatLong(q url.Values, cityTypeahead string) (*geodb.Location, error) {
	latitude, longitude, err := parseLatLong(q)
	if err != nil {
		return nil, err
	}
	il := q.Get("i") == "on"
	tzid := RequestedTzid(q.Get("tzid"))
	if tzid == "" {
		// No timezone given: look it up from the coordinates.
		tzid = TimezoneAt(latitude, longitude)
		if tzid == "" {
			return nil, model.BadRequest("Timezone required")
		}
	}
	if tzid == "Asia/Jerusalem" {
		il = true
	} else if tz0 := tzid[0]; tz0 == ' ' || tz0 == '-' || tz0 == '+' {
		// hack for clients who pass +03:00 or -02:00 ("+" url-decodes to " ")
		if m := reGmtOffset.FindStringSubmatch(tzid); m != nil {
			dir := "+"
			if m[1] == "-" {
				dir = "-"
			}
			n, _ := jsutil.ParseInt(m[2])
			tzid = fmt.Sprintf("Etc/GMT%s%d", dir, n)
		}
	} else if m := reGmtSpace.FindStringSubmatch(tzid); m != nil {
		// hack for clients who pass tzid=Etc/GMT+5 ("+" url-decodes to " ")
		tzid = "Etc/GMT+" + m[1]
	}
	if _, err := zmanim.LoadLocation(tzid); err != nil {
		return nil, model.BadRequest("Invalid time zone specified: %s", q.Get("tzid"))
	}
	cityName := cityTypeahead
	if cityName == "" {
		cityName = makeGeoCityName(latitude, longitude, tzid)
	}
	elevation := 0
	if elev, err := strconv.ParseFloat(q.Get("elev"), 64); err == nil && elev > 0 {
		elevation = int(elev)
	}
	return &geodb.Location{
		Name:       cityName,
		Latitude:   latitude,
		Longitude:  longitude,
		Elevation:  elevation,
		TimeZoneID: tzid,
		Geo:        "pos",
		IL:         il,
	}, nil
}

// parseLatLong reads and range-checks the latitude and longitude parameters.
func parseLatLong(q url.Values) (latitude, longitude float64, err error) {
	latitude, err = strconv.ParseFloat(q.Get("latitude"), 64)
	if err != nil || math.IsNaN(latitude) || latitude > 90 || latitude < -90 {
		return 0, 0, model.BadRequest("Invalid latitude specified: %s", q.Get("latitude"))
	}
	longitude, err = strconv.ParseFloat(q.Get("longitude"), 64)
	if err != nil || math.IsNaN(longitude) || longitude > 180 || longitude < -180 {
		return 0, 0, model.BadRequest("Invalid longitude specified: %s", q.Get("longitude"))
	}
	return latitude, longitude, nil
}

// MakeGeoCityName formats a latitude/longitude/tzid as a human-readable name
// like "37°25′N 122°5′W America/Los_Angeles", the name a lat/long location
// carries when the request did not label it.
func MakeGeoCityName(latitude, longitude float64, tzid string) string {
	return makeGeoCityName(latitude, longitude, tzid)
}

// makeGeoCityName formats a latitude/longitude/tzid as a human-readable name
// like "37°25′N 122°5′W America/Los_Angeles".
func makeGeoCityName(latitude, longitude float64, tzid string) string {
	ladir := "N"
	if latitude < 0 {
		ladir = "S"
	}
	ladeg := int(math.Floor(latitude))
	if latitude < 0 {
		ladeg = int(math.Ceil(latitude)) * -1
	}
	lamin := int(math.Floor(60 * (math.Abs(latitude) - float64(ladeg))))
	lodir := "E"
	if longitude < 0 {
		lodir = "W"
	}
	lodeg := int(math.Floor(longitude))
	if longitude < 0 {
		lodeg = int(math.Ceil(longitude)) * -1
	}
	lomin := int(math.Floor(60 * (math.Abs(longitude) - float64(lodeg))))
	return fmt.Sprintf("%d°%d′%s %d°%d′%s %s",
		ladeg, lamin, ladir, lodeg, lomin, lodir, tzid)
}

// DefaultCandleMins is the customary number of minutes before sunset that
// candles are lit outside Israel, and the value hebcal.com's forms submit when
// the reader has expressed no preference.
const DefaultCandleMins = 18

// DefaultCandleMinsFor is the customary candle-lighting offset for a location:
// DefaultCandleMins, or in Israel the city's own custom (40 minutes in
// Jerusalem, 30 in Haifa and Zikhron Yaakov, 20 elsewhere).
func DefaultCandleMinsFor(loc *geodb.Location) int {
	if !loc.IsIsrael() {
		return DefaultCandleMins
	}
	zl := loc.ZmanimLocation()
	return hebcal.IsraelCandleLightingMins(&zl)
}

// GeoQuery names a location as the website's page URLs do, followed by its
// elevation setting: "zip=02138&ue=off", "geonameid=281184&ue=on", or
// "geo=pos&latitude=…&longitude=…[&elev=…]&tzid=…[&city-typeahead=…]&ue=off".
// cityTypeahead is the place name typed for a latitude/longitude.
func GeoQuery(loc *geodb.Location, cityTypeahead string, useElevation bool) string {
	v := [][2]string{}
	switch {
	case loc.GeoID() == "":
		v = append(v, [2]string{"geo", "pos"},
			[2]string{"latitude", strconv.FormatFloat(loc.Latitude, 'f', -1, 64)},
			[2]string{"longitude", strconv.FormatFloat(loc.Longitude, 'f', -1, 64)})
		if loc.Elevation > 0 {
			v = append(v, [2]string{"elev", strconv.Itoa(loc.Elevation)})
		}
		v = append(v, [2]string{"tzid", loc.TimeZoneID})
		if name := strings.TrimSpace(cityTypeahead); name != "" {
			v = append(v, [2]string{"city-typeahead", name})
		}
	case loc.Geo == "zip" && loc.Zip != "":
		v = append(v, [2]string{"zip", loc.Zip})
	default:
		v = append(v, [2]string{"geonameid", loc.GeoID()})
	}
	ue := "off"
	if useElevation {
		ue = "on"
	}
	v = append(v, [2]string{"ue", ue})
	parts := make([]string, len(v))
	for i, kv := range v {
		parts[i] = url.QueryEscape(kv[0]) + "=" + url.QueryEscape(kv[1])
	}
	return strings.Join(parts, "&")
}
