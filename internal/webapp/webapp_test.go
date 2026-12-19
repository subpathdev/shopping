package webapp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestServesTheApp(t *testing.T) {
	h, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
	for target, wantType := range map[string]string{
		"/":                            "text/html",
		"/app.js":                      "text/javascript",
		"/state.js":                    "text/javascript",
		"/style.css":                   "text/css",
		"/manifest.webmanifest":        "application/manifest+json",
		"/icons/icon.svg":              "image/svg+xml",
		"/icons/icon-192.png":          "image/png",
		"/icons/icon-512.png":          "image/png",
		"/icons/icon-maskable-512.png": "image/png",
	} {
		rec := get(t, h, target)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), wantType) || rec.Body.Len() == 0 {
			t.Errorf("%s: %d %q", target, rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Content-Security-Policy") != contentSecurityPolicy || rec.Header().Get("Cache-Control") != "no-cache" ||
			rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", target, rec.Header())
		}
	}
	if rec := get(t, h, "/nothing.js"); rec.Code != 404 {
		t.Errorf("unknown file: %d", rec.Code)
	}
}

func TestServiceWorkerGetsABuildName(t *testing.T) {
	h, _ := Handler()
	rec := get(t, h, "/sw.js")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("sw.js: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !regexp.MustCompile(`CACHE = 'shopping-[0-9a-f]{12}'`).MatchString(rec.Body.String()) || strings.Contains(rec.Body.String(), "__BUILD__") {
		t.Errorf("cache name: %s", rec.Body.String()[:200])
	}
}

// Every file the service worker caches has to exist, or installing it fails
// and the app is not available offline.
func TestShellFilesExist(t *testing.T) {
	src, err := os.ReadFile("static/sw.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)const SHELL = \[(.*?)\];`).FindStringSubmatch(string(src))
	if m == nil {
		t.Fatal("no SHELL list")
	}
	h, _ := Handler()
	files := regexp.MustCompile(`'(/[^']*)'`).FindAllStringSubmatch(m[1], -1)
	if len(files) < 5 {
		t.Fatalf("shell %v", files)
	}
	for _, f := range files {
		if rec := get(t, h, f[1]); rec.Code != 200 {
			t.Errorf("%s: %d", f[1], rec.Code)
		}
	}
}

// The page must work under its own content security policy: no inline script
// or style, which the policy would block.
func TestNoInlineCode(t *testing.T) {
	h, _ := Handler()
	html := get(t, h, "/").Body.String()
	for _, bad := range []string{"<style", " style=", " onclick=", "javascript:"} {
		if strings.Contains(html, bad) {
			t.Errorf("index.html contains %q", bad)
		}
	}
	for _, tag := range regexp.MustCompile(`<script[^>]*>`).FindAllString(html, -1) {
		if !strings.Contains(tag, "src=") {
			t.Errorf("inline script %q", tag)
		}
	}
}

// The service worker must never keep API answers (the list is not for a
// cache that outlives a sign-out), and the page itself holds no data.
func TestNoApiDataInTheCaches(t *testing.T) {
	src, err := os.ReadFile("static/sw.js")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`url\.pathname\.startsWith\('/api/'\)`).Match(src) {
		t.Error("sw.js does not leave /api/ alone")
	}
	for _, p := range regexp.MustCompile(`'(/[^']*)'`).FindAllStringSubmatch(regexp.MustCompile(`(?s)const SHELL = \[(.*?)\];`).FindStringSubmatch(string(src))[1], -1) {
		if strings.HasPrefix(p[1], "/api/") || strings.HasPrefix(p[1], "/auth/") {
			t.Errorf("the shell caches %s", p[1])
		}
	}
	html, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?i)<li[ >]|data-name|__INITIAL|application/json`).Match(html) {
		t.Error("the HTML shell holds data")
	}
}
