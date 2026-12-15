package handler

// The /geo endpoint looks up a place in the location databases and returns
// the full Location object as JSON: one place for geonameid=, zip= or a legacy
// city=, or an array of the places nearest to latitude= and longitude=.
//
// The JSON shape is the full serialized Location rather than the trimmed
// "location" object used by /zmanim and /shabbat; see location.ToGeoJSON.

import (
	"net/http"
	"net/url"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
)

// geo implements GET/HEAD /geo:
//
//   - geonameid=, zip= (or a ZIP code in city-typeahead=) or a legacy city=:
//     the place as a JSON object, or 404 when the database has no such place;
//   - otherwise latitude= and longitude=: a JSON array of the n= places
//     (default 3, at most 10) with a population of at least 1000 nearest to
//     them, nearest first, each with its distanceKm;
//   - anything else -- no location, or a place name in q=, which is
//     /complete's parameter -- 400.
//
// The named forms win over coordinates when a request carries both, as they
// do in location.FromQuery. Parameters with no bearing on a location (M=on,
// cfg=json) are ignored.
func (s *Server) geo(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	jsutil.TrimTrailingWhitespace(q)
	if r.Method == http.MethodOptions {
		httpx.CORSPreflight(w, "GET")
		return
	}
	// CORS headers are only set when a cfg parameter is present; the /geo
	// route is normally called without one.
	if q.Get("cfg") != "" {
		httpx.SetCORS(w)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD")
		return
	}
	if s.DB == nil {
		httpx.WriteJSONError(w, dbUnavailable())
		return
	}
	loc, err := location.FromNamedQuery(s.DB, q)
	if err != nil {
		httpx.WriteJSONError(w, err)
		return
	}
	if loc != nil {
		writeGeoJSON(w, r, location.ToGeoJSON(loc))
		return
	}
	if !location.HasLatLong(q) {
		httpx.WriteJSONError(w, missingGeoLocation(q))
		return
	}
	places, err := location.NearestFromQuery(s.DB, q)
	if err != nil {
		if model.StatusOf(err) == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "30")
		}
		httpx.WriteJSONError(w, err)
		return
	}
	out := make([]jsutil.OrderedObj, len(places))
	for i, p := range places {
		out[i] = location.NearbyToGeoJSON(p)
	}
	writeGeoJSON(w, r, out)
}

// writeGeoJSON writes a 200 /geo answer: public for three days, with a weak
// ETag from the request, answering 304 to a matching If-None-Match. The
// headers are set only here, so an error response never carries them. The
// answer is a function of the URL and the location databases alone.
func writeGeoJSON(w http.ResponseWriter, r *http.Request, v any) {
	etag := httpx.MakeETag(r, "")
	w.Header().Set("Cache-Control", "public, max-age=259200")
	w.Header().Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", httpx.ContentTypeJSON)
	w.Write(jsutil.Marshal(v))
}

// missingGeoLocation is the 400 for a /geo request that names no location. A
// request with q= was meant for /complete, so it says so.
func missingGeoLocation(q url.Values) error {
	if !jsutil.QueryEmpty(q, "q") {
		return model.BadRequest("/geo does not search by name; use /complete?q= for that, or pass geonameid, zip, city, or latitude and longitude")
	}
	return model.BadRequest("Location required: geonameid, zip, city, or latitude and longitude")
}
