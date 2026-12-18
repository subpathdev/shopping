package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/shopping/shoppingtest"
)

// recordingShopping keeps the last input of each call and answers with empty
// results of the real use cases' types.
type recordingShopping struct {
	shopping.Service // the tests call only what is overridden here
	added            shopping.NewItems
	query            shopping.ListQuery
	categoriesLang   shopping.Language
	saved            shopping.SaveCategory
	checked          shopping.ByName
	updated          shopping.ItemChanges
	removed          shopping.ByName
	cleared          shopping.ClearQuery
}

func (r *recordingShopping) Add(_ context.Context, a shopping.NewItems) (shopping.AddResult, error) {
	r.added = a
	return shopping.AddResult{}, nil
}

func (r *recordingShopping) List(_ context.Context, q shopping.ListQuery) (shopping.Listing, error) {
	r.query = q
	return shopping.Listing{}, nil
}

func (r *recordingShopping) Categories(_ context.Context, l shopping.Language) ([]shopping.CategoryView, error) {
	r.categoriesLang = l
	return nil, nil
}

func (r *recordingShopping) RenameCategory(context.Context, shopping.RenameCategory) (shopping.CategoryChange, error) {
	return shopping.CategoryChange{}, nil
}

func (r *recordingShopping) RemoveCategoryName(context.Context, shopping.RemoveCategoryName) (shopping.CategoryChange, error) {
	return shopping.CategoryChange{}, nil
}

func (r *recordingShopping) DeleteCategory(context.Context, shopping.DeleteCategory) (shopping.CategoryDeletion, error) {
	return shopping.CategoryDeletion{}, nil
}

func (r *recordingShopping) MergeCategories(context.Context, shopping.MergeCategories) (shopping.CategoryChange, error) {
	return shopping.CategoryChange{}, nil
}

func (r *recordingShopping) SaveCategory(_ context.Context, s shopping.SaveCategory) (shopping.SavedCategory, error) {
	r.saved = s
	return shopping.SavedCategory{}, nil
}

func (r *recordingShopping) Check(_ context.Context, m shopping.ByName) (shopping.MatchResult, error) {
	r.checked = m
	return shopping.MatchResult{}, nil
}

func (r *recordingShopping) Update(_ context.Context, u shopping.ItemChanges) (shopping.MatchResult, error) {
	r.updated = u
	return shopping.MatchResult{}, nil
}

func (r *recordingShopping) Remove(_ context.Context, m shopping.ByName) (shopping.MatchResult, error) {
	r.removed = m
	return shopping.MatchResult{}, nil
}

func (r *recordingShopping) ClearBought(_ context.Context, q shopping.ClearQuery) (shopping.Cleared, error) {
	r.cleared = q
	return shopping.Cleared{}, nil
}

type session func(tool string, args map[string]any) (*mcp.CallToolResult, string)

func shoppingSession(t *testing.T, s shopping.Service) session {
	t.Helper()
	ctx := shoppingtest.Context(context.Background())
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

func realService() shopping.Service {
	clock := shoppingtest.NewClock(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	return shopping.NewService(shoppingtest.Seeded(), clock, shopping.Settings{})
}

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
func arr(v any) []any          { a, _ := v.([]any); return a }

// Every value is checked by its type before the use case sees it.
func TestShoppingArguments(t *testing.T) {
	rec := &recordingShopping{}
	call := shoppingSession(t, rec)

	items := []map[string]any{{"name": " Oat  milk ", "quantity": "2 l", "category": "Aldi", "buy_on": "2026-12-19"}, {"name": "salt"}}
	if _, e := call("add_items", map[string]any{"items": items}); e != "" {
		t.Fatal(e)
	}
	got := rec.added.Items
	if len(got) != 2 || got[0].Name.String() != "Oat milk" || got[0].Quantity.String() != "2 l" || got[0].Category.String() != "Aldi" ||
		got[0].BuyOn.String() != "2026-12-19" || !got[1].Category.IsZero() || !got[1].BuyOn.IsZero() || !got[1].Quantity.IsZero() {
		t.Errorf("added %+v", rec.added)
	}
	if _, e := call("list_items", map[string]any{"category": "3", "on_or_before": "2026-12-22", "language": "EN", "include_bought": true}); e != "" ||
		rec.query.Category.String() != "3" || rec.query.OnOrBefore.String() != "2026-12-22" || rec.query.Language.String() != "en" || !rec.query.IncludeBought {
		t.Errorf("query %q %+v", e, rec.query)
	}
	if _, e := call("list_items", map[string]any{}); e != "" || !rec.query.Category.IsZero() || !rec.query.OnOrBefore.IsZero() || !rec.query.Language.IsZero() || rec.query.IncludeBought {
		t.Errorf("query %q %+v", e, rec.query)
	}
	if _, e := call("list_categories", map[string]any{"language": "fr"}); e != "" || rec.categoriesLang.String() != "fr" {
		t.Errorf("categories %q %v", e, rec.categoriesLang)
	}
	if _, e := call("save_category", map[string]any{"names": map[string]any{"de": []string{"Tierbedarf", "Fressnapf"}, "en": []string{"pet shop"}}, "category": "Ikea"}); e != "" ||
		len(rec.saved.Names) != 2 || len(rec.saved.Names[mustLang(t, "de")]) != 2 || rec.saved.Category.String() != "Ikea" {
		t.Errorf("saved %q %+v", e, rec.saved)
	}
	if _, e := call("check_items", map[string]any{"names": []string{"milk", "Salt"}}); e != "" || len(rec.checked.Names) != 2 {
		t.Errorf("checked %q %+v", e, rec.checked)
	}
	if _, e := call("remove_items", map[string]any{"names": []string{"milk"}}); e != "" || len(rec.removed.Names) != 1 {
		t.Errorf("removed %q %+v", e, rec.removed)
	}
	if _, e := call("clear_bought", map[string]any{"category": "supermarket"}); e != "" || rec.cleared.Category.String() != "supermarket" {
		t.Errorf("cleared %q %+v", e, rec.cleared)
	}
	if _, e := call("clear_bought", map[string]any{}); e != "" || !rec.cleared.Category.IsZero() {
		t.Errorf("cleared %q %+v", e, rec.cleared)
	}

	// update_items tells a field left out from one set to "".
	if _, e := call("update_items", map[string]any{"names": []string{"lamp"}, "category": "", "buy_on": "2026-12-22"}); e != "" ||
		rec.updated.Category == nil || !rec.updated.Category.IsZero() || rec.updated.BuyOn == nil || rec.updated.BuyOn.String() != "2026-12-22" || rec.updated.Quantity != nil {
		t.Errorf("updated %q %+v", e, rec.updated)
	}
	if _, e := call("update_items", map[string]any{"names": []string{"lamp"}, "buy_on": "", "quantity": ""}); e != "" ||
		rec.updated.Category != nil || rec.updated.BuyOn == nil || !rec.updated.BuyOn.IsZero() || rec.updated.Quantity == nil || !rec.updated.Quantity.IsZero() {
		t.Errorf("updated %q %+v", e, rec.updated)
	}
	// bought=false is the undo of check_items, and left out it keeps the status.
	if rec.updated.Bought != nil {
		t.Errorf("bought was left out: %+v", rec.updated)
	}
	if _, e := call("update_items", map[string]any{"names": []string{"milk"}, "bought": false}); e != "" || rec.updated.Bought == nil || *rec.updated.Bought {
		t.Errorf("reopen %q %+v", e, rec.updated)
	}

	tooMany := make([]map[string]any, shopping.MaxBatch+1)
	for i := range tooMany {
		tooMany[i] = map[string]any{"name": "x"}
	}
	for name, tc := range map[string]struct {
		tool string
		args map[string]any
	}{
		"no items":          {"add_items", map[string]any{"items": []any{}}},
		"too many items":    {"add_items", map[string]any{"items": tooMany}},
		"empty name":        {"add_items", map[string]any{"items": []any{map[string]any{"name": " "}}}},
		"two line qty":      {"add_items", map[string]any{"items": []any{map[string]any{"name": "a", "quantity": "1\n2"}}}},
		"bad date":          {"add_items", map[string]any{"items": []any{map[string]any{"name": "a", "buy_on": "tomorrow"}}}},
		"category 0":        {"add_items", map[string]any{"items": []any{map[string]any{"name": "a", "category": "0"}}}},
		"unknown field":     {"add_items", map[string]any{"items": []any{map[string]any{"name": "a", "price": 3}}}},
		"bad language":      {"list_items", map[string]any{"language": "german"}},
		"bad on_or_before":  {"list_items", map[string]any{"on_or_before": "soon"}},
		"bad cat language":  {"list_categories", map[string]any{"language": "x"}},
		"save without name": {"save_category", map[string]any{"names": map[string]any{}}},
		"save bad language": {"save_category", map[string]any{"names": map[string]any{"deutsch": []string{"a"}}}},
		"save digits":       {"save_category", map[string]any{"names": map[string]any{"de": []string{"123"}}}},
		"no names":          {"check_items", map[string]any{"names": []string{}}},
		"empty check name":  {"check_items", map[string]any{"names": []string{""}}},
		"empty remove":      {"remove_items", map[string]any{"names": []string{"ok", "  "}}},
		"update bad date":   {"update_items", map[string]any{"names": []string{"a"}, "buy_on": "19.12."}},
		"update no names":   {"update_items", map[string]any{"names": []string{}, "buy_on": ""}},
		"clear bad cat":     {"clear_bought", map[string]any{"category": "0"}},
	} {
		if _, e := call(tc.tool, tc.args); e == "" {
			t.Errorf("%s: %s accepted", name, tc.tool)
		}
	}
}

func mustLang(t *testing.T, s string) shopping.Language {
	t.Helper()
	l, err := shopping.ParseLanguage(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func names(res *mcp.CallToolResult) string {
	var got []string
	for _, r := range arr(obj(res.StructuredContent)["results"]) {
		got = append(got, obj(r)["name"].(string)+":"+obj(r)["outcome"].(string))
	}
	return strings.Join(got, " ")
}

// A whole conversation on the real use cases: the answer says per item or
// name what happened.
func TestShoppingResults(t *testing.T) {
	call := shoppingSession(t, realService())
	res, e := call("add_items", map[string]any{"items": []any{
		map[string]any{"name": "milk", "quantity": "1 l", "category": "Aldi", "buy_on": "2026-12-19"},
		map[string]any{"name": "nutmeg"},
		map[string]any{"name": "tape", "category": "Tankstelle"}}})
	if e != "" {
		t.Fatal(e)
	}
	out := obj(res.StructuredContent)
	r := arr(out["results"])
	milk := obj(obj(r[0])["item"])
	if obj(r[0])["outcome"] != "added" || milk["category"] != "Supermarkt" || fmt.Sprint(milk["category_id"]) != "1" || milk["buy_on"] != "2026-12-19" || out["changed"] != true {
		t.Errorf("add: %v", out)
	}
	if obj(r[2])["unknown_category"] != "Tankstelle" || len(arr(out["known_categories"])) != 5 {
		t.Errorf("unknown category: %v", out)
	}
	res, _ = call("add_items", map[string]any{"items": []any{map[string]any{"name": "milk", "quantity": "2 l", "category": "drugstore"}}})
	upd := obj(arr(obj(res.StructuredContent)["results"])[0])
	if upd["outcome"] != "updated" || obj(upd["before"])["quantity"] != "1 l" || obj(upd["item"])["category"] != "Drogerie" {
		t.Errorf("update: %v", upd)
	}

	res, _ = call("update_items", map[string]any{"names": []string{"nut", "bread", "tape"}, "category": "furniture store", "buy_on": "2026-12-16"})
	if got := names(res); got != "nut:updated bread:not_found tape:updated" {
		t.Errorf("update_items: %v", got)
	}
	if it := obj(arr(arr(obj(res.StructuredContent)["results"])[0].(map[string]any)["items"])[0]); it["category"] != "Möbelhaus" || it["overdue"] != true {
		t.Errorf("updated item: %v", it)
	}
	res, _ = call("update_items", map[string]any{"names": []string{"tape"}, "category": "Tankstelle"})
	if c := obj(res.StructuredContent); c["changed"] != false || len(arr(c["known_categories"])) != 5 || names(res) != "tape:unknown_category" {
		t.Errorf("unknown category on update: %v", c)
	}

	res, e = call("list_items", map[string]any{"language": "en"})
	if e != "" {
		t.Fatal(e)
	}
	l := obj(res.StructuredContent)
	var heads []string
	for _, g := range arr(l["open"]) {
		heads = append(heads, obj(g)["category"].(string))
	}
	if strings.Join(heads, "|") != "drugstore|furniture store" || l["language"] != "en" || l["today"] != "2026-12-17" {
		t.Errorf("list: %v", l)
	}

	res, _ = call("check_items", map[string]any{"names": []string{"milk", "bread", "nut"}})
	if got := names(res); got != "milk:checked bread:not_found nut:checked" {
		t.Errorf("check: %v", got)
	}
	res, _ = call("list_items", map[string]any{"include_bought": true})
	l = obj(res.StructuredContent)
	if len(arr(l["open"])) != 1 || len(arr(l["bought"])) != 2 || obj(arr(l["bought"])[0])["category"] != "Drogerie" {
		t.Errorf("list: %v", l)
	}
	res, _ = call("clear_bought", map[string]any{"category": "Drogerie"})
	if c := obj(res.StructuredContent); len(arr(c["cleared"])) != 1 || c["changed"] != true {
		t.Errorf("clear one category: %v", c)
	}
	res, _ = call("clear_bought", map[string]any{})
	if c := obj(res.StructuredContent); len(arr(c["cleared"])) != 1 || c["changed"] != true {
		t.Errorf("clear: %v", c)
	}
	res, _ = call("clear_bought", map[string]any{})
	if c := obj(res.StructuredContent); len(arr(c["cleared"])) != 0 || c["changed"] != false {
		t.Errorf("second clear: %v", c)
	}
	res, _ = call("remove_items", map[string]any{"names": []string{"tape", "bread"}})
	if got := names(res); got != "tape:removed bread:not_found" {
		t.Errorf("remove: %v", got)
	}
}

func TestCategoriesByVoice(t *testing.T) {
	call := shoppingSession(t, realService())
	res, e := call("list_categories", map[string]any{"language": "en"})
	cats := arr(obj(res.StructuredContent)["categories"])
	if e != "" || len(cats) != 5 || obj(cats[0])["name"] != "supermarket" || arr(obj(cats[0])["aliases"])[0] != "grocery store" {
		t.Fatalf("%q %v", e, res)
	}
	res, e = call("save_category", map[string]any{"names": map[string]any{"de": []string{"Tierbedarf", "Fressnapf"}, "en": []string{"pet shop"}}})
	out := obj(res.StructuredContent)
	if e != "" || out["outcome"] != "created" || fmt.Sprint(obj(out["category"])["id"]) != "6" || obj(out["category"])["name"] != "Tierbedarf" || len(arr(out["added"])) != 3 {
		t.Fatalf("create: %q %v", e, out)
	}
	res, _ = call("save_category", map[string]any{"category": "pet shop", "names": map[string]any{"fr": []string{"animalerie"}}})
	if out = obj(res.StructuredContent); out["outcome"] != "extended" {
		t.Errorf("extend: %v", out)
	}
	if _, e = call("save_category", map[string]any{"category": "pet shop", "names": map[string]any{"de": []string{"Aldi"}}}); !strings.Contains(e, "already belongs to category 1") {
		t.Errorf("collision: %q", e)
	}
	res, _ = call("add_items", map[string]any{"items": []any{map[string]any{"name": "leash", "category": "Fressnapf"}}})
	if obj(obj(arr(obj(res.StructuredContent)["results"])[0])["item"])["category"] != "Tierbedarf" {
		t.Errorf("new category in use: %v", res.StructuredContent)
	}
}

// failing is a store whose calls all fail.
type failing struct{ shopping.OnceList }

var errDisk = errors.New("disk /secret is full")

func (failing) Load(context.Context) (shopping.Shop, error) { return nil, errDisk }
func (failing) Update(context.Context, func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, error) {
	return nil, errDisk
}

func TestToolAnnotationsAndErrors(t *testing.T) {
	want := map[string]struct{ readOnly, destructive, idempotent bool }{
		"add_items":            {idempotent: true},
		"list_items":           {readOnly: true, idempotent: true},
		"list_categories":      {readOnly: true, idempotent: true},
		"save_category":        {idempotent: true},
		"rename_category":      {idempotent: true},
		"remove_category_name": {destructive: true},
		"delete_category":      {destructive: true},
		"merge_categories":     {destructive: true},
		"check_items":          {idempotent: true},
		"update_items":         {idempotent: true},
		"remove_items":         {destructive: true},
		"clear_bought":         {idempotent: true},
	}
	ctx := shoppingtest.Context(context.Background())
	ct, st := mcp.NewInMemoryTransports()
	svc := shopping.NewService(failing{}, shoppingtest.NewClock(time.Now()), shopping.Settings{})
	srv := New(svc, "test", slog.New(slog.DiscardHandler)).MCP()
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
		"add_items": {"items": []map[string]any{{"name": "milk"}}}, "list_items": {}, "list_categories": {},
		"save_category": {"names": map[string]any{"de": []string{"Tierbedarf"}}}, "check_items": {"names": []string{"x"}},
		"update_items": {"names": []string{"x"}, "buy_on": ""}, "remove_items": {"names": []string{"x"}}, "clear_bought": {},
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

func TestNoCallerIsRefusedWithAMessage(t *testing.T) {
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	srv := New(realService(), "test", slog.New(slog.DiscardHandler)).MCP()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_items"})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "not signed in") {
		t.Errorf("%v %v", res, err)
	}
}
