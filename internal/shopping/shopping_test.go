package shopping

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func item(t *testing.T, name, qty, cat string) Item {
	t.Helper()
	n, err := ParseName(name)
	if err != nil {
		t.Fatal(err)
	}
	q, err := ParseQuantity(qty)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseCategory(cat)
	if err != nil {
		t.Fatal(err)
	}
	return NewItem(n, q, c)
}

func names(t *testing.T, in ...string) []Name {
	t.Helper()
	var out []Name
	for _, s := range in {
		n, err := ParseName(s)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// memStore is a ShoppingList in memory. It counts the stores and can report
// that the list changed meanwhile.
type memStore struct {
	list    List
	stores  int
	changed int // answer ErrChanged this many times first
}

func (m *memStore) Load(context.Context) (List, error) {
	if m.list == nil {
		return EmptyList(), nil
	}
	return m.list, nil
}

func (m *memStore) Update(_ context.Context, change func(List) (List, error)) error {
	cur, _ := m.Load(context.Background())
	next, err := change(cur)
	if err != nil {
		return err
	}
	if m.changed > 0 {
		m.changed--
		return ErrChanged
	}
	m.list = next
	m.stores++
	return nil
}

func seeded(t *testing.T, open []Item, bought []Item) (*memStore, Service) {
	t.Helper()
	l, err := RestoreList(open, bought)
	if err != nil {
		t.Fatal(err)
	}
	m := &memStore{list: l}
	return m, NewService(m)
}

func line(items []Item) string {
	var s []string
	for _, i := range items {
		s = append(s, i.String())
	}
	return strings.Join(s, "|")
}

func TestParseValues(t *testing.T) {
	for _, in := range []string{"", "  ", "milk (1 l)", "[ ] milk", "a]b", "line\nbreak", strings.Repeat("x", 101), "tab\there"} {
		if _, err := ParseName(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseName(%q) = %v", in, err)
		}
	}
	if n, err := ParseName("  Oat   Milk "); err != nil || n.String() != "Oat Milk" {
		t.Errorf("ParseName = %q, %v", n, err)
	}
	for _, in := range []string{"1 (kg)", "[x]", strings.Repeat("1", 41), "a\nb"} {
		if _, err := ParseQuantity(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseQuantity(%q) = %v", in, err)
		}
	}
	if q, err := ParseQuantity(""); err != nil || !q.IsZero() {
		t.Errorf("ParseQuantity(\"\") = %v, %v", q, err)
	}
	for in, want := range map[string]string{"": "Other", "other": "Other", " OTHER ": "Other", "Dairy": "Dairy", "dry  goods": "dry goods"} {
		if c, err := ParseCategory(in); err != nil || c.String() != want {
			t.Errorf("ParseCategory(%q) = %q, %v; want %q", in, c, err, want)
		}
	}
	for _, in := range []string{"#tag", "a\nb", strings.Repeat("c", 41)} {
		if _, err := ParseCategory(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseCategory(%q) = %v", in, err)
		}
	}
	if !(Item{}).IsZero() || !(Name{}).IsZero() {
		t.Error("zero values are not zero")
	}
}

func TestRestoreList(t *testing.T) {
	milk := item(t, "milk", "", "Dairy")
	if _, err := RestoreList([]Item{milk, item(t, "MILK", "", "")}, nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("duplicate open name: %v", err)
	}
	if _, err := RestoreList([]Item{{}}, nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("zero item: %v", err)
	}
	// Bought items may repeat and keep no category.
	l, err := RestoreList(nil, []Item{milk, milk})
	if err != nil || len(l.Bought()) != 2 || l.Bought()[0].Category().String() != "Other" {
		t.Errorf("bought = %v, %v", l.Bought(), err)
	}
	many := make([]Item, maxItems+1)
	for i := range many {
		many[i] = item(t, "item "+strings.Repeat("x", i%7)+string(rune('a'+i/26))+string(rune('a'+i%26)), "", "")
	}
	if _, err := RestoreList(nil, many); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too many: %v", err)
	}
}

func TestAdd(t *testing.T) {
	ctx := context.Background()
	t.Run("new items, one store, default category", func(t *testing.T) {
		m, s := seeded(t, nil, nil)
		res, err := s.Add(ctx, NewItems{Items: []Item{item(t, "milk", "1 l", "Dairy"), item(t, "Muskatnuss", "", "")}})
		if err != nil {
			t.Fatal(err)
		}
		if m.stores != 1 || !res.Changed {
			t.Errorf("stores = %d, changed %v", m.stores, res.Changed)
		}
		if len(res.Entries) != 2 || res.Entries[0].Outcome != outcomeAdded || res.Entries[1].Item.Category().String() != "Other" {
			t.Errorf("entries = %+v", res.Entries)
		}
	})
	t.Run("duplicate is reported and changes nothing", func(t *testing.T) {
		m, s := seeded(t, []Item{item(t, "milk", "1 l", "Dairy")}, nil)
		res, err := s.Add(ctx, NewItems{Items: []Item{item(t, "MILK", "", "Drinks"), item(t, "milk", "1 l", "")}})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entries {
			if e.Outcome != outcomeAlreadyListed || e.Item.Category().String() != "Dairy" {
				t.Errorf("entry %+v", e)
			}
		}
		if m.stores != 0 || res.Changed {
			t.Errorf("stored: %d %v", m.stores, res.Changed)
		}
	})
	t.Run("a quantity replaces the old one", func(t *testing.T) {
		m, s := seeded(t, []Item{item(t, "milk", "1 l", "Dairy")}, nil)
		res, err := s.Add(ctx, NewItems{Items: []Item{item(t, "milk", "2 l", "")}})
		if err != nil {
			t.Fatal(err)
		}
		e := res.Entries[0]
		if e.Outcome != outcomeUpdated || e.Previous.String() != "1 l" || e.Item.Quantity().String() != "2 l" {
			t.Errorf("entry %+v", e)
		}
		if got := line(m.list.Open()); got != "milk (2 l)" || m.stores != 1 {
			t.Errorf("list %q, stores %d", got, m.stores)
		}
	})
	t.Run("same name twice in one call, category spelling kept", func(t *testing.T) {
		m, s := seeded(t, []Item{item(t, "butter", "", "Dairy")}, nil)
		res, err := s.Add(ctx, NewItems{Items: []Item{item(t, "cheese", "", "dairy"), item(t, "Cheese", "200 g", "")}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Entries[0].Outcome != outcomeAdded || res.Entries[0].Item.Category().String() != "Dairy" || res.Entries[1].Outcome != outcomeUpdated {
			t.Errorf("entries %+v", res.Entries)
		}
		if got := line(m.list.Open()); got != "butter|cheese (200 g)" {
			t.Errorf("list %q", got)
		}
	})
	t.Run("a bought item can be added again", func(t *testing.T) {
		m, s := seeded(t, nil, []Item{item(t, "milk", "", "")})
		if _, err := s.Add(ctx, NewItems{Items: []Item{item(t, "milk", "", "")}}); err != nil {
			t.Fatal(err)
		}
		if len(m.list.Open()) != 1 || len(m.list.Bought()) != 1 {
			t.Errorf("list %v %v", m.list.Open(), m.list.Bought())
		}
	})
	t.Run("input limits", func(t *testing.T) {
		_, s := seeded(t, nil, nil)
		if _, err := s.Add(ctx, NewItems{}); !errors.Is(err, ErrInvalid) {
			t.Errorf("empty: %v", err)
		}
		if _, err := s.Add(ctx, NewItems{Items: []Item{{}}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("zero item: %v", err)
		}
		over := make([]Item, MaxBatch+1)
		for i := range over {
			over[i] = item(t, "x", "", "")
		}
		if _, err := s.Add(ctx, NewItems{Items: over}); !errors.Is(err, ErrTooLarge) {
			t.Errorf("batch: %v", err)
		}
	})
}

func TestMatching(t *testing.T) {
	items := []Item{item(t, "milk", "", ""), item(t, "oat milk", "", ""), item(t, "butter", "", ""), item(t, "Tomato ketchup", "", ""), item(t, "Tomatoes", "", "")}
	for _, tc := range []struct {
		query string
		hits  []int
		cands []string
	}{
		{"milk", []int{0}, nil},                              // exact wins over the substring in "oat milk"
		{"MILK ", []int{0}, nil},                             // case and spacing
		{"butt", []int{2}, nil},                              // unique prefix
		{"chup", []int{3}, nil},                              // unique substring
		{"tom", nil, []string{"Tomato ketchup", "Tomatoes"}}, // ambiguous
		{"mil", nil, []string{"milk", "oat milk"}},
		{"bread", nil, nil}, // none
	} {
		q := names(t, tc.query)[0]
		hits, cands := match(items, q)
		var got []string
		for _, c := range cands {
			got = append(got, c.Name().String())
		}
		if !slices.Equal(hits, tc.hits) || !slices.Equal(got, tc.cands) {
			t.Errorf("match(%q) = %v %v; want %v %v", tc.query, hits, got, tc.hits, tc.cands)
		}
	}
}

func TestCheck(t *testing.T) {
	ctx := context.Background()
	open := []Item{item(t, "milk", "1 l", "Dairy"), item(t, "oat milk", "", "Dairy"), item(t, "ketchup", "", ""), item(t, "butter", "", "Dairy")}
	t.Run("moves matches, reports the rest, applies what is clear", func(t *testing.T) {
		m, s := seeded(t, open, []Item{item(t, "sugar", "", "")})
		res, err := s.Check(ctx, ByName{Names: names(t, "ketchup", "oat", "mil", "sugar", "bread", "butt")})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range res.Entries {
			got = append(got, e.Name.String()+":"+e.Outcome.String())
		}
		want := []string{"ketchup:checked", "oat:checked", "mil:ambiguous", "sugar:already_bought", "bread:not_found", "butt:checked"}
		if !slices.Equal(got, want) {
			t.Errorf("results %v; want %v", got, want)
		}
		if c := res.Entries[2].Items; len(c) != 2 {
			t.Errorf("candidates %v", c)
		}
		if line(m.list.Open()) != "milk (1 l)" || line(m.list.Bought()) != "sugar|ketchup|oat milk|butter" || m.stores != 1 {
			t.Errorf("open %q bought %q stores %d", line(m.list.Open()), line(m.list.Bought()), m.stores)
		}
		if m.list.Bought()[3].Category().String() != "Other" {
			t.Error("a bought item kept its category")
		}
	})
	t.Run("nothing to change stores nothing", func(t *testing.T) {
		m, s := seeded(t, open, nil)
		res, err := s.Check(ctx, ByName{Names: names(t, "mil", "bread")})
		if err != nil || res.Changed || m.stores != 0 || len(res.Entries) != 2 {
			t.Errorf("res %+v err %v stores %d", res, err, m.stores)
		}
	})
	t.Run("the order of the names does not matter", func(t *testing.T) {
		_, s := seeded(t, open, nil)
		res, err := s.Check(ctx, ByName{Names: names(t, "oat", "mil")})
		if err != nil || res.Entries[0].Outcome != outcomeChecked || res.Entries[1].Outcome != outcomeAmbiguous {
			t.Errorf("res %+v err %v", res.Entries, err)
		}
	})
	t.Run("the same item twice in one call", func(t *testing.T) {
		_, s := seeded(t, open, nil)
		res, err := s.Check(ctx, ByName{Names: names(t, "ketchup", "KETCHUP")})
		if err != nil || res.Entries[0].Outcome != outcomeChecked || res.Entries[1].Outcome != outcomeAlreadyBought {
			t.Errorf("res %+v err %v", res.Entries, err)
		}
	})
	t.Run("input", func(t *testing.T) {
		_, s := seeded(t, open, nil)
		if _, err := s.Check(ctx, ByName{}); !errors.Is(err, ErrInvalid) {
			t.Errorf("empty: %v", err)
		}
		if _, err := s.Check(ctx, ByName{Names: []Name{{}}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("zero name: %v", err)
		}
	})
}

func TestRemove(t *testing.T) {
	ctx := context.Background()
	t.Run("either section, exact name in both removes both", func(t *testing.T) {
		m, s := seeded(t, []Item{item(t, "milk", "", ""), item(t, "butter", "", "")}, []Item{item(t, "milk", "", ""), item(t, "Ketchup", "", "")})
		res, err := s.Remove(ctx, ByName{Names: names(t, "milk", "ketch", "bread")})
		if err != nil {
			t.Fatal(err)
		}
		if res.Entries[0].Outcome != outcomeRemoved || len(res.Entries[0].Items) != 2 || res.Entries[1].Outcome != outcomeRemoved || res.Entries[2].Outcome != outcomeNotFound {
			t.Errorf("entries %+v", res.Entries)
		}
		if line(m.list.Open()) != "butter" || line(m.list.Bought()) != "" || m.stores != 1 {
			t.Errorf("open %q bought %q", line(m.list.Open()), line(m.list.Bought()))
		}
	})
	t.Run("ambiguous names change nothing", func(t *testing.T) {
		m, s := seeded(t, []Item{item(t, "milk", "", ""), item(t, "milk chocolate", "", "")}, nil)
		res, err := s.Remove(ctx, ByName{Names: names(t, "choc", "mi")})
		if err != nil {
			t.Fatal(err)
		}
		if res.Entries[0].Outcome != outcomeRemoved || res.Entries[1].Outcome != outcomeAmbiguous || line(m.list.Open()) != "milk" {
			t.Errorf("entries %+v list %q", res.Entries, line(m.list.Open()))
		}
	})
}

func TestClearChecked(t *testing.T) {
	ctx := context.Background()
	m, s := seeded(t, []Item{item(t, "milk", "", "")}, []Item{item(t, "sugar", "", ""), item(t, "salt", "1 kg", "")})
	res, err := s.ClearChecked(ctx)
	if err != nil || line(res.Items) != "sugar|salt (1 kg)" || !res.Changed {
		t.Errorf("res %+v err %v", res, err)
	}
	if len(m.list.Bought()) != 0 || line(m.list.Open()) != "milk" || m.stores != 1 {
		t.Errorf("list %v %v", m.list.Open(), m.list.Bought())
	}
	res, err = s.ClearChecked(ctx)
	if err != nil || len(res.Items) != 0 || res.Changed || m.stores != 1 {
		t.Errorf("second clear: %+v %v stores %d", res, err, m.stores)
	}
}

func TestList(t *testing.T) {
	ctx := context.Background()
	_, s := seeded(t,
		[]Item{item(t, "milk", "1 l", "Dairy"), item(t, "nutmeg", "", ""), item(t, "butter", "", "Dairy")},
		[]Item{item(t, "ketchup", "", "")})
	l, err := s.List(ctx, ListQuery{})
	if err != nil || len(l.Groups) != 2 || l.Groups[0].Category.String() != "Dairy" || line(l.Groups[0].Items) != "milk (1 l)|butter" || l.Bought != nil {
		t.Errorf("list %+v err %v", l, err)
	}
	c, _ := ParseCategory("dairy")
	l, _ = s.List(ctx, ListQuery{Category: c, ByCategory: true, IncludeBought: true})
	if len(l.Groups) != 1 || line(l.Bought) != "ketchup" {
		t.Errorf("filtered %+v", l)
	}
	other, _ := ParseCategory("")
	l, _ = s.List(ctx, ListQuery{Category: other, ByCategory: true})
	if len(l.Groups) != 1 || line(l.Groups[0].Items) != "nutmeg" {
		t.Errorf("other %+v", l)
	}
	empty := NewService(&memStore{})
	if l, err := empty.List(ctx, ListQuery{}); err != nil || len(l.Groups) != 0 {
		t.Errorf("empty list %+v %v", l, err)
	}
}

func TestChangedMeanwhile(t *testing.T) {
	ctx := context.Background()
	m, s := seeded(t, nil, nil)
	m.changed = 2
	if _, err := s.Add(ctx, NewItems{Items: []Item{item(t, "milk", "", "")}}); err != nil || m.stores != 1 {
		t.Errorf("two retries: %v, stores %d", err, m.stores)
	}
	m.changed = 3
	if _, err := s.Add(ctx, NewItems{Items: []Item{item(t, "butter", "", "")}}); !errors.Is(err, ErrBusy) {
		t.Errorf("three conflicts: %v", err)
	}
	if line(m.list.Open()) != "milk" {
		t.Errorf("list changed: %q", line(m.list.Open()))
	}
}
