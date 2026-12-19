package auth

import (
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// WriteGuard refuses writes that a web page of another site could make: a write
// must be JSON, which a cross-site form or a "simple" fetch cannot send
// without a preflight, and must not come from another origin. It closes the
// cross-site write of the review of 2026-12-17 (finding 1). Reads pass.
func WriteGuard(next http.Handler) http.Handler { return guard(next, true) }

// OriginGuard is WriteGuard without the demand for a JSON body, for a write
// that has no body, like signing out: it still refuses cross-site requests.
func OriginGuard(next http.Handler) http.Handler { return guard(next, false) }

func guard(next http.Handler, needJSON bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "same-origin", "none":
		default:
			WriteJSONError(w, http.StatusForbidden, "cross-site writes are not allowed")
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r) {
			WriteJSONError(w, http.StatusForbidden, "cross-site writes are not allowed")
			return
		}
		// A DELETE has no body, and a cross-site one needs a preflight anyway.
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); needJSON && r.Method != http.MethodDelete && (err != nil || mt != "application/json") {
			WriteJSONError(w, http.StatusUnsupportedMediaType, "send the body as application/json")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin reports whether the Origin header names the host the request
// was sent to (or, behind a proxy, the host it forwarded).
func sameOrigin(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	fh := r.Header.Get("X-Forwarded-Host")
	return fh != "" && strings.EqualFold(u.Host, fh)
}
