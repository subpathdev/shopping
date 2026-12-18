// Package webapp serves the web app of the shopping list: a small installable
// page (PWA) that keeps the list and its queue of changes on the phone, so it
// works without signal and syncs through the HTTP API later. The files are
// embedded; there is no build step.
package webapp

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"
)

//go:embed static
var assets embed.FS

// contentSecurityPolicy lets the page load only its own files and talk only to
// its own service.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
	"connect-src 'self'; manifest-src 'self'; worker-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Handler serves the app at its root. sw.js gets a cache name made from a hash
// of all files, so a changed file means a new cache on the phone.
func Handler() (http.Handler, error) {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, err
	}
	build, err := buildID(static)
	if err != nil {
		return nil, err
	}
	sw, err := fs.ReadFile(static, "sw.js")
	if err != nil {
		return nil, err
	}
	sw = bytes.ReplaceAll(sw, []byte("__BUILD__"), []byte(build))
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// The service worker decides what is cached; the browser must always
		// ask for the files, and for sw.js above all.
		h.Set("Cache-Control", "no-cache")
		if r.Method == http.MethodGet && path.Clean(r.URL.Path) == "/sw.js" {
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			_, _ = w.Write(sw)
			return
		}
		// An invite link opens the app, which reads the code from the address.
		if strings.HasPrefix(r.URL.Path, "/invite/") {
			r.URL.Path = "/"
		}
		if path.Ext(r.URL.Path) == ".webmanifest" {
			h.Set("Content-Type", "application/manifest+json")
		}
		files.ServeHTTP(w, r)
	}), nil
}

// buildID is a short hash of the names and contents of all files.
func buildID(fsys fs.FS) (string, error) {
	var names []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, p)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			return "", err
		}
		h.Write([]byte(n + "\x00"))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}
