package geodb

import (
	"database/sql"
	"errors"
	"math"
	"math/rand"
	"path/filepath"
	"sort"
	"testing"
)

// bruteNearest is the reference answer: every geoname with population >= 1000,
// sorted by haversine distance from the point.
func bruteNearest(t *testing.T, sdb *sql.DB, lat, lon float64, n int) []int {
	t.Helper()
	rows, err := sdb.Query("SELECT geonameid, latitude, longitude FROM geoname WHERE population >= 1000")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type cand struct {
		id int
		d  float64
	}
	var all []cand
	for rows.Next() {
		var c cand
		var la, lo float64
		if err := rows.Scan(&c.id, &la, &lo); err != nil {
			t.Fatal(err)
		}
		c.d = haversineKm(lat, lon, la, lo)
		all = append(all, c)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].d != all[j].d {
			return all[i].d < all[j].d
		}
		return all[i].id < all[j].id
	})
	ids := make([]int, 0, n)
	for i := 0; i < n && i < len(all); i++ {
		ids = append(ids, all[i].id)
	}
	return ids
}

// Nearest must agree with a scan of the whole table everywhere: in dense and
// empty regions, at the poles and on both sides of ±180°.
func TestNearestMatchesBruteForce(t *testing.T) {
	db, err := New(testZips, testGeonames)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sdb := db.geo.Load().db

	points := [][2]float64{
		{31.77, 35.21},    // Jerusalem: many places within 25 km
		{25.817, -80.13},  // Miami Beach
		{0, -140},         // mid-Pacific: nothing for thousands of km
		{90, 0}, {-90, 0}, // the poles
		{-17, 179.99},      // just west of the antimeridian
		{-17, -179.99},     // just east of it
		{-36.9, -179.5},    // east of it, nearest place (New Zealand) west
		{65, 179.9},        // high latitude, wide longitude range
		{89.9, -170},       // a circle that reaches the pole
		{-34.6, -58.4},     // Buenos Aires
		{51.5, -0.1},       // London, on the prime meridian
		{180 / math.Pi, 0}, // nothing special
	}
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 300; i++ {
		points = append(points, [2]float64{r.Float64()*180 - 90, r.Float64()*360 - 180})
	}
	for _, p := range points {
		for _, n := range []int{1, 3, 10} {
			got, err := db.Nearest(p[0], p[1], n)
			if err != nil {
				t.Fatalf("Nearest(%v, %v, %d): %v", p[0], p[1], n, err)
			}
			want := bruteNearest(t, sdb, p[0], p[1], n)
			if len(got) != len(want) {
				t.Fatalf("Nearest(%v, %v, %d): %d places, want %d", p[0], p[1], n, len(got), len(want))
			}
			for i := range want {
				if got[i].Location.GeonameID != want[i] {
					t.Errorf("Nearest(%v, %v, %d)[%d] = %d, want %d", p[0], p[1], n, i, got[i].Location.GeonameID, want[i])
				}
				loc := got[i].Location
				if d := haversineKm(p[0], p[1], loc.Latitude, loc.Longitude); math.Abs(d-got[i].DistanceKm) > 1e-6 {
					t.Errorf("Nearest(%v, %v, %d)[%d] distance %v, haversine %v", p[0], p[1], n, i, got[i].DistanceKm, d)
				}
			}
		}
	}
}

// Places below 1000 people are not in the index: the point is 1 km from Kfar
// Adumim (population 0) and 11 km from Jerusalem.
func TestNearestSkipsSmallPlaces(t *testing.T) {
	db, err := New(testZips, testGeonames)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.Nearest(31.82, 35.33, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		if p.Location.Population < 1000 {
			t.Errorf("got %s (population %d)", p.Location.Name, p.Location.Population)
		}
	}
	if got[0].Location.GeonameID != 281184 {
		t.Errorf("nearest = %s, want Jerusalem", got[0].Location.Name)
	}
}

// A database built before geoname_rtree existed still opens and serves every
// other lookup; only Nearest fails, with ErrNoSpatialIndex.
func TestNearestWithoutIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "geonames.sqlite3")
	copyFile(t, testGeonames, path)
	w, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Exec("DROP TABLE geoname_rtree"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	db, err := New(testZips, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if loc := db.LookupGeoname(281184); loc == nil {
		t.Error("LookupGeoname(281184) = nil")
	}
	if _, err := db.Nearest(31.77, 35.21, 3); !errors.Is(err, ErrNoSpatialIndex) {
		t.Errorf("Nearest err = %v, want ErrNoSpatialIndex", err)
	}
}

func TestBoundingBox(t *testing.T) {
	// Every point on the circle lies inside the box.
	for _, c := range [][3]float64{
		{31.77, 35.21, 25}, {60, 10, 400}, {-45, 179.9, 100}, {10, -179.9, 1600}, {80, 0, 800},
	} {
		b := boundingBox(c[0], c[1], c[2])
		for brg := 0.0; brg < 360; brg += 0.5 {
			la, lo := destination(c[0], c[1], brg, c[2])
			if la < b.minLat-1e-9 || la > b.maxLat+1e-9 {
				t.Errorf("%v bearing %v: latitude %v outside [%v, %v]", c, brg, la, b.minLat, b.maxLat)
			}
			in := false
			for _, r := range b.lon {
				if lo >= r[0]-1e-9 && lo <= r[1]+1e-9 {
					in = true
				}
			}
			if !in {
				t.Errorf("%v bearing %v: longitude %v outside %v", c, brg, lo, b.lon)
			}
		}
	}
}

// destination is the point distKm from (lat, lon) along the initial bearing
// brg (degrees), with longitude normalized to [-180, 180].
func destination(lat, lon, brg, distKm float64) (float64, float64) {
	d := distKm / earthRadiusKm
	φ1, λ1, θ := toRad(lat), toRad(lon), toRad(brg)
	φ2 := math.Asin(math.Sin(φ1)*math.Cos(d) + math.Cos(φ1)*math.Sin(d)*math.Cos(θ))
	λ2 := λ1 + math.Atan2(math.Sin(θ)*math.Sin(d)*math.Cos(φ1), math.Cos(d)-math.Sin(φ1)*math.Sin(φ2))
	lon2 := math.Mod(λ2*180/math.Pi+540, 360) - 180
	return φ2 * 180 / math.Pi, lon2
}
