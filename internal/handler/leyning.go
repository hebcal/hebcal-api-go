package handler

import (
	"net/http"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/config"
	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/service/torahreading"
)

// leyning implements GET/HEAD /leyning?cfg=json: every Torah reading of
// date=, or of start= through end=, at most torahreading.MaxDays later, with
// the triennial cycle's unless triennial=off. Only i=on selects the schedule
// of Israel; i=1 does not.
//
// date= counts only when neither start= nor end= is given. The "date" in the
// body is when it was rendered; the readings depend on the URL alone, so that
// does not keep the answer from being cached and revalidated.
func (s *Server) leyning(w http.ResponseWriter, r *http.Request) {
	httpx.SetCORS(w)
	switch r.Method {
	case http.MethodOptions:
		httpx.CORSPreflight(w, "GET")
		return
	case http.MethodGet, http.MethodHead:
		// handled below
	default:
		httpx.MethodNotAllowed(w, r.Method, "GET, HEAD, OPTIONS")
		return
	}
	q := r.URL.Query()
	jsutil.TrimTrailingWhitespace(q)
	if q.Get("cfg") != "json" {
		httpx.WriteJSONError(w, model.BadRequest("Parameter cfg=json is required"))
		return
	}
	if !jsutil.QueryEmpty(q, "date") && jsutil.QueryEmpty(q, "start") && jsutil.QueryEmpty(q, "end") {
		q.Set("start", q.Get("date"))
		q.Set("end", q.Get("date"))
	}
	for _, param := range []string{"start", "end"} {
		if jsutil.QueryEmpty(q, param) {
			httpx.WriteJSONError(w, model.BadRequest("Parameter '%s' is required", param))
			return
		}
	}
	var days [2]model.GregDate
	for i, param := range []string{"start", "end"} {
		d, err := model.IsoDateStringToDate(q.Get(param))
		if err != nil {
			httpx.WriteJSONError(w, err)
			return
		}
		days[i] = d
	}
	etag := httpx.MakeETag(r, "")
	w.Header().Set("Cache-Control", httpx.CacheControl7Days)
	w.Header().Set("ETag", etag)
	if httpx.CheckFresh(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	il := q.Get("i") == "on"
	location := "Diaspora"
	if il {
		location = "Israel"
	}
	start, end := torahreading.Range(days[0], days[1])
	w.Header().Set("Content-Type", httpx.ContentTypeJSON)
	w.Write(jsutil.Marshal(jsutil.OrderedObj{
		{Key: "date", Val: jsutil.ISOString(time.Now())},
		{Key: "version", Val: config.APIVersion},
		{Key: "location", Val: location},
		{Key: "range", Val: jsutil.OrderedObj{
			{Key: "start", Val: start.String()},
			{Key: "end", Val: end.String()},
		}},
		{Key: "items", Val: torahreading.Items(start, end, il, q.Get("triennial") != "off")},
	}))
}
