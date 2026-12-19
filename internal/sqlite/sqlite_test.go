package sqlite

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/subpathdev/shopping/internal/auth"
	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/shopping/shoppingtest"
)

var ctx = shoppingtest.Context(context.Background())

func open(t *testing.T, path string) Store {
	t.Helper()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func newPath(t *testing.T) string { return filepath.Join(t.TempDir(), "shopping.db") }

func service(s Store) (shopping.Service, *shoppingtest.Clock) {
	clock := shoppingtest.NewClock(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	return shopping.NewService(s, clock, shopping.Settings{}), clock
}

func name(t *testing.T, s string) shopping.Name {
	t.Helper()
	n, err := shopping.ParseName(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func newItem(t *testing.T, n, q, cat, day string) shopping.NewItem {
	t.Helper()
	it := shopping.NewItem{Name: name(t, n)}
	var err error
	if it.Quantity, err = shopping.ParseQuantity(q); err != nil {
		t.Fatal(err)
	}
	if it.Category, err = shopping.ParseCategoryRef(cat); err != nil {
		t.Fatal(err)
	}
	if day != "" {
		if it.BuyOn, err = shopping.ParseDate(day); err != nil {
			t.Fatal(err)
		}
	}
	return it
}

func add(t *testing.T, svc shopping.Service, items ...shopping.NewItem) {
	t.Helper()
	if _, err := svc.Add(ctx, shopping.NewItems{Items: items}); err != nil {
		t.Fatal(err)
	}
}

func listed(t *testing.T, svc shopping.Service) string {
	t.Helper()
	l, err := svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, g := range l.Groups {
		var names []string
		for _, v := range g.Items {
			s := v.Item.Name().String()
			if !v.Item.BuyOn().IsZero() {
				s += "@" + v.Item.BuyOn().String()
			}
			names = append(names, s)
		}
		parts = append(parts, g.Name+": "+strings.Join(names, ","))
	}
	var bought []string
	for _, v := range l.Bought {
		bought = append(bought, v.Item.Name().String())
	}
	return strings.Join(parts, " | ") + " || " + strings.Join(bought, ",")
}

func count(t *testing.T, s Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.(*store).db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The first migration seeds the categories of ADR-0027, with the names the
// ADR gives and IDs 1 to 5.
func TestMigrationSeedsTheCategories(t *testing.T) {
	s := open(t, newPath(t))
	sh, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range sh.Categories() {
		var langs []string
		for _, l := range c.Languages() {
			var ns []string
			for _, n := range c.Names(l) {
				ns = append(ns, n.String())
			}
			langs = append(langs, l.String()+":"+strings.Join(ns, "/"))
		}
		got = append(got, fmt.Sprint(c.ID().Int64(), " ", strings.Join(langs, " ")))
	}
	want := []string{
		"1 de:Supermarkt/Aldi/Rewe/Lidl en:supermarket/grocery store",
		"2 de:Drogerie/dm/Rossmann en:drugstore",
		"3 de:Möbelhaus/Ikea en:furniture store/Ikea",
		"4 de:Baumarkt en:hardware store",
		"5 de:Apotheke en:pharmacy",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("categories:\n got  %q\n want %q", got, want)
	}
	if n := count(t, s, "SELECT count(*) FROM category_name WHERE is_display = 1"); n != 10 {
		t.Errorf("%d display names, want 10", n)
	}
}

func TestMigrationRunsOnceAndRefusesANewerDatabase(t *testing.T) {
	path := newPath(t)
	s := open(t, path)
	svc, _ := service(s)
	de, _ := shopping.ParseLanguage("de")
	pets, _ := shopping.ParseLabel("Tierbedarf")
	if _, err := svc.SaveCategory(ctx, shopping.SaveCategory{Names: map[shopping.Language][]shopping.Label{de: {pets}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(t, path) // not seeded again, the new category is still there
	if n := count(t, s, "SELECT count(*) FROM category"); n != 6 {
		t.Errorf("%d categories after reopening, want 6", n)
	}
	if _, err := s.(*store).db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(ctx, path); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("a newer database: %v", err)
	}
}

func TestRoundTripAndReopen(t *testing.T) {
	path := newPath(t)
	s := open(t, path)
	svc, _ := service(s)
	add(t, svc,
		newItem(t, "milk", "1 l", "Aldi", "2026-12-19"),
		newItem(t, "nutmeg", "", "", ""),
		newItem(t, "lamp", "", "furniture store", ""))
	if _, err := svc.Check(ctx, shopping.ByName{Names: []shopping.Name{name(t, "lamp")}}); err != nil {
		t.Fatal(err)
	}
	want := "Supermarkt: milk@2026-12-19 | ohne Kategorie: nutmeg || lamp"
	if got := listed(t, svc); got != want {
		t.Fatalf("before: %q", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	svc2, _ := service(open(t, path)) // survives a restart
	if got := listed(t, svc2); got != want {
		t.Errorf("after: %q", got)
	}
	sh, _ := open(t, path).Load(ctx)
	it := sh.Items()[0]
	if it.AddedAt().IsZero() || it.Quantity().String() != "1 l" || it.Category().Int64() != 1 || it.ID().Int64() != 1 {
		t.Errorf("item: %+v", it)
	}
	if b := sh.Items()[2]; b.BoughtAt().IsZero() || !b.IsBought() {
		t.Errorf("bought item: %+v", b)
	}
}

func TestUpdateRollsBackAndKeepsNoChange(t *testing.T) {
	s := open(t, newPath(t))
	svc, _ := service(s)
	add(t, svc, newItem(t, "milk", "", "", ""))
	boom := errors.New("boom")
	if _, err := s.Update(ctx, func(shopping.Shop) (shopping.Shop, error) { return shopping.EmptyShop(), boom }); !errors.Is(err, boom) {
		t.Errorf("error: %v", err)
	}
	if _, err := s.Update(ctx, func(shopping.Shop) (shopping.Shop, error) { return nil, shopping.ErrNoChange }); !errors.Is(err, shopping.ErrNoChange) {
		t.Errorf("no change: %v", err)
	}
	// A change that fails halfway stores nothing: a second open "milk" breaks the unique index.
	err := func() error {
		_, err := s.Update(ctx, func(cur shopping.Shop) (shopping.Shop, error) {
			twin, _ := shopping.RestoreItem(shopping.ItemRecord{Name: name(t, "MILK"), Status: statusOf(t, "open"), AddedAt: time.Now()})
			return restore(t, cur.Categories(), append(cur.Items(), twin)), nil
		})
		return err
	}()
	if err == nil {
		t.Error("two open items called milk were stored")
	}
	if got := listed(t, svc); got != "ohne Kategorie: milk || " {
		t.Errorf("after refused updates: %q", got)
	}
}

func statusOf(t *testing.T, s string) shopping.Status {
	t.Helper()
	st, err := shopping.ParseStatus(s)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// restore builds a shop the way an adapter would, but allows what the use
// cases never produce, for the tests that check the database refuses it.
func restore(t *testing.T, cats []shopping.Category, items []shopping.Item) shopping.Shop {
	t.Helper()
	s, err := shopping.RestoreShop(cats, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return withItems{Shop: s, items: items}
}

type withItems struct {
	shopping.Shop
	items []shopping.Item
}

func (w withItems) Items() []shopping.Item { return w.items }

func TestOperationsAreAppliedOnce(t *testing.T) {
	path := newPath(t)
	s := open(t, path)
	_, clock := service(s)
	sync := shopping.NewSync(s, clock, shopping.Settings{})
	id, _ := shopping.ParseOpID("op-00000001")
	ops := []shopping.Operation{shopping.AddOperation(id, []shopping.NewItem{newItem(t, "milk", "", "", "")})}
	for i, wantDup := range []bool{false, true} {
		res, err := sync.Apply(ctx, ops)
		if err != nil || res[0].Duplicate != wantDup || res[0].Changed == wantDup {
			t.Fatalf("apply %d: %+v %v", i, res, err)
		}
	}
	// The ID is remembered over a restart, and also when the operation had nothing to do.
	_ = s.Close()
	s = open(t, path)
	svc, clock := service(s)
	sync = shopping.NewSync(s, clock, shopping.Settings{})
	if res, _ := sync.Apply(ctx, ops); !res[0].Duplicate {
		t.Error("an applied operation was applied again after a restart")
	}
	noop, _ := shopping.ParseOpID("op-00000002")
	check := []shopping.Operation{shopping.CheckOperation(noop, []shopping.Name{name(t, "bread")})}
	for _, wantDup := range []bool{false, true} {
		if res, err := sync.Apply(ctx, check); err != nil || res[0].Duplicate != wantDup {
			t.Fatalf("no-op: %+v %v", res, err)
		}
	}
	if got := listed(t, svc); got != "ohne Kategorie: milk || " {
		t.Errorf("list: %q", got)
	}
}

func TestOldOperationIDsAreForgotten(t *testing.T) {
	s := open(t, newPath(t))
	db := s.(*store).db
	if _, err := db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO applied_ops (id) SELECT printf('op-%08d', i) FROM n`, keepOps+5); err != nil {
		t.Fatal(err)
	}
	id, _ := shopping.ParseOpID("op-99999999")
	if _, _, err := s.UpdateOnce(ctx, id, func(shopping.Shop) (shopping.Shop, error) { return nil, shopping.ErrNoChange }); !errors.Is(err, shopping.ErrNoChange) {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM applied_ops"); n != keepOps {
		t.Errorf("%d IDs kept, want %d", n, keepOps)
	}
}

// Clearing archives: the rows stay as history, hidden from the shop, and the
// name can be added again.
func TestClearKeepsTheHistory(t *testing.T) {
	s := open(t, newPath(t))
	svc, clock := service(s)
	add(t, svc, newItem(t, "milk", "", "Aldi", ""), newItem(t, "lamp", "", "", ""))
	if _, err := svc.Check(ctx, shopping.ByName{Names: []shopping.Name{name(t, "milk")}}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	if _, err := svc.ClearBought(ctx, shopping.ClearQuery{}); err != nil {
		t.Fatal(err)
	}
	add(t, svc, newItem(t, "milk", "", "", ""))
	if got := listed(t, svc); got != "ohne Kategorie: lamp,milk || " {
		t.Errorf("list: %q", got)
	}
	if n := count(t, s, "SELECT count(*) FROM items WHERE status = 'archived' AND archived_at IS NOT NULL AND bought_at IS NOT NULL"); n != 1 {
		t.Errorf("%d archived items", n)
	}
	// Removing deletes for good, but not what was archived before.
	if _, err := svc.Remove(ctx, shopping.ByName{Names: []shopping.Name{name(t, "lamp")}}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, "SELECT count(*) FROM items"); n != 2 {
		t.Errorf("%d rows, want the archived milk and the new one", n)
	}
}

func TestCategoriesAreSavedAndExtended(t *testing.T) {
	path := newPath(t)
	s := open(t, path)
	svc, _ := service(s)
	de, _ := shopping.ParseLanguage("de")
	en, _ := shopping.ParseLanguage("en")
	label := func(v string) shopping.Label { l, _ := shopping.ParseLabel(v); return l }
	got, err := svc.SaveCategory(ctx, shopping.SaveCategory{Names: map[shopping.Language][]shopping.Label{de: {label("Tierbedarf"), label("Fressnapf")}}})
	if err != nil || got.Category.ID.Int64() != 6 {
		t.Fatalf("%+v %v", got, err)
	}
	ref, _ := shopping.ParseCategoryRef("Fressnapf")
	if _, err = svc.SaveCategory(ctx, shopping.SaveCategory{Category: ref, Names: map[shopping.Language][]shopping.Label{en: {label("pet shop")}, de: {label("Zoo")}}}); err != nil {
		t.Fatal(err)
	}
	// The database says the same after a restart: order of names, display flags.
	_ = s.Close()
	s = open(t, path)
	svc, _ = service(s)
	views, err := svc.Categories(ctx, en)
	if err != nil || views[5].Name.String() != "pet shop" {
		t.Fatalf("%+v %v", views, err)
	}
	views, _ = svc.Categories(ctx, de)
	if views[5].Name.String() != "Tierbedarf" || fmt.Sprint(views[5].Aliases) != "[Fressnapf Zoo]" {
		t.Errorf("%+v", views[5])
	}
	if n := count(t, s, "SELECT count(*) FROM category_name WHERE category_id = 6 AND is_display = 1"); n != 2 {
		t.Errorf("%d display names", n)
	}
	// The database refuses a name that is in a language twice.
	if _, err := s.(*store).db.ExecContext(ctx, "INSERT INTO category_name VALUES (6, 'de', 9, 0, 'ZOO')"); err == nil {
		t.Error("a name twice in one language")
	}
}

// The database refuses what the domain would: a second open item with the
// same name in any case, an unknown status, a category that does not exist.
func TestDatabaseKeepsItsRules(t *testing.T) {
	s := open(t, newPath(t)).(*store)
	ins := func(name, status string, cat any) error {
		_, err := s.db.ExecContext(ctx, "INSERT INTO items (name, quantity, category_id, status, added_at) VALUES (?, '', ?, ?, '2026-12-17T10:00:00Z')", name, cat, status)
		return err
	}
	if err := ins("Milk", "open", nil); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{
		"second open milk":  ins("milk", "open", nil),
		"unknown status":    ins("tea", "gone", nil),
		"unknown category":  ins("tea", "open", 77),
		"empty name":        ins("", "open", nil),
		"bad buy-on format": func() error { _, e := s.db.ExecContext(ctx, "UPDATE items SET buy_on = '19.12.2026'"); return e }(),
	} {
		if err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if err := ins("milk", "bought", nil); err != nil {
		t.Errorf("a bought item may repeat a name: %v", err)
	}
}

// A row the domain would refuse is an error, not a silent drop.
func TestLoadRefusesBadRows(t *testing.T) {
	s := open(t, newPath(t)).(*store)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO items (name, quantity, status, added_at) VALUES ('a'||char(10)||'b', '', 'open', '2026-12-17T10:00:00Z')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ctx); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("load: %v", err)
	}
}

func TestConcurrentUpdatesAreSerialised(t *testing.T) {
	s := open(t, newPath(t))
	svc, _ := service(s)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.Add(ctx, shopping.NewItems{Items: []shopping.NewItem{newItem(t, fmt.Sprint("item ", i), "", "", "")}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if sh, err := s.Load(ctx); err != nil || len(sh.Items()) != 20 {
		t.Errorf("%d items, %v", len(sh.Items()), err)
	}
}

func TestBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	s := open(t, filepath.Join(dir, "shopping.db"))
	svc, _ := service(s)
	add(t, svc, newItem(t, "milk", "1 l", "Aldi", "2026-12-19"), newItem(t, "salt", "", "", ""))
	if _, err := svc.Check(ctx, shopping.ByName{Names: []shopping.Name{name(t, "salt")}}); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backup's.db")
	if err := s.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(ctx, backup); err == nil {
		t.Error("an existing backup was overwritten")
	}
	// The loss: the list changes, then the copy is opened as the database.
	if _, err := svc.Remove(ctx, shopping.ByName{Names: []shopping.Name{name(t, "milk"), name(t, "salt")}}); err != nil {
		t.Fatal(err)
	}
	restored, _ := service(open(t, backup))
	if got := listed(t, restored); got != "Supermarkt: milk@2026-12-19 || salt" {
		t.Errorf("restored %q", got)
	}
}

func TestReopenIsStored(t *testing.T) {
	path := newPath(t)
	s := open(t, path)
	svc, _ := service(s)
	add(t, svc, newItem(t, "milk", "1 l", "Aldi", "2026-12-19"))
	names := []shopping.Name{name(t, "milk")}
	if _, err := svc.Check(ctx, shopping.ByName{Names: names}); err != nil {
		t.Fatal(err)
	}
	no := false
	if res, err := svc.Update(ctx, shopping.ItemChanges{Names: names, Bought: &no}); err != nil || !res.Changed {
		t.Fatalf("reopen: %+v %v", res, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	sh, err := open(t, path).Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if it := sh.Items()[0]; !it.IsOpen() || !it.BoughtAt().IsZero() || it.Quantity().String() != "1 l" {
		t.Errorf("after reopen and restart: %+v", it)
	}
}

func TestPathWithQuestionMark(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a?b#c")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "shopping.db")
	s := open(t, path)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestSessionKeepsItsIDToken(t *testing.T) {
	ctx := context.Background()
	s := open(t, filepath.Join(t.TempDir(), "s.db"))
	sub, err := shopping.ParseSubject("sub-1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if err := s.SaveSession(ctx, "hash1", shopping.Identity{Subject: sub, Name: "Jan"}, "a.b.c", now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SessionIDToken(ctx, "hash1"); err != nil || got != "a.b.c" {
		t.Errorf("id token: %q %v", got, err)
	}
	if err := s.DeleteSession(ctx, "hash1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionIDToken(ctx, "hash1"); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("after delete: %v", err)
	}
}
