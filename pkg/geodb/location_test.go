package geodb

import "testing"

func TestGeoID(t *testing.T) {
	for _, c := range []struct {
		loc  *Location
		want string
	}{
		{&Location{Geo: "geoname", GeonameID: 5128581}, "5128581"},
		{&Location{Geo: "zip", Zip: "02138", GeonameID: 4931972}, "02138"},
		{&Location{Geo: "pos", Latitude: 40.7}, ""},
	} {
		if got := c.loc.GeoID(); got != c.want {
			t.Errorf("GeoID(%+v) = %q, want %q", c.loc, got, c.want)
		}
	}
}
