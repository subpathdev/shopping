package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/subpathdev/shopping/internal/shopping"
)

var ctx = context.Background()

func it(t *testing.T, name, qty, cat string) shopping.Item {
	t.Helper()
	i, err := item(name, qty, cat)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func open(t *testing.T, path string) Store {
	t.Helper()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func line(items []shopping.Item) string {
	var s []string
	for _, i := range items {
		s = append(s, i.String()+"/"+i.Category().String())
	}
	return strings.Join(s, "|")
}

func set(open, bought []shopping.Item) func(shopping.List) (shopping.List, error) {
	return func(shopping.List) (shopping.List, error) { return shopping.RestoreList(open, bought) }
}

func TestRoundTripAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shopping.db")
	s := open(t, path)
	if l, err := s.Load(ctx); err != nil || len(l.Open()) != 0 {
		t.Fatalf("new database: %v %v", l, err)
	}
	err := s.Update(ctx, set(
		[]shopping.Item{it(t, "milk", "1 l", "Dairy"), it(t, "Muskatnuss", "", ""), it(t, "butter", "", "Dairy")},
		[]shopping.Item{it(t, "ketchup", "", ""), it(t, "ketchup", "2", "")}))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := open(t, path).Load(ctx) // survives a restart, order kept
	if err != nil {
		t.Fatal(err)
	}
	if got := line(l.Open()); got != "milk (1 l)/Dairy|Muskatnuss/Other|butter/Dairy" {
		t.Errorf("open %q", got)
	}
	if got := line(l.Bought()); got != "ketchup/Other|ketchup (2)/Other" {
		t.Errorf("bought %q", got)
	}
}

func TestUpdateRollsBack(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "shopping.db"))
	if err := s.Update(ctx, set([]shopping.Item{it(t, "milk", "", "")}, nil)); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	for name, want := range map[string]error{"error": boom, "no change": shopping.ErrNoChange} {
		err := s.Update(ctx, func(shopping.List) (shopping.List, error) {
			if want == boom {
				return shopping.EmptyList(), want // ignored: the error wins
			}
			return nil, want
		})
		if !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if l, _ := s.Load(ctx); line(l.Open()) != "milk/Other" {
		t.Errorf("list after refused updates: %q", line(l.Open()))
	}
}

// The database refuses a second open item with the same name, in any case, even
// if a domain list slipped one through.
func TestDatabaseKeepsOpenNamesUnique(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "shopping.db")).(*store)
	_, err := s.db.ExecContext(ctx, "INSERT INTO items VALUES (1,'Milk','','Other','open'), (2,'milk','','Other','open')")
	if err == nil {
		t.Error("two open items called milk")
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO items VALUES (3,'tea','','Other','gone')"); err == nil {
		t.Error("unknown state accepted")
	}
}

// A row that the domain would refuse is an error, not a silent drop.
func TestLoadRefusesBadRows(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "shopping.db")).(*store)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO items VALUES (1,'milk (1 l)','','Other','open')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ctx); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("load: %v", err)
	}
}

func TestConcurrentUpdatesAreSerialised(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shopping.db")
	s := open(t, path)
	svc := shopping.NewService(s)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "item" + string(rune('a'+i))
			if _, err := svc.Add(ctx, shopping.NewItems{Items: []shopping.Item{it(t, name, "", "")}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if l, err := s.Load(ctx); err != nil || len(l.Open()) != 20 {
		t.Errorf("%d items, %v", len(l.Open()), err)
	}
}

func TestBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	s := open(t, filepath.Join(dir, "shopping.db"))
	if err := s.Update(ctx, set([]shopping.Item{it(t, "milk", "1 l", "Dairy")}, []shopping.Item{it(t, "salt", "", "")})); err != nil {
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
	if err := s.Update(ctx, set(nil, nil)); err != nil {
		t.Fatal(err)
	}
	l, err := open(t, backup).Load(ctx)
	if err != nil || line(l.Open()) != "milk (1 l)/Dairy" || line(l.Bought()) != "salt/Other" {
		t.Errorf("restored %q %q %v", line(l.Open()), line(l.Bought()), err)
	}
}

// The use cases work on the real thing: one call is one stored change.
func TestServiceOnSQLite(t *testing.T) {
	svc := shopping.NewService(open(t, filepath.Join(t.TempDir(), "shopping.db")))
	add, err := svc.Add(ctx, shopping.NewItems{Items: []shopping.Item{it(t, "milk", "1 l", "Dairy"), it(t, "nutmeg", "", "")}})
	if err != nil || !add.Changed {
		t.Fatal(add, err)
	}
	n, _ := shopping.ParseName("mil")
	checked, err := svc.Check(ctx, shopping.ByName{Names: []shopping.Name{n}})
	if err != nil || !checked.Changed || len(checked.Entries[0].Items) != 1 {
		t.Fatal(checked, err)
	}
	l, _ := svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	if len(l.Groups) != 1 || len(l.Bought) != 1 {
		t.Errorf("list %+v", l)
	}
	cleared, err := svc.ClearChecked(ctx)
	if err != nil || !cleared.Changed || len(cleared.Items) != 1 {
		t.Errorf("clear %+v %v", cleared, err)
	}
}

func TestUpdateOnce(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "shopping.db"))
	id, _ := shopping.ParseOpID("op-00000001")
	add := func(shopping.List) (shopping.List, error) {
		return shopping.RestoreList([]shopping.Item{it(t, "milk", "", "")}, nil)
	}
	if applied, err := s.UpdateOnce(ctx, id, add); !applied || err != nil {
		t.Fatalf("first: %v %v", applied, err)
	}
	// Removed again meanwhile, the same operation must not come back.
	if err := s.Update(ctx, set(nil, nil)); err != nil {
		t.Fatal(err)
	}
	called := false
	if applied, err := s.UpdateOnce(ctx, id, func(l shopping.List) (shopping.List, error) { called = true; return l, nil }); applied || err != nil || called {
		t.Errorf("replay: %v %v %v", applied, err, called)
	}
	if l, _ := s.Load(ctx); len(l.Open()) != 0 {
		t.Errorf("replay changed the list: %v", l.Open())
	}
	// An operation with nothing to do is still remembered; a failed one is not.
	nop, _ := shopping.ParseOpID("op-00000002")
	if applied, err := s.UpdateOnce(ctx, nop, func(shopping.List) (shopping.List, error) { return nil, shopping.ErrNoChange }); !applied || !errors.Is(err, shopping.ErrNoChange) {
		t.Errorf("no change: %v %v", applied, err)
	}
	if applied, _ := s.UpdateOnce(ctx, nop, add); applied {
		t.Error("a no-change operation was applied twice")
	}
	bad, _ := shopping.ParseOpID("op-00000003")
	boom := errors.New("boom")
	if _, err := s.UpdateOnce(ctx, bad, func(shopping.List) (shopping.List, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if applied, err := s.UpdateOnce(ctx, bad, add); !applied || err != nil {
		t.Errorf("retry of a failed operation: %v %v", applied, err)
	}
}
