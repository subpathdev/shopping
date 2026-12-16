package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/shopping"
)

// failingShopping fails every call with err.
type failingShopping struct{ err error }

func (f failingShopping) Add(context.Context, shopping.NewItems) (shopping.AddResult, error) {
	return shopping.AddResult{}, f.err
}
func (f failingShopping) List(context.Context, shopping.ListQuery) (shopping.Listing, error) {
	return shopping.Listing{}, f.err
}
func (f failingShopping) Check(context.Context, shopping.ByName) (shopping.MatchResult, error) {
	return shopping.MatchResult{}, f.err
}
func (f failingShopping) Remove(context.Context, shopping.ByName) (shopping.MatchResult, error) {
	return shopping.MatchResult{}, f.err
}
func (f failingShopping) ClearChecked(context.Context) (shopping.Cleared, error) {
	return shopping.Cleared{}, f.err
}

// recordingShopping keeps the last input of each call and answers with the
// real use cases' types.
type recordingShopping struct {
	added   shopping.NewItems
	query   shopping.ListQuery
	checked shopping.ByName
	removed shopping.ByName
	cleared int
}

func (r *recordingShopping) Add(_ context.Context, a shopping.NewItems) (shopping.AddResult, error) {
	r.added = a
	return shopping.AddResult{Entries: []shopping.AddEntry{{Item: a.Items[0]}}}, nil
}
func (r *recordingShopping) List(_ context.Context, q shopping.ListQuery) (shopping.Listing, error) {
	r.query = q
	return shopping.Listing{}, nil
}
func (r *recordingShopping) Check(_ context.Context, m shopping.ByName) (shopping.MatchResult, error) {
	r.checked = m
	return shopping.MatchResult{}, nil
}
func (r *recordingShopping) Remove(_ context.Context, m shopping.ByName) (shopping.MatchResult, error) {
	r.removed = m
	return shopping.MatchResult{}, nil
}
func (r *recordingShopping) ClearChecked(context.Context) (shopping.Cleared, error) {
	r.cleared++
	return shopping.Cleared{}, nil
}

func shoppingSession(t *testing.T, s shopping.Service) func(tool string, args map[string]any) (*mcp.CallToolResult, string) {
	t.Helper()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	srv := New(s, "test", slog.New(slog.DiscardHandler)).MCP()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "voice"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return func(tool string, args map[string]any) (*mcp.CallToolResult, string) {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			return nil, err.Error()
		}
		if res.IsError {
			return nil, res.Content[0].(*mcp.TextContent).Text
		}
		return res, ""
	}
}

// Every value is checked by its type before the use case sees it, and the
// client's name reaches it.
func TestShoppingArguments(t *testing.T) {
	rec := &recordingShopping{}
	call := shoppingSession(t, rec)

	items := []map[string]any{{"name": " Oat  milk ", "quantity": "2 l", "category": "Drinks"}, {"name": "salt"}}
	if _, e := call("add_items", map[string]any{"items": items}); e != "" {
		t.Fatal(e)
	}
	got := rec.added.Items
	if len(got) != 2 || got[0].Name().String() != "Oat milk" || got[0].Quantity().String() != "2 l" || got[0].Category().String() != "Drinks" ||
		got[1].Category().String() != "Other" || !got[1].Quantity().IsZero() {
		t.Errorf("added %+v", rec.added)
	}
	if _, e := call("list_items", map[string]any{"category": "dairy", "include_bought": true}); e != "" || !rec.query.ByCategory || rec.query.Category.String() != "dairy" || !rec.query.IncludeBought {
		t.Errorf("query %q %+v", e, rec.query)
	}
	if _, e := call("list_items", map[string]any{}); e != "" || rec.query.ByCategory || rec.query.IncludeBought {
		t.Errorf("query %q %+v", e, rec.query)
	}
	if _, e := call("check_items", map[string]any{"names": []string{"milk", "Salt"}}); e != "" || len(rec.checked.Names) != 2 {
		t.Errorf("checked %q %+v", e, rec.checked)
	}
	if _, e := call("remove_items", map[string]any{"names": []string{"milk"}}); e != "" || len(rec.removed.Names) != 1 {
		t.Errorf("removed %q %+v", e, rec.removed)
	}
	if _, e := call("clear_checked", map[string]any{}); e != "" || rec.cleared != 1 {
		t.Errorf("cleared %q %+v", e, rec.cleared)
	}

	tooMany := make([]map[string]any, shopping.MaxBatch+1)
	for i := range tooMany {
		tooMany[i] = map[string]any{"name": "x"}
	}
	for name, tc := range map[string]struct {
		tool string
		args map[string]any
	}{
		"no items":         {"add_items", map[string]any{"items": []any{}}},
		"too many items":   {"add_items", map[string]any{"items": tooMany}},
		"empty name":       {"add_items", map[string]any{"items": []any{map[string]any{"name": " "}}}},
		"checkbox name":    {"add_items", map[string]any{"items": []any{map[string]any{"name": "[ ] milk"}}}},
		"parens in name":   {"add_items", map[string]any{"items": []any{map[string]any{"name": "milk (1 l)"}}}},
		"two line qty":     {"add_items", map[string]any{"items": []any{map[string]any{"name": "a", "quantity": "1\n2"}}}},
		"unknown field":    {"add_items", map[string]any{"items": []any{map[string]any{"name": "a", "price": 3}}}},
		"hash category":    {"list_items", map[string]any{"category": "#x"}},
		"no names":         {"check_items", map[string]any{"names": []string{}}},
		"empty check name": {"check_items", map[string]any{"names": []string{""}}},
		"empty remove":     {"remove_items", map[string]any{"names": []string{"ok", "  "}}},
	} {
		if _, e := call(tc.tool, tc.args); e == "" {
			t.Errorf("%s: %s accepted", name, tc.tool)
		}
	}
}

// The answer lists what happened per item, with the category only where the
// list keeps one.
func TestShoppingResults(t *testing.T) {
	_, s := newTestShopping(t)
	call := shoppingSession(t, s)
	res, e := call("add_items", map[string]any{"items": []any{
		map[string]any{"name": "milk", "quantity": "1 l", "category": "Dairy"}, map[string]any{"name": "nutmeg"}}})
	if e != "" {
		t.Fatal(e)
	}
	out := res.StructuredContent.(map[string]any)
	first := out["results"].([]any)[0].(map[string]any)
	if first["outcome"] != "added" || first["item"].(map[string]any)["category"] != "Dairy" || out["changed"] != true {
		t.Errorf("add: %v", out)
	}
	res, _ = call("add_items", map[string]any{"items": []any{map[string]any{"name": "milk", "quantity": "2 l"}}})
	upd := res.StructuredContent.(map[string]any)["results"].([]any)[0].(map[string]any)
	if upd["outcome"] != "updated" || upd["previous_quantity"] != "1 l" {
		t.Errorf("update: %v", upd)
	}
	res, _ = call("check_items", map[string]any{"names": []string{"milk", "bread", "nut"}})
	var got []string
	for _, r := range res.StructuredContent.(map[string]any)["results"].([]any) {
		got = append(got, r.(map[string]any)["name"].(string)+":"+r.(map[string]any)["outcome"].(string))
	}
	if strings.Join(got, " ") != "milk:checked bread:not_found nut:checked" {
		t.Errorf("check: %v", got)
	}
	res, _ = call("list_items", map[string]any{"include_bought": true})
	l := res.StructuredContent.(map[string]any)
	if len(l["open"].([]any)) != 0 || len(l["bought"].([]any)) != 2 {
		t.Errorf("list: %v", l)
	}
	if b := l["bought"].([]any)[0].(map[string]any); b["category"] != nil {
		t.Errorf("bought item has a category: %v", b)
	}
	res, _ = call("clear_checked", map[string]any{})
	if c := res.StructuredContent.(map[string]any); len(c["cleared"].([]any)) != 2 || c["changed"] != true {
		t.Errorf("clear: %v", c)
	}
	res, _ = call("clear_checked", map[string]any{})
	if c := res.StructuredContent.(map[string]any); len(c["cleared"].([]any)) != 0 || c["changed"] != false {
		t.Errorf("second clear: %v", c)
	}
}

// memList is a shopping.ShoppingList in memory.
type memList struct{ list shopping.List }

func (m *memList) Load(context.Context) (shopping.List, error) {
	if m.list == nil {
		return shopping.EmptyList(), nil
	}
	return m.list, nil
}

func (m *memList) Update(_ context.Context, change func(shopping.List) (shopping.List, error)) error {
	cur, _ := m.Load(context.Background())
	next, err := change(cur)
	if err != nil {
		return err
	}
	m.list = next
	return nil
}

func newTestShopping(t *testing.T) (*memList, shopping.Service) {
	t.Helper()
	m := &memList{}
	return m, shopping.NewService(m)
}

func TestToolAnnotationsAndErrors(t *testing.T) {
	want := map[string]struct{ readOnly, destructive, idempotent bool }{
		"add_items":     {idempotent: true},
		"list_items":    {readOnly: true, idempotent: true},
		"check_items":   {idempotent: true},
		"remove_items":  {destructive: true},
		"clear_checked": {destructive: true},
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	srv := New(failingShopping{errors.New("disk /secret is full")}, "test", slog.New(slog.DiscardHandler)).MCP()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.ListTools(ctx, nil)
	if err != nil || len(res.Tools) != len(want) {
		t.Fatalf("%d tools, %v", len(res.Tools), err)
	}
	for _, tool := range res.Tools {
		w, ok := want[tool.Name]
		a := tool.Annotations
		if !ok || a == nil || a.ReadOnlyHint != w.readOnly || *a.DestructiveHint != w.destructive || a.IdempotentHint != w.idempotent || *a.OpenWorldHint {
			t.Errorf("%s: %+v", tool.Name, a)
		}
	}
	for tool, args := range map[string]map[string]any{
		"add_items": {"items": []map[string]any{{"name": "milk"}}}, "list_items": {}, "check_items": {"names": []string{"x"}},
		"remove_items": {"names": []string{"x"}}, "clear_checked": {},
	} {
		r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || !r.IsError {
			t.Fatalf("%s: %v %v", tool, r, err)
		}
		if got := r.Content[0].(*mcp.TextContent).Text; strings.Contains(got, "secret") || !strings.Contains(got, "try again later") {
			t.Errorf("%s: %q", tool, got)
		}
	}
}
