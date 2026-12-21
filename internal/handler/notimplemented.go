package handler

import (
	"net"
	"net/http"
	"strings"

	"github.com/hebcal/hebcal-api-go/internal/httpx"
	"github.com/hebcal/hebcal-api-go/internal/model"
)

// downloadHost is the vhost that serves calendar downloads and feeds. The
// JSON APIs belong to www.hebcal.com, but Varnish sends all of
// download.hebcal.com here, so crawlers and probes reach /shabbat and
// /converter on it too.
const downloadHost = "download.hebcal.com"

// isDownloadHost reports whether r was addressed to download.hebcal.com,
// ignoring case and any port.
func isDownloadHost(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.EqualFold(strings.TrimSuffix(host, "."), downloadHost)
}

// writeUnsupportedCfg answers a JSON API request whose cfg this service does
// not implement: 501 on www.hebcal.com, but 421 Misdirected Request on
// download.hebcal.com, where the API is not offered at all and the request
// was sent to the wrong host.
//
// A query string glued onto the path with & instead of ?
// (/hebcal&v=1&cfg=json, /shabbat/fridge.cgi&city=Whistler) leaves the
// request with no query and so no cfg, and always ends up here; it is a
// malformed URL, so it is answered 400 on either host.
func writeUnsupportedCfg(w http.ResponseWriter, r *http.Request, message string) {
	if r.URL.RawQuery == "" && strings.Contains(r.URL.Path, "&") {
		httpx.WriteJSONError(w, model.BadRequest("Malformed URL: query string must begin with ?, not &"))
		return
	}
	w.Header().Set("Content-Type", httpx.ContentTypeJSON)
	if isDownloadHost(r) {
		w.WriteHeader(http.StatusMisdirectedRequest)
		w.Write(httpx.JSONErrorBody(r.URL.Path + " is not served from " + downloadHost))
		return
	}
	w.WriteHeader(http.StatusNotImplemented)
	w.Write(httpx.JSONErrorBody(message))
}
