package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/config"
)

func start(t *testing.T, dir string) (*app, *httptest.Server) {
	t.Helper()
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"DATA_DIR": filepath.Join(dir, "data"), "AUTH_MODE": "dev"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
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
		{"id":"op-000001","type":"add","items":[{"name":"milk","quantity":"1 l","category":"Supermarkt","buy_on":"2026-12-19"},{"name":"nutmeg"}]},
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
	var l struct {
		Open   []struct{ Category string }
		Bought []struct {
			Name, Category, Buy_on string
			Category_id            int
		}
	}
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	if len(l.Open) != 1 || l.Open[0].Category != "ohne Kategorie" || len(l.Bought) != 1 || l.Bought[0].Name != "milk" ||
		l.Bought[0].Category != "Supermarkt" || l.Bought[0].Category_id != 1 || l.Bought[0].Buy_on != "2026-12-19" {
		t.Errorf("list %s", b)
	}
	// The categories of the first migration are there.
	res, err = http.Get(srv.URL + "/api/v1/categories?language=en")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if b, _ = io.ReadAll(res.Body); !strings.Contains(string(b), `"furniture store"`) {
		t.Errorf("categories %s", b)
	}
}

func TestVersionDefault(t *testing.T) {
	if version != "dev" {
		t.Errorf("version %q", version)
	}
}

var update = flag.Bool("update", false, "rewrite the tools/list snapshot")

func connect(t *testing.T, a *app) *mcp.ClientSession {
	t.Helper()
	srv := httptest.NewServer(a.mcp)
	t.Cleanup(srv.Close)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: http.DefaultClient}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestToolsMatchSnapshot keeps api/mcp-tools.json, the API definition the lab
// catalog shows, equal to what tools/list returns.
func TestToolsMatchSnapshot(t *testing.T) {
	a, srv := start(t, t.TempDir())
	defer srv.Close()
	defer func() { _ = a.db.Close() }()
	res, err := connect(t, a).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(res.Tools, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("..", "..", "api", "mcp-tools.json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("tools/list differs from %s. If the change is intended, run\n\tgo test ./cmd/shopping -update\nand review the diff.", path)
	}
	if len(res.Tools) != 12 {
		t.Errorf("%d tools, ADR-0027 has eight, ADR-0029 four category tools", len(res.Tools))
	}
}

// The tools and the HTTP API work on the same data: items added by voice
// show in the API, what the phone ticked off is bought for the tools, and a
// category made by voice is known to both.
func TestToolsAndAPIShareTheList(t *testing.T) {
	a, srv := start(t, t.TempDir())
	defer srv.Close()
	defer func() { _ = a.db.Close() }()
	cs := connect(t, a)
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", tool, res, err)
		}
		return res.StructuredContent.(map[string]any)
	}
	out := call("save_category", map[string]any{"names": map[string]any{"de": []string{"Tierbedarf"}, "en": []string{"pet shop"}}})
	if out["outcome"] != "created" {
		t.Fatalf("save_category: %v", out)
	}
	out = call("add_items", map[string]any{"items": []map[string]any{
		{"name": "milk", "category": "Supermarkt", "buy_on": "2026-12-19"}, {"name": "butter", "category": "supermarket"}, {"name": "nutmeg"}, {"name": "leash", "category": "pet shop"}}})
	if out["changed"] != true || len(out["results"].([]any)) != 4 {
		t.Fatalf("add: %v", out)
	}
	got := post(t, srv.URL+"/api/v1/sync", `{"operations":[{"id":"op-000001","type":"check","names":["butter"]}]}`)
	if !strings.Contains(got, `"outcome":"checked"`) || !strings.Contains(got, `"Tierbedarf"`) {
		t.Fatalf("sync: %s", got)
	}
	listed := call("list_items", map[string]any{"include_bought": true, "language": "en"})
	if len(listed["open"].([]any)) != 3 || len(listed["bought"].([]any)) != 1 {
		t.Errorf("list: %v", listed)
	}
	if out := call("check_items", map[string]any{"names": []string{"mil", "bread"}}); out["changed"] != true {
		t.Errorf("check: %v", out)
	}
	if out := call("clear_bought", map[string]any{}); len(out["cleared"].([]any)) != 2 {
		t.Errorf("clear: %v", out)
	}
}

// The same port serves the web app and the API, and the app's files do not
// shadow the API.
func TestWebAppAndAPIOnOnePort(t *testing.T) {
	a, srv := start(t, t.TempDir())
	defer srv.Close()
	defer func() { _ = a.db.Close() }()
	for path, want := range map[string]string{"/": "<title>Shopping</title>", "/sw.js": "shopping-", "/api/v1/list": `"open"`, "/healthz": "ok"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(b), want) {
			t.Errorf("%s: %d %.80s", path, res.StatusCode, b)
		}
	}
	if res, err := http.Get(srv.URL + "/api/v1/nothing"); err != nil || res.StatusCode != 404 {
		t.Errorf("unknown API path: %v %v", res, err)
	}
}
