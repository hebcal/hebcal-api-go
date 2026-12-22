package httpx

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
)

// ContentTypeHTML is the content type of the full HTML pages.
const ContentTypeHTML = "text/html; charset=utf-8"

// NewNonce returns a fresh random value for a Content-Security-Policy nonce
// and the script tags that carry it.
func NewNonce() string {
	var buf [9]byte
	rand.Read(buf[:])
	return base64.RawURLEncoding.EncodeToString(buf[:])
}

// SetHTMLSecurity sets the Content-Security-Policy of an HTML page, whose
// scripts carry the nonce the policy names, and turns off the obsolete XSS
// filter the policy replaces.
func SetHTMLSecurity(w http.ResponseWriter, csp string) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-XSS-Protection", "0")
}
