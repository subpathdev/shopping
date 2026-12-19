package shopping_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/shopping/shoppingtest"
)

var ctx = shoppingtest.Context(context.Background())

type env struct {
	svc   shopping.Service
	mem   *shoppingtest.Memory
	clock *shoppingtest.Clock
}

func setup(t *testing.T) env {
	t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no time zone data:", err)
	}
	clock := shoppingtest.NewClock(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC))
	mem := shoppingtest.Seeded()
	return env{svc: shopping.NewService(mem, clock, shopping.Settings{Location: berlin}), mem: mem, clock: clock}
}

func name(t *testing.T, s string) shopping.Name {
	t.Helper()
	n, err := shopping.ParseName(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func names(t *testing.T, ss ...string) []shopping.Name {
	var out []shopping.Name
	for _, s := range ss {
		out = append(out, name(t, s))
	}
	return out
}

func ref(t *testing.T, s string) shopping.CategoryRef {
	t.Helper()
	r, err := shopping.ParseCategoryRef(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func date(t *testing.T, s string) shopping.Date {
	t.Helper()
	d, err := shopping.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func qty(t *testing.T, s string) shopping.Quantity {
	t.Helper()
	q, err := shopping.ParseQuantity(s)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func label(t *testing.T, s string) shopping.Label {
	t.Helper()
	l, err := shopping.ParseLabel(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func lang(t *testing.T, s string) shopping.Language {
	t.Helper()
	l, err := shopping.ParseLanguage(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// spec is a short way to write a new item: name, quantity, category, date.
func (e env) add(t *testing.T, specs ...[4]string) shopping.AddResult {
	t.Helper()
	var in shopping.NewItems
	for _, s := range specs {
		it := shopping.NewItem{Name: name(t, s[0]), Quantity: qty(t, s[1]), Category: ref(t, s[2])}
		if s[3] != "" {
			it.BuyOn = date(t, s[3])
		}
		in.Items = append(in.Items, it)
	}
	res, err := e.svc.Add(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// line is how a test reads an item: name, quantity, category, date.
func line(v shopping.ItemView) string {
	it := v.Item
	s := it.Name().String()
	if !it.Quantity().IsZero() {
		s += " x" + it.Quantity().String()
	}
	if v.Category != "" {
		s += " @" + v.Category
	}
	if !it.BuyOn().IsZero() {
		s += " on " + it.BuyOn().String()
	}
	if v.Overdue {
		s += " OVERDUE"
	}
	return s
}

func lines(vs []shopping.ItemView) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = line(v)
	}
	return out
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s:\n got  %v\n want %v", what, got, want)
	}
}

func TestParseValues(t *testing.T) {
	bad := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, shopping.ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", what, err)
		}
	}
	for _, s := range []string{"", "  ", "a\nb", strings.Repeat("x", 101)} {
		_, err := shopping.ParseName(s)
		bad("name "+s, err)
	}
	if n, err := shopping.ParseName("  Oat   MILK (1 l) "); err != nil || n.String() != "Oat MILK (1 l)" {
		t.Errorf("name: %v %v", n, err)
	}
	if _, err := shopping.ParseQuantity(strings.Repeat("1", 41)); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("quantity: %v", err)
	}
	for _, s := range []string{"", "12", "a\tb"} {
		_, err := shopping.ParseLabel(s)
		bad("label "+s, err)
	}
	for _, s := range []string{"", "d", "de_DE", "german", "1e"} {
		_, err := shopping.ParseLanguage(s)
		bad("language "+s, err)
	}
	if l, err := shopping.ParseLanguage(" DE-at "); err != nil || l.String() != "de-at" {
		t.Errorf("language: %v %v", l, err)
	}
	for _, s := range []string{"", "2026-13-01", "17.12.2026", "2026-12-1x"} {
		if s == "" {
			continue
		}
		_, err := shopping.ParseDate(s)
		bad("date "+s, err)
	}
	d1, d2 := date(t, "2026-12-19"), date(t, "2026-12-22")
	if !d1.Before(d2) || d2.Before(d1) || d1.Before(shopping.Date{}) || (shopping.Date{}).Before(d1) || !d2.After(d1) {
		t.Error("date order")
	}
	cases := map[string]string{"": "", "Aldi": "Aldi", " 3 ": "3", "Möbelhaus": "Möbelhaus"}
	for in, want := range cases {
		r, err := shopping.ParseCategoryRef(in)
		if err != nil || r.String() != want || r.IsZero() != (in == "") {
			t.Errorf("ref %q: %v %v", in, r, err)
		}
	}
	for _, s := range []string{"0", "99999999999999999999"} {
		_, err := shopping.ParseCategoryRef(s)
		bad("ref "+s, err)
	}
	for _, s := range []string{"", "short", "has space 1234", strings.Repeat("a", 65)} {
		_, err := shopping.ParseOpID(s)
		bad("op id "+s, err)
	}
	if _, err := shopping.ParseOpID("op-12345678"); err != nil {
		t.Error(err)
	}
	if _, err := shopping.ParseCategoryID(0); !errors.Is(err, shopping.ErrInvalid) {
		t.Error("category id 0")
	}
}

func TestAdd(t *testing.T) {
	e := setup(t)
	res := e.add(t,
		[4]string{"milk", "", "", ""},
		[4]string{"noodles", "2", "Aldi", "2026-12-19"},
		[4]string{"lamp", "", "furniture store", ""},
		[4]string{"paracetamol", "", "5", ""},
	)
	if !res.Changed || len(res.Known) != 0 {
		t.Errorf("result: %+v", res)
	}
	var got []string
	for _, en := range res.Entries {
		got = append(got, en.Outcome.String()+": "+line(en.Item))
	}
	eq(t, "entries", got, []string{
		"added: milk", "added: noodles x2 @Supermarkt on 2026-12-19", "added: lamp @Möbelhaus", "added: paracetamol @Apotheke",
	})

	// A second add: duplicates by name ignoring case and spacing.
	res = e.add(t, [4]string{" MILK ", "", "", ""}, [4]string{"noodles", "3", "", ""}, [4]string{"noodles", "3", "", ""},
		[4]string{"milk", "1 l", "drugstore", "2026-12-22"})
	got = nil
	for _, en := range res.Entries {
		s := en.Outcome.String() + ": " + line(en.Item)
		if en.Before.Item != nil {
			s += " (was " + line(en.Before) + ")"
		}
		got = append(got, s)
	}
	eq(t, "duplicates", got, []string{
		"already_listed: milk",
		"updated: noodles x3 @Supermarkt on 2026-12-19 (was noodles x2 @Supermarkt on 2026-12-19)",
		"already_listed: noodles x3 @Supermarkt on 2026-12-19",
		"updated: milk x1 l @Drogerie on 2026-12-22 (was milk)",
	})
	l, err := e.svc.List(ctx, shopping.ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, g := range l.Groups {
		n += len(g.Items)
	}
	if n != 4 {
		t.Errorf("the list has %d items, want 4", n)
	}
}

func TestAddUnknownCategoryKeepsTheItem(t *testing.T) {
	e := setup(t)
	res := e.add(t, [4]string{"bike lock", "", "Fahrradladen", ""}, [4]string{"salt", "", "supermarket", ""})
	if res.Entries[0].Outcome.String() != "added" || res.Entries[0].UnknownCategory.String() != "Fahrradladen" ||
		res.Entries[0].Item.Category != "" || !res.Entries[1].UnknownCategory.IsZero() {
		t.Errorf("entries: %+v", res.Entries)
	}
	if len(res.Known) != 5 || res.Known[0].Name.String() != "Supermarkt" || res.Known[0].ID.Int64() != 1 {
		t.Errorf("known categories: %+v", res.Known)
	}
	// An open item named with an unknown category keeps its old one.
	res = e.add(t, [4]string{"salt", "1 kg", "Fahrradladen", ""})
	if res.Entries[0].Outcome.String() != "updated" || res.Entries[0].Item.Category != "Supermarkt" || res.Entries[0].UnknownCategory.IsZero() {
		t.Errorf("entry: %+v", res.Entries[0])
	}
}

func TestAddLimits(t *testing.T) {
	e := setup(t)
	if _, err := e.svc.Add(ctx, shopping.NewItems{}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("empty: %v", err)
	}
	if _, err := e.svc.Add(ctx, shopping.NewItems{Items: []shopping.NewItem{{}}}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("zero item: %v", err)
	}
	var many shopping.NewItems
	for i := 0; i <= shopping.MaxBatch; i++ {
		many.Items = append(many.Items, shopping.NewItem{Name: name(t, fmt.Sprint("item ", i))})
	}
	if _, err := e.svc.Add(ctx, many); !errors.Is(err, shopping.ErrTooLarge) {
		t.Errorf("batch: %v", err)
	}
	// 500 open items is the most; nothing of a call that would exceed it is added.
	for b := 0; b < 10; b++ {
		var in shopping.NewItems
		for i := 0; i < 50; i++ {
			in.Items = append(in.Items, shopping.NewItem{Name: name(t, fmt.Sprint("thing ", b, "-", i))})
		}
		if _, err := e.svc.Add(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.Add(ctx, shopping.NewItems{Items: []shopping.NewItem{{Name: name(t, "one too many")}}}); !errors.Is(err, shopping.ErrTooLarge) {
		t.Errorf("500: %v", err)
	}
}

func TestList(t *testing.T) {
	e := setup(t)
	e.add(t,
		[4]string{"milk", "", "", ""},
		[4]string{"noodles", "", "Supermarkt", "2026-12-22"},
		[4]string{"juice", "2", "supermarket", "2026-12-19"},
		[4]string{"coffee", "", "Aldi", ""},
		[4]string{"lamp", "", "Ikea", ""},
		[4]string{"soap", "", "Drogerie", "2026-12-16"},
	)
	l, err := e.svc.List(ctx, shopping.ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range l.Groups {
		got = append(got, g.Name+": "+strings.Join(lines(g.Items), "; "))
	}
	eq(t, "default language", got, []string{
		// The order of a group is the manual order: items go to the end as they come.
		"Supermarkt: noodles @Supermarkt on 2026-12-22; juice x2 @Supermarkt on 2026-12-19; coffee @Supermarkt",
		"Drogerie: soap @Drogerie on 2026-12-16 OVERDUE",
		"Möbelhaus: lamp @Möbelhaus",
		"ohne Kategorie: milk",
	})
	if l.Language.String() != "de" || l.Today.String() != "2026-12-17" {
		t.Errorf("language %v today %v", l.Language, l.Today)
	}

	l, _ = e.svc.List(ctx, shopping.ListQuery{Language: lang(t, "en"), OnOrBefore: date(t, "2026-12-19")})
	got = nil
	for _, g := range l.Groups {
		got = append(got, g.Name+": "+strings.Join(lines(g.Items), "; "))
	}
	eq(t, "english, due by the 19th", got, []string{
		"supermarket: juice x2 @supermarket on 2026-12-19; coffee @supermarket",
		"drugstore: soap @drugstore on 2026-12-16 OVERDUE",
		"furniture store: lamp @furniture store",
		"no category yet: milk",
	})

	l, _ = e.svc.List(ctx, shopping.ListQuery{Category: ref(t, "Rewe")})
	if len(l.Groups) != 1 || l.Groups[0].Category.Int64() != 1 || len(l.Groups[0].Items) != 3 {
		t.Errorf("by alias: %+v", l.Groups)
	}
	if _, err := e.svc.List(ctx, shopping.ListQuery{Category: ref(t, "Tankstelle")}); !errors.Is(err, shopping.ErrInvalid) || !strings.Contains(err.Error(), "Supermarkt (1)") {
		t.Errorf("unknown category: %v", err)
	}
	// A language the category has no name in falls back to the default.
	l, _ = e.svc.List(ctx, shopping.ListQuery{Language: lang(t, "fr"), Category: ref(t, "1")})
	if l.Groups[0].Name != "Supermarkt" {
		t.Errorf("fallback: %q", l.Groups[0].Name)
	}
}

func TestListBought(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"milk", "", "Aldi", ""}, [4]string{"lamp", "", "Ikea", ""})
	if _, err := e.svc.Check(ctx, shopping.ByName{Names: names(t, "milk")}); err != nil {
		t.Fatal(err)
	}
	l, _ := e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	eq(t, "bought", lines(l.Bought), []string{"milk @Supermarkt"})
	if len(l.Groups) != 1 {
		t.Errorf("groups: %+v", l.Groups)
	}
	l, _ = e.svc.List(ctx, shopping.ListQuery{})
	if l.Bought != nil {
		t.Error("bought items listed unasked")
	}
}

func TestCategories(t *testing.T) {
	e := setup(t)
	got, err := e.svc.Categories(ctx, lang(t, "en"))
	if err != nil || len(got) != 5 {
		t.Fatal(got, err)
	}
	eq(t, "furniture in en", fmt.Sprint(got[2].Name, " ", got[2].Aliases, " ", got[2].Language), "furniture store [Ikea] en")
	got, _ = e.svc.Categories(ctx, shopping.Language{})
	eq(t, "supermarket in the default", fmt.Sprint(got[0].Name, " ", got[0].Aliases, " ", got[0].ID), "Supermarkt [Aldi Rewe Lidl] 1")
	got, _ = e.svc.Categories(ctx, lang(t, "fr"))
	if got[0].Language.String() != "de" {
		t.Errorf("fallback language: %v", got[0].Language)
	}
}

func TestSaveCategory(t *testing.T) {
	e := setup(t)
	save := func(names map[shopping.Language][]shopping.Label, cat string) (shopping.SavedCategory, error) {
		return e.svc.SaveCategory(ctx, shopping.SaveCategory{Names: names, Category: ref(t, cat)})
	}
	pets := map[shopping.Language][]shopping.Label{
		lang(t, "de"): {label(t, "Tierbedarf"), label(t, "Fressnapf")},
		lang(t, "en"): {label(t, "pet shop")},
	}
	got, err := save(pets, "")
	if err != nil || got.Outcome.String() != "created" || got.Category.ID.Int64() != 6 || got.Category.Name.String() != "Tierbedarf" ||
		fmt.Sprint(got.Category.Aliases) != "[Fressnapf]" || len(got.Added) != 3 {
		t.Fatalf("create: %+v %v", got, err)
	}
	// The new category works in every language right away.
	res := e.add(t, [4]string{"cat food", "", "pet shop", ""}, [4]string{"leash", "", "Fressnapf", ""})
	if res.Entries[0].Item.Category != "Tierbedarf" || res.Entries[1].Item.Category != "Tierbedarf" {
		t.Errorf("items: %v", lines([]shopping.ItemView{res.Entries[0].Item, res.Entries[1].Item}))
	}
	// Add a language and an alias to an existing category, found by an alias.
	got, err = save(map[shopping.Language][]shopping.Label{lang(t, "fr"): {label(t, "animalerie")}, lang(t, "en"): {label(t, "pets"), label(t, "PET SHOP")}}, "Fressnapf")
	if err != nil || got.Outcome.String() != "extended" || got.Category.ID.Int64() != 6 || len(got.Added) != 2 {
		t.Fatalf("extend: %+v %v", got, err)
	}
	cats, _ := e.svc.Categories(ctx, lang(t, "en"))
	eq(t, "aliases in en", cats[5].Aliases, "[pets]")
	// The same names again change nothing.
	got, err = save(pets, "6")
	if err != nil || got.Outcome.String() != "unchanged" || got.Category.ID.Int64() != 6 {
		t.Fatalf("again: %+v %v", got, err)
	}
	// A name of another category is refused, in any language and any case.
	for _, c := range []struct{ lang, name, cat string }{{"de", "aldi", "6"}, {"en", "Supermarkt", "6"}, {"fr", "pharmacy", ""}} {
		_, err = save(map[shopping.Language][]shopping.Label{lang(t, c.lang): {label(t, c.name)}}, c.cat)
		if !errors.Is(err, shopping.ErrConflict) {
			t.Errorf("%v: want conflict, got %v", c, err)
		}
	}
	// The same name in two languages of one category is fine (Ikea).
	if _, err = save(map[shopping.Language][]shopping.Label{lang(t, "fr"): {label(t, "ikea")}}, "Möbelhaus"); err != nil {
		t.Error(err)
	}
	if _, err = save(pets, "Tankstelle"); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("unknown target: %v", err)
	}
	if _, err = save(nil, ""); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("no names: %v", err)
	}
	// Nothing was half-done by the refused calls.
	cats, _ = e.svc.Categories(ctx, lang(t, "de"))
	if len(cats) != 6 {
		t.Errorf("%d categories", len(cats))
	}
}

func TestCheck(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"milk", "", "", ""}, [4]string{"milk chocolate", "", "", ""}, [4]string{"oat drink", "", "", ""}, [4]string{"noodles", "", "", ""})
	res, err := e.svc.Check(ctx, shopping.ByName{Names: names(t, "MILK", "choc", "milk", "oat", "bread")})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, en := range res.Entries {
		got = append(got, en.Name.String()+" "+en.Outcome.String()+" "+strings.Join(lines(en.Items), ","))
	}
	// "MILK" is an exact name; "milk" again is already bought, the same call.
	eq(t, "entries", got, []string{
		"MILK checked milk", "choc checked milk chocolate", "milk already_bought milk", "oat checked oat drink", "bread not_found ",
	})
	if !res.Changed {
		t.Error("not changed")
	}
	// Order does not matter: "mil" is ambiguous against the list as it was.
	e = setup(t)
	e.add(t, [4]string{"milk", "", "", ""}, [4]string{"milk chocolate", "", "", ""})
	for _, order := range [][]string{{"milk chocolate", "mil"}, {"mil", "milk chocolate"}} {
		e2 := setup(t)
		e2.add(t, [4]string{"milk", "", "", ""}, [4]string{"milk chocolate", "", "", ""})
		res, _ = e2.svc.Check(ctx, shopping.ByName{Names: names(t, order...)})
		for _, en := range res.Entries {
			if en.Name.String() == "mil" && (en.Outcome.String() != "ambiguous" || len(en.Items) != 2) {
				t.Errorf("%v: %+v", order, en)
			}
		}
	}
	// Nothing to do: not changed.
	res, err = e.svc.Check(ctx, shopping.ByName{Names: names(t, "bread")})
	if err != nil || res.Changed {
		t.Errorf("no match: %+v %v", res, err)
	}
	if _, err = e.svc.Check(ctx, shopping.ByName{}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("no names: %v", err)
	}
}

func TestCheckedItemsKeepTheirFields(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"milk", "2", "Aldi", "2026-12-19"})
	e.clock.Advance(time.Hour)
	if _, err := e.svc.Check(ctx, shopping.ByName{Names: names(t, "milk")}); err != nil {
		t.Fatal(err)
	}
	l, _ := e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	b := l.Bought[0].Item
	if line(l.Bought[0]) != "milk x2 @Supermarkt on 2026-12-19" || !b.IsBought() || b.BoughtAt().Sub(b.AddedAt()) != time.Hour {
		t.Errorf("%s bought %v added %v", line(l.Bought[0]), b.BoughtAt(), b.AddedAt())
	}
	// A bought item does not count as listed: the name can be added again.
	res := e.add(t, [4]string{"milk", "", "", ""})
	if res.Entries[0].Outcome.String() != "added" {
		t.Errorf("%+v", res.Entries[0])
	}
}

func TestUpdate(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"lamp", "", "", ""}, [4]string{"noodles", "", "Aldi", ""}, [4]string{"milk", "", "", ""}, [4]string{"milk chocolate", "", "", ""})
	ptr := func(r shopping.CategoryRef) *shopping.CategoryRef { return &r }
	day := func(s string) *shopping.Date { d := date(t, s); return &d }
	run := func(u shopping.ItemChanges) []string {
		t.Helper()
		res, err := e.svc.Update(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, en := range res.Entries {
			got = append(got, en.Name.String()+" "+en.Outcome.String()+" "+strings.Join(lines(en.Items), ","))
		}
		return got
	}
	eq(t, "category", run(shopping.ItemChanges{Names: names(t, "lamp", "noodles"), Category: ptr(ref(t, "Möbelhaus"))}),
		[]string{"lamp updated lamp @Möbelhaus", "noodles updated noodles @Möbelhaus"})
	eq(t, "date, unchanged, not found, ambiguous", run(shopping.ItemChanges{Names: names(t, "noodles", "lamp", "bread", "milk "), BuyOn: day("2026-12-22")}),
		[]string{"noodles updated noodles @Möbelhaus on 2026-12-22", "lamp updated lamp @Möbelhaus on 2026-12-22", "bread not_found ", "milk updated milk on 2026-12-22"})
	eq(t, "same again", run(shopping.ItemChanges{Names: names(t, "lamp"), BuyOn: day("2026-12-22")}), []string{"lamp unchanged lamp @Möbelhaus on 2026-12-22"})
	clear := shopping.CategoryRef{}
	q := qty(t, "2")
	eq(t, "clear", run(shopping.ItemChanges{Names: names(t, "lamp"), Category: &clear, BuyOn: &shopping.Date{}, Quantity: &q}), []string{"lamp updated lamp x2"})
	eq(t, "ambiguous", run(shopping.ItemChanges{Names: names(t, "mil", "chocolate"), Quantity: &q})[0], "mil ambiguous milk on 2026-12-22,milk chocolate x2")

	// An unknown category changes nothing for the item, and is reported.
	res, err := e.svc.Update(ctx, shopping.ItemChanges{Names: names(t, "lamp"), Category: ptr(ref(t, "Tankstelle")), Quantity: &q, BuyOn: day("2026-12-24")})
	if err != nil || res.Changed || res.Entries[0].Outcome.String() != "unknown_category" || len(res.Known) != 5 || line(res.Entries[0].Items[0]) != "lamp x2" {
		t.Errorf("unknown: %+v %v", res, err)
	}
	if _, err := e.svc.Update(ctx, shopping.ItemChanges{Names: names(t, "lamp")}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("nothing to change: %v", err)
	}
	// Bought items are not updated.
	check(t, e, names(t, "lamp"))
	if got := run(shopping.ItemChanges{Names: names(t, "lamp"), Quantity: &q}); got[0] != "lamp not_found " {
		t.Errorf("bought: %v", got)
	}
}

func TestRemove(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"milk", "", "", ""}, [4]string{"oat drink", "", "", ""}, [4]string{"noodles", "", "", ""})
	check(t, e, names(t, "oat"))
	e.add(t, [4]string{"oat drink", "", "", ""}) // open and bought at once
	res, err := e.svc.Remove(ctx, shopping.ByName{Names: names(t, "oat drink", "noo", "bread", "o")})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, en := range res.Entries {
		got = append(got, en.Name.String()+" "+en.Outcome.String()+" "+fmt.Sprint(len(en.Items)))
	}
	eq(t, "entries", got, []string{"oat drink removed 2", "noo removed 1", "bread not_found 0", "o ambiguous 2"})
	l, _ := e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	eq(t, "left", lines(l.Groups[0].Items), []string{"milk"})
	if len(l.Bought) != 0 {
		t.Errorf("bought: %v", lines(l.Bought))
	}
}

func TestClearBought(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"milk", "", "Aldi", ""}, [4]string{"soap", "", "dm", ""}, [4]string{"lamp", "", "", ""}, [4]string{"salt", "", "", ""})
	check(t, e, names(t, "milk", "soap", "lamp"))
	res, err := e.svc.ClearBought(ctx, shopping.ClearQuery{Category: ref(t, "supermarket")})
	if err != nil || !res.Changed || fmt.Sprint(lines(res.Items)) != "[milk @Supermarkt]" {
		t.Fatalf("one category: %+v %v", res, err)
	}
	l, _ := e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	eq(t, "bought left", lines(l.Bought), []string{"soap @Drogerie", "lamp"})
	if _, err = e.svc.ClearBought(ctx, shopping.ClearQuery{Category: ref(t, "Tankstelle")}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("unknown: %v", err)
	}
	res, err = e.svc.ClearBought(ctx, shopping.ClearQuery{})
	if err != nil || len(res.Items) != 2 {
		t.Fatalf("all: %+v %v", res, err)
	}
	res, err = e.svc.ClearBought(ctx, shopping.ClearQuery{})
	if err != nil || res.Changed || len(res.Items) != 0 {
		t.Errorf("nothing left: %+v %v", res, err)
	}
	// The history stays, hidden.
	h := e.mem.History()
	if len(h) != 3 || h[0].ArchivedAt().IsZero() || h[0].BoughtAt().IsZero() {
		t.Errorf("history: %d", len(h))
	}
	l, _ = e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	if len(l.Bought) != 0 || len(l.Groups) != 1 {
		t.Errorf("list: %+v", l)
	}
	// An archived name can be added again.
	if res := e.add(t, [4]string{"milk", "", "", ""}); res.Entries[0].Outcome.String() != "added" {
		t.Error("milk")
	}
}

func TestRestoreShopRefusesWhatTheRulesCannotProduce(t *testing.T) {
	cat := func(id int64, label string) shopping.Category {
		cid, _ := shopping.ParseCategoryID(id)
		c, err := shopping.RestoreCategory(cid, map[shopping.Language][]shopping.Label{lang(t, "de"): {label2(t, label)}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	open, _ := shopping.ParseStatus("open")
	archived, _ := shopping.ParseStatus("archived")
	it := func(id int64, n string, st shopping.Status, c int64) shopping.Item {
		iid, _ := shopping.ParseItemID(id)
		cid, _ := shopping.ParseCategoryID(max(c, 1))
		if c == 0 {
			cid = shopping.CategoryID{}
		}
		i, err := shopping.RestoreItem(shopping.ItemRecord{ID: iid, Name: name(t, n), Status: st, AddedAt: now, Category: cid})
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	for what, c := range map[string]struct {
		cats  []shopping.Category
		items []shopping.Item
		want  error
	}{
		"open name twice":     {nil, []shopping.Item{it(1, "milk", open, 0), it(2, "MILK", open, 0)}, shopping.ErrInvalid},
		"unknown category":    {[]shopping.Category{cat(1, "a")}, []shopping.Item{it(1, "milk", open, 2)}, shopping.ErrInvalid},
		"archived item":       {nil, []shopping.Item{it(1, "milk", archived, 0)}, shopping.ErrInvalid},
		"name in two":         {[]shopping.Category{cat(1, "Aldi"), cat(2, "aldi")}, nil, shopping.ErrConflict},
		"same category twice": {[]shopping.Category{cat(1, "a"), cat(1, "b")}, nil, shopping.ErrInvalid},
	} {
		if _, err := shopping.RestoreShop(c.cats, c.items, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := shopping.RestoreItem(shopping.ItemRecord{}); !errors.Is(err, shopping.ErrInvalid) {
		t.Error("zero item")
	}
	if _, err := shopping.RestoreCategory(shopping.CategoryID{}, nil); !errors.Is(err, shopping.ErrInvalid) {
		t.Error("zero category")
	}
	if _, err := shopping.ParseStatus("lost"); !errors.Is(err, shopping.ErrInvalid) {
		t.Error("status")
	}
}

func label2(t *testing.T, s string) shopping.Label { return label(t, s) }

// check ticks the names off and fails the test on an error.
func check(t *testing.T, e env, ns []shopping.Name) {
	t.Helper()
	if _, err := e.svc.Check(ctx, shopping.ByName{Names: ns}); err != nil {
		t.Fatal(err)
	}
}

func TestReopen(t *testing.T) {
	e := setup(t)
	e.add(t, [4]string{"milk", "2", "Aldi", "2026-12-19"}, [4]string{"lamp", "", "", ""})
	no, yes := false, true
	run := func(u shopping.ItemChanges) []string {
		t.Helper()
		res, err := e.svc.Update(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, en := range res.Entries {
			got = append(got, en.Name.String()+" "+en.Outcome.String()+" "+strings.Join(lines(en.Items), ","))
		}
		return got
	}
	// Nothing bought yet: the name is on the list already, a nonsense name is not found.
	eq(t, "not bought", run(shopping.ItemChanges{Names: names(t, "milk", "bread"), Bought: &no}),
		[]string{"milk already_open milk x2 @Supermarkt on 2026-12-19", "bread not_found "})
	check(t, e, names(t, "milk"))
	eq(t, "reopen keeps its fields", run(shopping.ItemChanges{Names: names(t, "milk"), Bought: &no}), []string{"milk reopened milk x2 @Supermarkt on 2026-12-19"})
	l, _ := e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	if len(l.Bought) != 0 || len(l.Groups) != 2 {
		t.Errorf("after reopen: %+v", l)
	}
	// Repeating it, as a resent queue would: the name is open, nothing changes.
	res, err := e.svc.Update(ctx, shopping.ItemChanges{Names: names(t, "milk"), Bought: &no})
	if err != nil || res.Changed || res.Entries[0].Outcome.String() != "already_open" {
		t.Errorf("repeat: %+v %v", res, err)
	}
	// Reopening can change fields in the same call, and a name bought twice comes back once, the last one.
	check(t, e, names(t, "milk"))
	e.clock.Advance(time.Hour)
	e.add(t, [4]string{"milk", "1", "", ""})
	check(t, e, names(t, "milk"))
	q := qty(t, "3")
	got := run(shopping.ItemChanges{Names: names(t, "milk"), Bought: &no, Quantity: &q})
	if len(got) != 1 || !strings.HasPrefix(got[0], "milk reopened milk x3") {
		t.Errorf("twice bought: %v", got)
	}
	l, _ = e.svc.List(ctx, shopping.ListQuery{IncludeBought: true})
	if len(l.Bought) != 1 || line(l.Bought[0]) != "milk x2 @Supermarkt on 2026-12-19" {
		t.Errorf("the older purchase stays bought: %+v", l.Bought)
	}
	// An open name blocks a second reopen.
	e.add(t, [4]string{"lamp", "", "", ""})
	if got := run(shopping.ItemChanges{Names: names(t, "lamp"), Bought: &no}); got[0] != "lamp already_open lamp" {
		t.Errorf("open lamp: %v", got)
	}
	// bought true is a check that can change fields too.
	eq(t, "bought true", run(shopping.ItemChanges{Names: names(t, "lamp"), Bought: &yes}), []string{"lamp updated lamp"})
}
