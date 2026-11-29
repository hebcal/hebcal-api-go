package handler

import (
	"net/http"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/download"
	"github.com/hebcal/hebcal-api-go/internal/service/hebcalapi"
)

// cacheControl9Hours is the Cache-Control of a calendar for "this year",
// which changes when the year does.
const cacheControl9Hours = "public, max-age=32400, s-maxage=32400"

// hebcal implements GET /hebcal (cfg=json only): a calendar as classic-API
// items.
func (s *Server) hebcal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	httpx.SetCORS(w)
	switch r.Method {
	case http.MethodOptions:
		httpx.CORSPreflight(w, "GET")
		return
	case http.MethodGet, http.MethodHead:
	default:
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD, OPTIONS")
		return
	}
	w.Header().Set("Content-Type", httpx.ContentTypeJSON)
	if q.Get("cfg") != "json" {
		writeUnsupportedCfg(w, r, "Only cfg=json is supported by this endpoint")
		return
	}
	if s.DB == nil {
		httpx.WriteJSONError(w, dbUnavailable())
		return
	}
	now := model.NowNewYork()
	req, err := hebcalapi.Parse(q, s.DB, now)
	if err != nil {
		httpx.WriteJSONError(w, err)
		return
	}
	if req.LongCache() {
		w.Header().Set("Cache-Control", httpx.CacheControl7Days)
	} else {
		w.Header().Set("Cache-Control", cacheControl9Hours)
	}
	// A calendar for "this year" depends on the date as well as the URL.
	etagExtra := ""
	if !req.LongCache() {
		etagExtra = "year=" + now.Format("2006-01-02")
	}
	etag := httpx.MakeETag(r, etagExtra)
	w.Header().Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	events, err := req.Generate()
	if err != nil {
		httpx.WriteJSONError(w, err)
		return
	}
	var learning []readings.Item
	if len(req.Fallback) > 0 {
		start, end := req.LearningRange()
		learning, err = download.NewLearningFetcher(s.Readings).FetchItems(r.Context(), req.Fallback, req.LG, start, end)
		if err != nil {
			s.Logger.Warn("learning lookup failed: " + err.Error())
			httpx.WriteJSONError(w, model.Unavailable("Daily learning service is not available"))
			return
		}
	}
	var leyning map[string][]readings.Item
	if req.Leyning {
		if start, end, ok := hebcalapi.LeyningRange(events); ok {
			leyning, err = s.Readings.Leyning(r.Context(), start, end, req.Opts.IL)
			if err != nil {
				s.Logger.Warn("leyning lookup failed: " + err.Error())
				httpx.WriteJSONError(w, model.Unavailable("Torah reading service is not available"))
				return
			}
		}
	}
	writeShabbatBody(w, q, hebcalapi.Response(req, events, learning, leyning, time.Now()))
}
