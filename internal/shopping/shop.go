package shopping

import (
	"fmt"
	"slices"
	"strings"
)

const maxItems = 500 // per status

// Shop is everything the storage holds that the rules need: the categories
// and the items that are open or bought. Archived items are history and not
// part of it. It is immutable; the use cases work out a new Shop from it.
type Shop interface {
	// Categories returns the categories in the order of their IDs.
	Categories() []Category
	// Items returns the open and bought items in the order they were added.
	Items() []Item
}

type shop struct {
	cats  []category
	items []item
}

func (s shop) Categories() []Category {
	out := make([]Category, len(s.cats))
	for i, c := range s.cats {
		out[i] = c
	}
	return out
}

func (s shop) Items() []Item {
	out := make([]Item, len(s.items))
	for i, it := range s.items {
		out[i] = it
	}
	return out
}

// EmptyShop is the shop with no categories and no items.
func EmptyShop() Shop { return shop{} }

// RestoreShop is for adapters that read the stored data. It refuses data the
// use cases could not have produced: a category without an ID, a name that
// belongs to two categories, an open item name twice, an item in a category
// that does not exist, an archived item, or too many items.
func RestoreShop(cats []Category, items []Item) (Shop, error) {
	s := shop{}
	for _, c := range cats {
		if c.ID().IsZero() {
			return nil, fmt.Errorf("%w: a stored category needs an id", ErrInvalid)
		}
		s.cats = append(s.cats, asCategory(c))
	}
	for _, it := range items {
		if it.IsOpen() || it.IsBought() {
			s.items = append(s.items, asItem(it))
			continue
		}
		return nil, fmt.Errorf("%w: item %q is %s", ErrInvalid, it.Name(), it.Status())
	}
	if err := s.check(); err != nil {
		return nil, err
	}
	return s, nil
}

// check verifies the invariants of a shop.
func (s shop) check() error {
	if len(s.cats) > maxCategories {
		return fmt.Errorf("%w: more than %d categories", ErrTooLarge, maxCategories)
	}
	owner := map[string]CategoryID{}
	ids := map[CategoryID]bool{}
	for _, c := range s.cats {
		if !c.id.IsZero() && ids[c.id] {
			return fmt.Errorf("%w: category %s twice", ErrInvalid, c.id)
		}
		ids[c.id] = true
		for _, l := range c.Labels() {
			if o, ok := owner[l.key()]; ok && o != c.id {
				return fmt.Errorf("%w: the name %q belongs to two categories", ErrConflict, l)
			}
			owner[l.key()] = c.id
		}
	}
	seen := map[string]bool{}
	for _, it := range s.items {
		if !it.rec.Category.IsZero() && !ids[it.rec.Category] {
			return fmt.Errorf("%w: item %q is in category %s, which does not exist", ErrInvalid, it.rec.Name, it.rec.Category)
		}
		if it.IsOpen() {
			if seen[it.rec.Name.key()] {
				return fmt.Errorf("%w: %q is on the list twice", ErrInvalid, it.rec.Name)
			}
			seen[it.rec.Name.key()] = true
		}
	}
	return nil
}

// checkSize refuses a shop that grew past the limits. Only Add calls it: a
// tick, an undo or a removal must never fail because the list is full, or a
// queued tick would be lost.
func (s shop) checkSize() error {
	open, bought := 0, 0
	for _, it := range s.items {
		if it.IsOpen() {
			open++
		} else if it.IsBought() {
			bought++
		}
	}
	switch {
	case open > maxItems:
		return fmt.Errorf("%w: more than %d open items; remove some first", ErrTooLarge, maxItems)
	case bought > maxItems:
		return fmt.Errorf("%w: more than %d bought items; clear the bought items first", ErrTooLarge, maxItems)
	}
	return nil
}

// asShop returns sh as the implementation the rules work on.
func asShop(sh Shop) shop {
	if v, ok := sh.(shop); ok {
		return shop{cats: slices.Clone(v.cats), items: slices.Clone(v.items)}
	}
	out := shop{}
	for _, c := range sh.Categories() {
		out.cats = append(out.cats, asCategory(c))
	}
	for _, it := range sh.Items() {
		out.items = append(out.items, asItem(it))
	}
	return out
}

func (s shop) category(id CategoryID) (category, bool) {
	for _, c := range s.cats {
		if c.id == id {
			return c, true
		}
	}
	return category{}, false
}

// owner returns the category a name belongs to, in any language.
func (s shop) owner(l Label) (category, bool) {
	for _, c := range s.cats {
		for _, o := range c.Labels() {
			if o.key() == l.key() {
				return c, true
			}
		}
	}
	return category{}, false
}

// resolve finds the category a caller means.
func (s shop) resolve(r CategoryRef) (CategoryID, bool) {
	if !r.id.IsZero() {
		_, ok := s.category(r.id)
		return r.id, ok
	}
	c, ok := s.owner(r.label)
	return c.id, ok
}

// indexOpen returns the index of the open item with this name, or -1.
func (s shop) indexOpen(n Name) int {
	return slices.IndexFunc(s.items, func(i item) bool { return i.IsOpen() && i.rec.Name.key() == n.key() })
}

// pool returns the indexes of the items for which keep is true.
func (s shop) pool(keep func(item) bool) []int {
	var idx []int
	for i, it := range s.items {
		if keep(it) {
			idx = append(idx, i)
		}
	}
	return idx
}

// match finds the items a name means among the items at pool: an exact name
// (ignoring case) wins; otherwise, unless exact is set, the name must be part
// of exactly one item name. Queued operations of a phone are exact: they name
// an item the phone saw, and a part of another name is not that item. It returns the indexes of the items found, all with the same name, or,
// if the name fits several different items, those as candidates (the first
// item of each name).
func (s shop) match(pool []int, n Name, exact bool) (hits, candidates []int) {
	q := n.key()
	for _, i := range pool {
		if s.items[i].rec.Name.key() == q {
			hits = append(hits, i)
		}
	}
	if len(hits) > 0 || exact {
		return hits, nil
	}
	var names []string
	for _, i := range pool {
		k := s.items[i].rec.Name.key()
		if !strings.Contains(k, q) {
			continue
		}
		if !slices.Contains(names, k) {
			names = append(names, k)
			candidates = append(candidates, i)
		}
		hits = append(hits, i)
	}
	if len(names) > 1 {
		return nil, candidates
	}
	return hits, nil
}
