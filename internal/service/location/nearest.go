package location

import (
	"errors"
	"math"
	"net/url"
	"strconv"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// DefaultNearest and MaxNearest are the default and the largest number of
// places a nearest-places request may ask for with n=.
const (
	DefaultNearest = 3
	MaxNearest     = 10
)

// HasLatLong reports whether the query carries both latitude and longitude.
func HasLatLong(q url.Values) bool {
	return !jsutil.QueryEmpty(q, "latitude") && !jsutil.QueryEmpty(q, "longitude")
}

// NearestFromQuery returns the places with a population of at least 1000
// nearest to the query's latitude and longitude, nearest first: n= of them
// (DefaultNearest when absent, at most MaxNearest). A malformed coordinate or
// n is a 400, and a database without the spatial index a 503.
func NearestFromQuery(db *geodb.DB, q url.Values) ([]geodb.Nearby, error) {
	latitude, longitude, err := parseLatLong(q)
	if err != nil {
		return nil, err
	}
	n := DefaultNearest
	if !jsutil.QueryEmpty(q, "n") {
		v, err := strconv.Atoi(q.Get("n"))
		if err != nil || v < 1 || v > MaxNearest {
			return nil, model.BadRequest("Invalid n specified: %s (must be 1 to %d)", q.Get("n"), MaxNearest)
		}
		n = v
	}
	places, err := db.Nearest(latitude, longitude, n)
	if errors.Is(err, geodb.ErrNoSpatialIndex) {
		return nil, model.Unavailable("Nearest-place search is not available")
	}
	return places, err
}

// NearbyToGeoJSON serializes a place found by NearestFromQuery: the /geo
// Location shape (ToGeoJSON) followed by its distance in km, rounded to the
// nearest 10 m.
func NearbyToGeoJSON(p geodb.Nearby) jsutil.OrderedObj {
	return append(ToGeoJSON(p.Location),
		jsutil.KV{Key: "distanceKm", Val: math.Round(p.DistanceKm*100) / 100})
}
