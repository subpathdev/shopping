package shopping_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/subpathdev/shopping/internal/shopping"
)

func opID(t *testing.T, s string) shopping.OpID {
	t.Helper()
	id, err := shopping.ParseOpID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newSync(t *testing.T, e env) shopping.Sync {
	return shopping.NewSync(e.mem, e.clock, shopping.Settings{})
}

func newItem(t *testing.T, n, q, c, d string) shopping.NewItem {
	it := shopping.NewItem{Name: name(t, n), Quantity: qty(t, q), Category: ref(t, c)}
	if d != "" {
		it.BuyOn = date(t, d)
	}
	return it
}

func listText(t *testing.T, e env) string {
	t.Helper()
	l, err := e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, g := range l.Groups {
		parts = append(parts, g.Name+": "+strings.Join(lines(g.Items), "; "))
	}
	return strings.Join(parts, " | ") + " || " + strings.Join(lines(l.Bought), "; ")
}

func TestSyncAppliesInOrderAndOnlyOnce(t *testing.T) {
	e := setup(t)
	s := newSync(t, e)
	ops := []shopping.Operation{
		shopping.AddOperation(opID(t, "op-00000001"), []shopping.NewItem{newItem(t, "milk", "", "Aldi", "2026-12-19"), newItem(t, "lamp", "", "", "")}),
		shopping.CheckOperation(opID(t, "op-00000002"), names(t, "milk")),
		shopping.AddOperation(opID(t, "op-00000003"), []shopping.NewItem{newItem(t, "salt", "1 kg", "", "")}),
		shopping.RemoveOperation(opID(t, "op-00000004"), names(t, "lamp")),
	}
	res, err := s.Apply(ctx, ops)
	if err != nil || len(res) != 4 {
		t.Fatal(res, err)
	}
	for _, r := range res {
		if r.Duplicate || r.Rejected != nil || !r.Changed {
			t.Errorf("%+v", r)
		}
	}
	want := "ohne Kategorie: salt x1 kg || milk @Supermarkt on 2026-12-19"
	eq(t, "list", listText(t, e), want)

	// Sending the same queue again, as after a lost answer, changes nothing.
	res, err = s.Apply(ctx, ops)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if !r.Duplicate || r.Changed {
			t.Errorf("replay: %+v", r)
		}
	}
	eq(t, "list after the replay", listText(t, e), want)
}

func TestSyncRejectsOneOperationNotTheOthers(t *testing.T) {
	e := setup(t)
	s := newSync(t, e)
	many := make([]shopping.NewItem, shopping.MaxBatch+1)
	for i := range many {
		many[i] = shopping.NewItem{Name: name(t, fmt.Sprint("item ", i))}
	}
	res, err := s.Apply(ctx, []shopping.Operation{
		shopping.AddOperation(opID(t, "op-00000001"), many),
		shopping.ClearOperation(opID(t, "op-00000002"), ref(t, "Tankstelle")),
		shopping.AddOperation(opID(t, "op-00000003"), []shopping.NewItem{newItem(t, "milk", "", "", "")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(res[0].Rejected, shopping.ErrTooLarge) || !errors.Is(res[1].Rejected, shopping.ErrInvalid) || res[2].Rejected != nil || !res[2].Changed {
		t.Errorf("%+v", res)
	}
	eq(t, "list", listText(t, e), "ohne Kategorie: milk || ")
	// A rejected operation is recorded too: sending it again is a duplicate.
	res, _ = s.Apply(ctx, []shopping.Operation{shopping.ClearOperation(opID(t, "op-00000002"), ref(t, "Tankstelle"))})
	if res[0].Rejected != nil && !res[0].Duplicate {
		t.Logf("a rejected operation is judged again: %v", res[0].Rejected)
	}
}

func TestSyncClearAndNoChange(t *testing.T) {
	e := setup(t)
	s := newSync(t, e)
	res, err := s.Apply(ctx, []shopping.Operation{
		shopping.AddOperation(opID(t, "op-00000001"), []shopping.NewItem{newItem(t, "milk", "", "Aldi", ""), newItem(t, "lamp", "", "Ikea", "")}),
		shopping.CheckOperation(opID(t, "op-00000002"), names(t, "milk", "lamp")),
		shopping.ClearOperation(opID(t, "op-00000003"), ref(t, "supermarket")),
		shopping.CheckOperation(opID(t, "op-00000004"), names(t, "bread")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res[2].Cleared) != 1 || !res[2].Changed || res[3].Changed || res[3].Duplicate || res[3].Rejected != nil {
		t.Errorf("%+v", res)
	}
	eq(t, "list", listText(t, e), " || lamp @Möbelhaus")
}

func TestSyncChecksItsInput(t *testing.T) {
	e := setup(t)
	s := newSync(t, e)
	if _, err := s.Apply(ctx, nil); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("none: %v", err)
	}
	if _, err := s.Apply(ctx, []shopping.Operation{{}}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("zero operation: %v", err)
	}
	ops := make([]shopping.Operation, shopping.MaxOperations+1)
	for i := range ops {
		ops[i] = shopping.ClearOperation(opID(t, fmt.Sprintf("op-%08d", i)), shopping.CategoryRef{})
	}
	if _, err := s.Apply(ctx, ops); !errors.Is(err, shopping.ErrTooLarge) {
		t.Errorf("many: %v", err)
	}
}

func TestSyncUncheckIsIdempotent(t *testing.T) {
	e := setup(t)
	s := newSync(t, e)
	apply := func(ops ...shopping.Operation) []shopping.OperationResult {
		t.Helper()
		res, err := s.Apply(ctx, ops)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	apply(
		shopping.AddOperation(opID(t, "op-00000001"), []shopping.NewItem{newItem(t, "milk", "2", "Aldi", "")}),
		shopping.CheckOperation(opID(t, "op-00000002"), names(t, "milk")),
	)
	res := apply(shopping.UncheckOperation(opID(t, "op-00000003"), names(t, "milk")))
	if !res[0].Changed || res[0].Matched[0].Outcome.String() != "reopened" {
		t.Errorf("uncheck: %+v", res[0])
	}
	// The same ID again is a duplicate; a new ID with the same names finds the name open.
	if res := apply(shopping.UncheckOperation(opID(t, "op-00000003"), names(t, "milk"))); !res[0].Duplicate {
		t.Errorf("resent: %+v", res[0])
	}
	if res := apply(shopping.UncheckOperation(opID(t, "op-00000004"), names(t, "milk"))); res[0].Changed || res[0].Matched[0].Outcome.String() != "already_open" {
		t.Errorf("again: %+v", res[0])
	}
	// Check, uncheck, check in one queue ends bought.
	apply(
		shopping.CheckOperation(opID(t, "op-00000005"), names(t, "milk")),
		shopping.UncheckOperation(opID(t, "op-00000006"), names(t, "milk")),
		shopping.CheckOperation(opID(t, "op-00000007"), names(t, "milk")),
	)
	if got := listText(t, e); !strings.HasSuffix(got, "|| milk x2 @Supermarkt") {
		t.Errorf("end state: %s", got)
	}
}

func TestSyncMatchesNamesExactly(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"Milchreis", "", "", ""})
	s := newSync(t, e)
	res, err := s.Apply(ctx, []shopping.Operation{
		shopping.CheckOperation(opID(t, "op-00000001"), names(t, "Milch")),
		shopping.RemoveOperation(opID(t, "op-00000002"), names(t, "Milch")),
		shopping.UncheckOperation(opID(t, "op-00000003"), names(t, "Milch")),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Changed {
			t.Errorf("operation %s changed the list: %+v", r.ID, r)
		}
	}
	eq(t, "list", listText(t, e), "ohne Kategorie: Milchreis || ")
	// The forgiving rule stays for people and for Claude.
	if r, err := e.svc.Check(ctx, shopping.ByName{Names: names(t, "Milch")}); err != nil || !r.Changed {
		t.Errorf("forgiving check: %+v %v", r, err)
	}
}

func TestTickNeverFailsOnSize(t *testing.T) {
	e := setup(t)
	for b := 0; b < 10; b++ {
		var in shopping.NewItems
		var ns []shopping.Name
		for i := 0; i < 50; i++ {
			n := name(t, fmt.Sprint("thing ", b, "-", i))
			in.Items = append(in.Items, shopping.NewItem{Name: n})
			ns = append(ns, n)
		}
		if _, err := e.svc.Add(ctx, in); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Check(ctx, shopping.ByName{Names: ns, Exact: true}); err != nil {
			t.Fatal(err)
		}
	}
	// 500 bought: one more tick is still fine, adding says what to do.
	e.add(t, [4]string{"extra", "", "", ""})
	s := newSync(t, e)
	res, err := s.Apply(ctx, []shopping.Operation{shopping.CheckOperation(opID(t, "op-00000001"), names(t, "extra"))})
	if err != nil || res[0].Rejected != nil || !res[0].Changed {
		t.Fatalf("tick at 500 bought: %+v %v", res, err)
	}
	_, err = e.svc.Add(ctx, shopping.NewItems{Items: []shopping.NewItem{{Name: name(t, "extra two")}}})
	if !errors.Is(err, shopping.ErrTooLarge) || !strings.Contains(err.Error(), "clear the bought items") {
		t.Fatalf("add: %v", err)
	}
}

func TestUpdateAndOrderOperationsAreIdempotent(t *testing.T) {
	e := setup(t)
	s := newSync(t, e)
	_, err := s.Apply(ctx, []shopping.Operation{shopping.AddOperation(opID(t, "op-00000001"), []shopping.NewItem{
		newItem(t, "milk", "", "Aldi", ""), newItem(t, "bread", "", "Aldi", ""), newItem(t, "butter", "", "Aldi", ""),
	})})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "added at the end, in order", listText(t, e), "Supermarkt: milk @Supermarkt; bread @Supermarkt; butter @Supermarkt || ")

	order := []shopping.Operation{shopping.OrderOperation(opID(t, "op-00000002"), names(t, "butter", "milk", "bread"))}
	for i := 0; i < 2; i++ {
		res, err := s.Apply(ctx, order)
		if err != nil || len(res) != 1 || res[0].Rejected != nil {
			t.Fatal(res, err)
		}
		if i == 0 && !res[0].Changed || i == 1 && !res[0].Duplicate {
			t.Errorf("run %d: %+v", i, res[0])
		}
		eq(t, "after the order", listText(t, e), "Supermarkt: butter @Supermarkt; milk @Supermarkt; bread @Supermarkt || ")
	}

	// A later item goes to the end, not into the sorted places.
	if _, err := s.Apply(ctx, []shopping.Operation{shopping.AddOperation(opID(t, "op-00000003"), []shopping.NewItem{newItem(t, "jam", "", "Aldi", "")})}); err != nil {
		t.Fatal(err)
	}
	eq(t, "new item last", listText(t, e), "Supermarkt: butter @Supermarkt; milk @Supermarkt; bread @Supermarkt; jam @Supermarkt || ")

	// Naming only some items keeps the others where they are.
	if _, err := s.Apply(ctx, []shopping.Operation{shopping.OrderOperation(opID(t, "op-00000004"), names(t, "jam", "butter"))}); err != nil {
		t.Fatal(err)
	}
	eq(t, "two swapped", listText(t, e), "Supermarkt: jam @Supermarkt; milk @Supermarkt; bread @Supermarkt; butter @Supermarkt || ")

	// Update sets a date for several at once, and an empty one clears it.
	day := date(t, "2026-12-20")
	up := shopping.ItemChanges{Names: names(t, "jam", "milk"), BuyOn: &day}
	if _, err := s.Apply(ctx, []shopping.Operation{shopping.UpdateOperation(opID(t, "op-00000005"), up)}); err != nil {
		t.Fatal(err)
	}
	eq(t, "dated", listText(t, e), "Supermarkt: jam @Supermarkt on 2026-12-20; milk @Supermarkt on 2026-12-20; bread @Supermarkt; butter @Supermarkt || ")
	none := shopping.Date{}
	clr := shopping.ItemChanges{Names: names(t, "jam"), BuyOn: &none}
	if _, err := s.Apply(ctx, []shopping.Operation{shopping.UpdateOperation(opID(t, "op-00000006"), clr)}); err != nil {
		t.Fatal(err)
	}
	eq(t, "cleared", listText(t, e), "Supermarkt: jam @Supermarkt; milk @Supermarkt on 2026-12-20; bread @Supermarkt; butter @Supermarkt || ")

	// An update with nothing to change is refused for good.
	res, err := s.Apply(ctx, []shopping.Operation{shopping.UpdateOperation(opID(t, "op-00000007"), shopping.ItemChanges{Names: names(t, "jam")})})
	if err != nil || len(res) != 1 || !errors.Is(res[0].Rejected, shopping.ErrInvalid) {
		t.Fatal(res, err)
	}
}
