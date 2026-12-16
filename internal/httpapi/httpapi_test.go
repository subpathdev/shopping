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

	"github.com/subpathdev/shopping/internal/shopping"
)

// memList is a shopping.OnceList in memory.
type memList struct {
	list shopping.List
	seen map[shopping.OpID]bool
	err  error // fails every call
}

func (m *memList) Load(context.Context) (shopping.List, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.list == nil {
		return shopping.EmptyList(), nil
	}
	return m.list, nil
}

func (m *memList) Update(ctx context.Context, change func(shopping.List) (shopping.List, error)) error {
	cur, err := m.Load(ctx)
	if err != nil {
		return err
	}
	next, err := change(cur)
	if err != nil {
		return err
	}
	m.list = next
	return nil
}

func (m *memList) UpdateOnce(ctx context.Context, id shopping.OpID, change func(shopping.List) (shopping.List, error)) (bool, error) {
	if m.seen[id] {
		return false, nil
	}
	if m.seen == nil {
		m.seen = map[shopping.OpID]bool{}
	}
	m.seen[id] = true
	return true, m.Update(ctx, change)
}

func newHandler(m *memList) http.Handler {
	return New(shopping.NewService(m), shopping.NewSync(m), slog.New(slog.NewTextHandler(io.Discard, nil)))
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

func TestSyncAndList(t *testing.T) {
	h := newHandler(&memList{})
	queue := `{"operations":[
		{"id":"op-000001","type":"add","items":[{"name":"milk","quantity":"1 l","category":"Dairy"},{"name":"salt"}]},
		{"id":"op-000002","type":"check","names":["salt","bread"]},
		{"id":"op-000003","type":"add","items":[{"name":"milk"}]}]}`
	code, out := do(t, h, "POST", "/api/v1/sync", queue)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	results := out["results"].([]any)
	if len(results) != 3 {
		t.Fatalf("results %v", results)
	}
	first := results[0].(map[string]any)
	if first["status"] != "applied" || first["changed"] != true || len(first["added"].([]any)) != 2 {
		t.Errorf("first %v", first)
	}
	matched := results[1].(map[string]any)["matched"].([]any)
	if matched[0].(map[string]any)["outcome"] != "checked" || matched[1].(map[string]any)["outcome"] != "not_found" {
		t.Errorf("matched %v", matched)
	}
	if results[2].(map[string]any)["added"].([]any)[0].(map[string]any)["outcome"] != "already_listed" {
		t.Errorf("third %v", results[2])
	}
	l := out["list"].(map[string]any)
	if len(l["open"].([]any)) != 1 || len(l["bought"].([]any)) != 1 {
		t.Errorf("list %v", l)
	}

	// The same queue again, as after a lost answer: every operation is a duplicate.
	_, again := do(t, h, "POST", "/api/v1/sync", queue)
	for _, r := range again["results"].([]any) {
		if r.(map[string]any)["status"] != "duplicate" {
			t.Errorf("replay %v", r)
		}
	}

	code, listed := do(t, h, "GET", "/api/v1/list?include_bought=true&category=dairy", "")
	if code != 200 || len(listed["open"].([]any)) != 1 || len(listed["bought"].([]any)) != 1 {
		t.Errorf("list %d %v", code, listed)
	}
	code, listed = do(t, h, "GET", "/api/v1/list?category=drinks", "")
	if code != 200 || len(listed["open"].([]any)) != 0 || listed["bought"] != nil {
		t.Errorf("other category %d %v", code, listed)
	}
	if code, _ := do(t, h, "GET", "/healthz", ""); code != 200 {
		t.Errorf("healthz %d", code)
	}
}

func TestRejectedOperationDoesNotStopTheQueue(t *testing.T) {
	m := &memList{}
	code, out := do(t, newHandler(m), "POST", "/api/v1/sync", `{"operations":[
		{"id":"op-000001","type":"check","names":[]},
		{"id":"op-000002","type":"add","items":[{"name":"milk"}]}]}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	r := out["results"].([]any)
	if r[0].(map[string]any)["status"] != "rejected" || r[0].(map[string]any)["error"] == nil || r[1].(map[string]any)["status"] != "applied" {
		t.Errorf("results %v", r)
	}
}

func TestBadRequests(t *testing.T) {
	h := newHandler(&memList{})
	for name, body := range map[string]string{
		"not json":     `{`,
		"no body":      ``,
		"unknown type": `{"operations":[{"id":"op-000001","type":"buy"}]}`,
		"bad id":       `{"operations":[{"id":"x","type":"clear"}]}`,
		"bad name":     `{"operations":[{"id":"op-000001","type":"add","items":[{"name":"milk (1 l)"}]}]}`,
		"no operation": `{"operations":[]}`,
		"checkbox":     `{"operations":[{"id":"op-000001","type":"check","names":["[ ] x"]}]}`,
	} {
		code, out := do(t, h, "POST", "/api/v1/sync", body)
		if code != 400 || out["error"] == nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if code, out := do(t, h, "GET", "/api/v1/list?category=%23x", ""); code != 400 || out["error"] == nil {
		t.Errorf("bad category: %d %v", code, out)
	}
	if code, _ := do(t, h, "POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"clear"}],"pad":"`+strings.Repeat("x", maxBody)+`"}`); code != 400 {
		t.Errorf("too large body: %d", code)
	}
}

// What the caller can't act on is logged and hidden.
func TestStorageErrorsAreHidden(t *testing.T) {
	h := newHandler(&memList{err: errors.New("disk /secret/path is full")})
	for _, c := range []struct{ method, target, body string }{
		{"GET", "/api/v1/list", ""},
		{"POST", "/api/v1/sync", `{"operations":[{"id":"op-000001","type":"clear"}]}`},
	} {
		code, out := do(t, h, c.method, c.target, c.body)
		if code != 500 || strings.Contains(out["error"].(string), "secret") || !strings.Contains(out["error"].(string), "try again later") {
			t.Errorf("%s: %d %v", c.target, code, out)
		}
	}
}
