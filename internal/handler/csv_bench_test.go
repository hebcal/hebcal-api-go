package handler

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/hebcal/hebcal-api-go/internal/logger"
	pb "github.com/hebcal/hebcal-api-go/pkg/downloadpb"
	"github.com/hebcal/hebcal-api-go/pkg/geodb"
)

// BenchmarkCSVDownload measures a whole CSV download through the router, for
// the shape of request that dominates the access log's slow CSV lines: the
// website form's defaults (all holidays, candle-lighting, sedrot), which
// NumYears turns into four years of rows. The payloads are real /v4/ URLs
// with the location swapped for New York, which the test database has.
//
//	go test -tags sqlite_fts5,sqlite_math_functions -run XXX -bench CSVDownload \
//	    -cpuprofile cpu.out -memprofile mem.out ./internal/handler/
func BenchmarkCSVDownload(b *testing.B) {
	app := New(logger.NewWriter(io.Discard, "test"))
	db, err := geodb.New("testdata/zips.sqlite3", "testdata/geonames.sqlite3")
	if err != nil {
		b.Skipf("opening geo databases: %v", err)
	}
	b.Cleanup(func() { db.Close() })
	app.CSV.Geo = db
	h := app.Routes()

	for _, tc := range []struct{ name, data string }{
		{"hebrew-year", "CAEQARgBIAEoATABQAFIAVABWOn0TGChLXgSiAEB"},
		{"gregorian-year", "CAEQARgBIAEoATABQAFQAVjTtvwBYPMPeBKIAQE"},
		{"euro", "CAEQARgBIAEoATABQAFQAVixocEBYOUPeBKIAQHYAQE"},
	} {
		path := benchCSVPath(b, tc.data, 5128581)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				req := httptest.NewRequest(http.MethodGet, path, nil)
				req.Host = "download.hebcal.com"
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					b.Fatalf("status %d: %s", w.Code, w.Body.String())
				}
			}
		})
	}
}

// benchCSVPath re-encodes a /v4/ payload with its location replaced.
func benchCSVPath(b *testing.B, data string, geonameid int32) string {
	b.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		b.Fatal(err)
	}
	var msg pb.Download
	if err := proto.Unmarshal(raw, &msg); err != nil {
		b.Fatal(err)
	}
	msg.Geonameid = geonameid
	out, err := proto.Marshal(&msg)
	if err != nil {
		b.Fatal(err)
	}
	return "/v4/" + base64.RawURLEncoding.EncodeToString(out) + "/hebcal.csv"
}
