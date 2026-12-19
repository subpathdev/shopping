package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/shopping/shoppingtest"
)

// failing is a store whose calls all fail.
type failing struct{ shopping.OnceList }

var errDisk = errors.New("disk /secret/path is full")

func (failing) Load(context.Context) (shopping.Shop, error) { return nil, errDisk }
func (failing) Update(context.Context, func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, error) {
	return nil, errDisk
}

func (failing) UpdateOnce(context.Context, shopping.OpID, func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	return nil, false, errDisk
}

func newHandler(store shopping.OnceList) http.Handler {
	clock := shoppingtest.NewClock(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	set := shopping.Settings{}
	h := New(shopping.NewService(store, clock, set), shopping.NewSync(store, clock, set), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	// The tests are signed in as the first test member, unless they say so.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Anonymous") == "" {
			r = r.WithContext(shoppingtest.Context(r.Context()))
		}
		h.ServeHTTP(w, r)
	})
}

func do(t *testing.T, h http.Handler, method, target, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 && strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, target, err, rec.Body)
		}
	}
	return rec.Code, out
}

func arr(v any) []any                { a, _ := v.([]any); return a }
func obj(v any) map[string]any       { m, _ := v.(map[string]any); return m }
func at(v any, i int) map[string]any { return obj(arr(v)[i]) }

func TestSyncAndList(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	queue := `{"operations":[
		{"id":"op-000001","type":"add","items":[{"name":"milk","quantity":"1 l","category":"Aldi","buy_on":"2026-12-19"},{"name":"salt"},{"name":"tape","category":"Tankstelle"}]},
		{"id":"op-000002","type":"check","names":["salt","bread"]},
		{"id":"op-000003","type":"add","items":[{"name":"milk"}]}]}`
	code, out := do(t, h, "POST", "/api/v1/sync?language=en", queue)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	results := arr(out["results"])
	if len(results) != 3 {
		t.Fatalf("results %v", results)
	}
	first := at(results, 0)
	added := arr(first["added"])
	if first["status"] != "applied" || first["changed"] != true || len(added) != 3 {
		t.Errorf("first %v", first)
	}
	milk := obj(at(added, 0)["item"])
	if milk["category"] != "Supermarkt" || milk["category_id"] != float64(1) || milk["buy_on"] != "2026-12-19" || milk["quantity"] != "1 l" {
		t.Errorf("milk %v", milk)
	}
	if at(added, 2)["unknown_category"] != "Tankstelle" || obj(at(added, 2)["item"])["category_id"] != nil {
		t.Errorf("tape %v", at(added, 2))
	}
	matched := arr(at(results, 1)["matched"])
	if at(matched, 0)["outcome"] != "checked" || at(matched, 1)["outcome"] != "not_found" {
		t.Errorf("matched %v", matched)
	}
	if at(arr(at(results, 2)["added"]), 0)["outcome"] != "already_listed" {
		t.Errorf("third %v", results[2])
	}
	l := obj(out["list"])
	if l["language"] != "en" || l["today"] != "2026-12-17" || len(arr(l["open"])) != 2 || len(arr(l["bought"])) != 1 {
		t.Errorf("list %v", l)
	}
	if g := at(l["open"], 0); g["category"] != "supermarket" || g["category_id"] != float64(1) {
		t.Errorf("group %v", g)
	}
	if g := at(l["open"], 1); g["category"] != "no category yet" || g["category_id"] != nil {
		t.Errorf("group without category %v", g)
	}

	// The same queue again, as after a lost answer: every operation is a duplicate.
	_, again := do(t, h, "POST", "/api/v1/sync", queue)
	for _, r := range arr(again["results"]) {
		if obj(r)["status"] != "duplicate" {
			t.Errorf("replay %v", r)
		}
	}

	code, listed := do(t, h, "GET", "/api/v1/list?include_bought=true&category=Rewe&on_or_before=2026-12-19", "")
	if code != 200 || listed["language"] != "de" || at(listed["open"], 0)["category"] != "Supermarkt" || len(arr(listed["bought"])) != 0 {
		t.Errorf("list %d %v", code, listed)
	}
	code, listed = do(t, h, "GET", "/api/v1/list?on_or_before=2026-12-18", "")
	if code != 200 || len(arr(listed["open"])) != 1 || at(listed["open"], 0)["category"] != "ohne Kategorie" {
		t.Errorf("due by the 18th %d %v", code, listed)
	}
	if code, _ := do(t, h, "GET", "/healthz", ""); code != 200 {
		t.Errorf("healthz %d", code)
	}
}

func TestCategories(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	code, out := do(t, h, "GET", "/api/v1/categories?language=en", "")
	cats := arr(out["categories"])
	if code != 200 || len(cats) != 5 || at(cats, 2)["name"] != "furniture store" || at(cats, 2)["id"] != float64(3) || arr(at(cats, 2)["aliases"])[0] != "Ikea" {
		t.Fatalf("%d %v", code, out)
	}
	_, out = do(t, h, "GET", "/api/v1/categories", "")
	if at(out["categories"], 0)["name"] != "Supermarkt" || at(out["categories"], 0)["language"] != "de" {
		t.Errorf("default language: %v", out)
	}
	if code, out := do(t, h, "GET", "/api/v1/categories?language=german", ""); code != 400 || out["error"] == nil {
		t.Errorf("bad language: %d %v", code, out)
	}
}

func TestRejectedOperationDoesNotStopTheQueue(t *testing.T) {
	code, out := do(t, newHandler(shoppingtest.Seeded()), "POST", "/api/v1/sync", `{"operations":[
		{"id":"op-000001","type":"check","names":[]},
		{"id":"op-000002","type":"clear","category":"Tankstelle"},
		{"id":"op-000003","type":"add","items":[{"name":"milk"}]}]}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	r := arr(out["results"])
	if at(r, 0)["status"] != "rejected" || at(r, 0)["error"] == nil || at(r, 1)["status"] != "rejected" || at(r, 2)["status"] != "applied" {
		t.Errorf("results %v", r)
	}
}

func TestBadRequests(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	for name, body := range map[string]string{
		"not json":     `{`,
		"no body":      ``,
		"unknown type": `{"operations":[{"id":"op-000001","type":"buy"}]}`,
		"bad id":       `{"operations":[{"id":"x","type":"clear"}]}`,
		"empty name":   `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"  "}]}]}`,
		"bad date":     `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk","buy_on":"19.12.2026"}]}]}`,
		"bad category": `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk","category":"0"}]}]}`,
		"no operation": `{"operations":[]}`,
	} {
		code, out := do(t, h, "POST", "/api/v1/sync", body)
		if code != 400 || out["error"] == nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if code, out := do(t, h, "POST", "/api/v1/sync?language=x", `{"operations":[{"id":"op-000001","type":"clear"}]}`); code != 400 {
		t.Errorf("bad language: %d %v", code, out)
	}
	for _, target := range []string{"/api/v1/list?category=Tankstelle", "/api/v1/list?on_or_before=soon", "/api/v1/list?language=%23", "/api/v1/list?category=0"} {
		if code, out := do(t, h, "GET", target, ""); code != 400 || out["error"] == nil {
			t.Errorf("%s: %d %v", target, code, out)
		}
	}
	if code, _ := do(t, h, "POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"clear"}],"pad":"`+strings.Repeat("x", maxBody)+`"}`); code != 400 {
		t.Errorf("too large body: %d", code)
	}
}

// What the caller can't act on is logged and hidden.
func TestStorageErrorsAreHidden(t *testing.T) {
	h := newHandler(failing{})
	for _, c := range []struct{ method, target, body string }{
		{"GET", "/api/v1/list", ""},
		{"GET", "/api/v1/categories", ""},
		{"POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"clear"}]}`},
	} {
		code, out := do(t, h, c.method, c.target, c.body)
		msg, _ := out["error"].(string)
		if code != 500 || strings.Contains(msg, "secret") || !strings.Contains(msg, "try again later") {
			t.Errorf("%s: %d %v", c.target, code, out)
		}
	}
}

func TestUncheckOperationPutsAnItemBack(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	code, out := do(t, h, "POST", "/api/v1/sync", `{"operations":[
		{"id":"op-000001","type":"add","items":[{"name":"milk","quantity":"2"}]},
		{"id":"op-000002","type":"check","names":["milk"]},
		{"id":"op-000003","type":"uncheck","names":["milk"]},
		{"id":"op-000004","type":"uncheck","names":["milk"]}]}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	r := arr(out["results"])
	if at(r, 2)["status"] != "applied" || at(r, 2)["changed"] != true || at(r, 3)["changed"] != false {
		t.Errorf("results %v", r)
	}
	code, out = do(t, h, "GET", "/api/v1/list?include_bought=true", "")
	if code != 200 || len(arr(out["bought"])) != 0 || len(arr(out["open"])) != 1 {
		t.Errorf("list %d %v", code, out)
	}
}

func TestWritesMustBeSameOriginJSON(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	body := `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk"}]}]}`
	send := func(header map[string]string) int {
		req := httptest.NewRequest("POST", "/api/v1/sync", strings.NewReader(body))
		req.Host = "shopping.example"
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	json := map[string]string{"Content-Type": "application/json"}
	for name, c := range map[string]struct {
		header map[string]string
		want   int
	}{
		"plain text":       {map[string]string{"Content-Type": "text/plain"}, 415},
		"no type":          {nil, 415},
		"json":             {json, 200},
		"json with param":  {map[string]string{"Content-Type": "application/json; charset=utf-8"}, 200},
		"same origin":      {map[string]string{"Content-Type": "application/json", "Origin": "https://shopping.example", "Sec-Fetch-Site": "same-origin"}, 200},
		"other origin":     {map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, 403},
		"cross-site fetch": {map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, 403},
		"proxied host":     {map[string]string{"Content-Type": "application/json", "Origin": "https://public.example", "X-Forwarded-Host": "public.example"}, 200},
	} {
		if got := send(c.header); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestNoCallerNoAccess(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	for _, c := range []struct{ method, target, body string }{
		{"GET", "/api/v1/list", ""},
		{"GET", "/api/v1/categories", ""},
		{"POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk"}]}]}`},
	} {
		req := httptest.NewRequest(c.method, c.target, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Anonymous", "1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Errorf("%s %s: %d %s", c.method, c.target, rec.Code, rec.Body)
		}
	}
}

func TestUpdateAndOrderOverTheWire(t *testing.T) {
	h := newHandler(shoppingtest.Seeded())
	code, out := do(t, h, "POST", "/api/v1/sync", `{"operations":[
		{"id":"op-000001","type":"add","items":[{"name":"milk"},{"name":"bread"},{"name":"butter"}]},
		{"id":"op-000002","type":"order","names":["butter","milk","bread"]},
		{"id":"op-000003","type":"update","names":["milk","bread"],"changes":{"buy_on":"2026-12-20","quantity":"2"}},
		{"id":"op-000004","type":"update","names":["milk"],"changes":{}}]}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	r := arr(out["results"])
	for i, want := range []string{"applied", "applied", "applied", "rejected"} {
		if at(r, i)["status"] != want {
			t.Errorf("operation %d: %v", i+1, at(r, i))
		}
	}
	// A date that is no date is a 400 that names the operation, as for add.
	if code, out := do(t, h, "POST", "/api/v1/sync", `{"operations":[{"id":"op-000009","type":"update","names":["bread"],"changes":{"buy_on":"soon"}}]}`); code != 400 || !strings.HasPrefix(out["error"].(string), "operation 1:") {
		t.Errorf("bad date: %d %v", code, out)
	}
	if m := arr(at(r, 1)["matched"]); at(m, 0)["outcome"] != "ordered" {
		t.Errorf("order outcome: %v", at(r, 1))
	}
	list, _ := out["list"].(map[string]any)
	items := arr(at(arr(list["open"]), 0)["items"])
	var names []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		str := func(k string) string { v, _ := m[k].(string); return v }
		names = append(names, str("name")+"/"+str("buy_on")+"/"+str("quantity"))
	}
	if got := strings.Join(names, ","); got != "butter//,milk/2026-12-20/2,bread/2026-12-20/2" {
		t.Errorf("list: %s", got)
	}
}
