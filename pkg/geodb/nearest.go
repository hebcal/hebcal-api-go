package geodb

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// Nearby is one place found by Nearest: its location and its great-circle
// distance from the point searched.
type Nearby struct {
	Location   *Location
	DistanceKm float64
}

// ErrNoSpatialIndex is returned by Nearest when the geonames database has no
// geoname_rtree table (a database built by @hebcal/geo-sqlite before 7.1.0).
var ErrNoSpatialIndex = errors.New("geonames database has no geoname_rtree table")

// earthRadiusKm is the mean radius of the Earth, the radius haversineKm uses.
const earthRadiusKm = 6371.0088

// nearestSQL finds the places of geoname_rtree within :radius km of
// (:lat, :lon), nearest first. The R*Tree narrows the candidates to a
// latitude/longitude box that contains the circle, given as two longitude
// ranges so a box that crosses ±180° can be split in two (the second range is
// left empty, min > max, when it does not). The distance is then computed from
// geoname's own coordinates, since R*Tree keeps only 32-bit floats.
//
// A point in the corner of the box can be farther away than one just outside
// its edge, so a candidate counts only when it lies inside the circle; Nearest
// widens the circle until enough do.
const nearestSQL = `SELECT r.geonameid,
  2 * 6371.0088 * asin(min(1, sqrt(
    pow(sin(radians(g.latitude - :lat) / 2), 2) +
    cos(radians(:lat)) * cos(radians(g.latitude)) *
    pow(sin(radians(g.longitude - :lon) / 2), 2)))) AS distance_km
FROM geoname_rtree r
JOIN geoname g ON g.geonameid = r.geonameid
WHERE r.minLat <= :maxLat AND r.maxLat >= :minLat
  AND ((r.minLon <= :maxLon1 AND r.maxLon >= :minLon1)
    OR (r.minLon <= :maxLon2 AND r.maxLon >= :minLon2))
  AND distance_km <= :radius
ORDER BY distance_km, r.geonameid
LIMIT :n`

// nearestRadiiKm are the search radii Nearest tries in turn. Doubling keeps the
// last box from holding many more candidates than it needs; the final radius
// is half the Earth's circumference, which takes in every place.
var nearestRadiiKm = []float64{25, 50, 100, 200, 400, 800, 1600, 3200, 6400, math.Pi * earthRadiusKm}

// Nearest returns up to n places of geoname_rtree -- the geonames with a
// population of at least 1000 -- nearest to (latitude, longitude) first, each
// with its distance in km. The coordinates must already be range-checked.
//
// It returns ErrNoSpatialIndex for a database without the table, and fewer
// than n places only when the index holds fewer.
func (db *DB) Nearest(latitude, longitude float64, n int) ([]Nearby, error) {
	g := db.geo.Load()
	if g.nearestStmt == nil {
		return nil, ErrNoSpatialIndex
	}
	if n <= 0 {
		return nil, nil
	}
	for _, radius := range nearestRadiiKm {
		ids, dists, err := g.nearestWithin(latitude, longitude, radius, n)
		if err != nil {
			return nil, err
		}
		if len(ids) < n && radius < nearestRadiiKm[len(nearestRadiiKm)-1] {
			continue
		}
		result := make([]Nearby, 0, len(ids))
		for i, id := range ids {
			loc := g.lookup(id)
			if loc == nil {
				// In the index but not in geoname: a broken build.
				return nil, fmt.Errorf("geoname_rtree has geonameid %d, geoname does not", id)
			}
			result = append(result, Nearby{Location: loc, DistanceKm: dists[i]})
		}
		return result, nil
	}
	return nil, nil // unreachable: the last radius always returns
}

// nearestWithin runs nearestSQL for one radius.
func (g *geonames) nearestWithin(latitude, longitude, radiusKm float64, n int) ([]int, []float64, error) {
	b := boundingBox(latitude, longitude, radiusKm)
	rows, err := g.nearestStmt.Query(
		sql.Named("lat", latitude), sql.Named("lon", longitude),
		sql.Named("minLat", b.minLat), sql.Named("maxLat", b.maxLat),
		sql.Named("minLon1", b.lon[0][0]), sql.Named("maxLon1", b.lon[0][1]),
		sql.Named("minLon2", b.lon[1][0]), sql.Named("maxLon2", b.lon[1][1]),
		sql.Named("radius", radiusKm), sql.Named("n", n))
	if err != nil {
		return nil, nil, fmt.Errorf("querying geoname_rtree: %w", err)
	}
	defer rows.Close()
	var ids []int
	var dists []float64
	for rows.Next() {
		var id int
		var d float64
		if err := rows.Scan(&id, &d); err != nil {
			return nil, nil, fmt.Errorf("scanning geoname_rtree: %w", err)
		}
		ids = append(ids, id)
		dists = append(dists, d)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("reading geoname_rtree: %w", err)
	}
	return ids, dists, nil
}

// box is a latitude range and up to two longitude ranges, each [min, max] in
// degrees; an unused range has min > max.
type box struct {
	minLat, maxLat float64
	lon            [2][2]float64
}

// emptyRange matches no longitude.
var emptyRange = [2]float64{1, 0}

// boundingBox returns the smallest latitude/longitude box that contains every
// point within radiusKm of (latitude, longitude) on a sphere. A circle that
// reaches a pole takes in every longitude; one that crosses ±180° is split
// into two longitude ranges.
func boundingBox(latitude, longitude, radiusKm float64) box {
	angular := radiusKm / earthRadiusKm // radians
	dLat := angular * 180 / math.Pi
	b := box{
		minLat: latitude - dLat,
		maxLat: latitude + dLat,
		lon:    [2][2]float64{{-180, 180}, emptyRange},
	}
	if b.minLat <= -90 || b.maxLat >= 90 || angular >= math.Pi/2 {
		b.minLat = math.Max(b.minLat, -90)
		b.maxLat = math.Min(b.maxLat, 90)
		return b
	}
	// The widest longitude the circle reaches, which lies poleward of its
	// centre (not dLat / cos(latitude), which falls short of it).
	s := math.Sin(angular) / math.Cos(latitude*math.Pi/180)
	if s >= 1 {
		return b
	}
	dLon := math.Asin(s) * 180 / math.Pi
	lo, hi := longitude-dLon, longitude+dLon
	switch {
	case lo < -180:
		b.lon = [2][2]float64{{-180, hi}, {lo + 360, 180}}
	case hi > 180:
		b.lon = [2][2]float64{{lo, 180}, {-180, hi - 360}}
	default:
		b.lon = [2][2]float64{{lo, hi}, emptyRange}
	}
	return b
}
