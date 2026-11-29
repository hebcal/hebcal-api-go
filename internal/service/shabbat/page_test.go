package shabbat

import (
	"net/url"
	"testing"

	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// The expected queries are hebcal-web's for the same requests.
func TestPageQuery(t *testing.T) {
	ny := &geodb.Location{Name: "New York City, New York, USA", CC: "US", Geo: "geoname", GeonameID: 5128581,
		Latitude: 40.71427, Longitude: -74.00597, TimeZoneID: "America/New_York"}
	jlm := &geodb.Location{Name: "Jerusalem, Israel", CC: "IL", Country: "Israel", Geo: "geoname", GeonameID: 281184,
		TimeZoneID: "Asia/Jerusalem"}
	zip := &geodb.Location{Name: "Cambridge, MA 02138", CC: "US", Geo: "zip", Zip: "02138", TimeZoneID: "America/New_York"}
	pos := &geodb.Location{Name: "My Place", Geo: "pos", Latitude: 31.77, Longitude: 35.21, Elevation: 800,
		TimeZoneID: "Asia/Jerusalem", IL: true}
	for _, c := range []struct {
		loc         *geodb.Location
		query, want string
	}{
		{ny, "", "geonameid=5128581&ue=off&td=8.5&lg=s"},
		{ny, "M=on&lg=he", "geonameid=5128581&ue=off&td=8.5&lg=he"},
		{ny, "a=on", "geonameid=5128581&ue=off&td=8.5&lg=a"},
		{ny, "b=20&M=off&m=50&ue=on", "geonameid=5128581&ue=on&b=20&M=off&m=50&lg=s"},
		{ny, "M=off&m=0", "geonameid=5128581&ue=off&M=off&m=0&lg=s"},
		{ny, "M=off", "geonameid=5128581&ue=off&M=on&lg=s"},  // no usable choice
		{ny, "m=junk", "geonameid=5128581&ue=off&M=on&lg=s"}, // likewise
		{ny, "td=7.083", "geonameid=5128581&ue=off&td=7.083&lg=s"},
		{jlm, "", "geonameid=281184&ue=off&b=40&td=8.5&lg=s"}, // the city's own minutes
		{jlm, "b=18", "geonameid=281184&ue=off&b=40&td=8.5&lg=s"},
		{jlm, "b=30", "geonameid=281184&ue=off&b=30&td=8.5&lg=s"},
		{zip, "", "zip=02138&ue=off&td=8.5&lg=s"},
		{pos, "city-typeahead=My%20%3CPlace%3E&ue=1",
			"geo=pos&latitude=31.77&longitude=35.21&elev=800&tzid=Asia%2FJerusalem&city-typeahead=My+Place&ue=on&b=20&td=8.5&lg=s"},
	} {
		q, _ := url.ParseQuery(c.query)
		start := model.GregDate{Year: 2026, Month: 12, Day: 11}
		opts := Options(c.loc, c.loc.IsIsrael(), start, start, q)
		if got := PageQuery(c.loc, q, &opts); got != c.want {
			t.Errorf("%s %q:\n got %s\nwant %s", c.loc.Name, c.query, got, c.want)
		}
	}
}

func TestFeedTitle(t *testing.T) {
	for _, c := range []struct {
		loc    *geodb.Location
		locale string
		want   string
	}{
		{&geodb.Location{Name: "New York City, New York, USA", CC: "US"}, "en", "Shabbat Times for New York City, New York, USA - Hebcal"},
		{&geodb.Location{Name: "London, England, United Kingdom", CC: "GB", Country: "United Kingdom"}, "ashkenazi", "Shabbos Times for London, UK - Hebcal"},
		{&geodb.Location{Name: "Paris, Île-de-France, France", CC: "FR", Country: "France"}, "es", "Horarios de Shabat para Paris, France - Hebcal"},
		{&geodb.Location{Name: "My Place", Geo: "pos"}, "en", "Shabbat Times for My Place - Hebcal"},
	} {
		if got := FeedTitle(c.loc, c.locale); got != c.want {
			t.Errorf("FeedTitle(%s, %s) = %q, want %q", c.loc.Name, c.locale, got, c.want)
		}
	}
}
