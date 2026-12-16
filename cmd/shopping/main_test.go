package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subpathdev/shopping/internal/config"
)

func start(t *testing.T, dir string) (*app, *httptest.Server) {
	t.Helper()
	cfg := config.Load(func(k string) string {
		return map[string]string{"DATA_DIR": filepath.Join(dir, "data")}[k]
	})
	a, err := newApp(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return a, httptest.NewServer(a.api)
}

func post(t *testing.T, url, body string) string {
	t.Helper()
	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	return string(b)
}

// The whole service on a real database file: a queue is applied, survives a
// restart, and sending it again changes nothing.
func TestServiceEndToEnd(t *testing.T) {
	dir := t.TempDir()
	queue := `{"operations":[
		{"id":"op-000001","type":"add","items":[{"name":"milk","quantity":"1 l","category":"Dairy"},{"name":"nutmeg"}]},
		{"id":"op-000002","type":"check","names":["milk"]}]}`
	a, srv := start(t, dir)
	if got := post(t, srv.URL+"/api/v1/sync", queue); !strings.Contains(got, `"status":"applied"`) || !strings.Contains(got, `"nutmeg"`) {
		t.Errorf("sync: %s", got)
	}
	srv.Close()
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}

	a, srv = start(t, dir)
	defer srv.Close()
	defer func() { _ = a.db.Close() }()
	got := post(t, srv.URL+"/api/v1/sync", queue)
	if strings.Count(got, `"status":"duplicate"`) != 2 {
		t.Errorf("replay after restart: %s", got)
	}
	res, err := http.Get(srv.URL + "/api/v1/list?include_bought=true")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if want := `{"bought":[{"name":"milk","quantity":"1 l"}],"open":[{"category":"Other","items":[{"name":"nutmeg"}]}]}`; strings.TrimSpace(string(b)) != want {
		t.Errorf("list %s\nwant %s", b, want)
	}
}

func TestVersionDefault(t *testing.T) {
	if version != "dev" {
		t.Errorf("version %q", version)
	}
}
