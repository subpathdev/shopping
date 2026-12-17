package shopping

import (
	"fmt"
	"slices"
	"strings"
)

const maxItems = 500 // per section

// List is the shopping list as the storage keeps it: the open items in the
// order they were added, and the bought ones. It is immutable; the use cases
// work out a new List from it.
type List interface {
	// Open returns the items still to buy.
	Open() []Item
	// Bought returns the items ticked off since the last clear. They have no
	// category.
	Bought() []Item
}

type list struct{ open, bought []Item }

func (l list) Open() []Item   { return slices.Clone(l.open) }
func (l list) Bought() []Item { return slices.Clone(l.bought) }

// EmptyList is the list with no items.
func EmptyList() List { return list{} }

// RestoreList is for adapters that read a stored list. It refuses a list the
// use cases could not have produced: a zero item, a name twice among the open
// items, or too many items.
func RestoreList(open, bought []Item) (List, error) {
	if len(open) > maxItems || len(bought) > maxItems {
		return nil, fmt.Errorf("%w: more than %d items in a section", ErrTooLarge, maxItems)
	}
	seen := map[string]bool{}
	for _, i := range open {
		switch {
		case i.IsZero():
			return nil, fmt.Errorf("%w: an item without a name", ErrInvalid)
		case seen[i.name.key()]:
			return nil, fmt.Errorf("%w: %q is on the list twice", ErrInvalid, i.name)
		}
		seen[i.name.key()] = true
	}
	l := list{open: slices.Clone(open)}
	for _, i := range bought {
		if i.IsZero() {
			return nil, fmt.Errorf("%w: an item without a name", ErrInvalid)
		}
		l.bought = append(l.bought, i.bought())
	}
	return l, nil
}

// asList returns l as the implementation the rules work on.
func asList(l List) list {
	if v, ok := l.(list); ok {
		return v
	}
	return list{open: l.Open(), bought: l.Bought()}
}

func indexOf(items []Item, n Name) int {
	return slices.IndexFunc(items, func(i Item) bool { return i.name.key() == n.key() })
}

// match finds the items a name means, in items: an exact name (ignoring
// case) wins; otherwise the name must be part of exactly one item name. It
// returns the indexes of the items found, all of them having the same name,
// or, if the name fits several different items, those as candidates (first
// item of each name).
func match(items []Item, n Name) (hits []int, candidates []Item) {
	q := n.key()
	for i, it := range items {
		if it.name.key() == q {
			hits = append(hits, i)
		}
	}
	if len(hits) > 0 {
		return hits, nil
	}
	var names []string
	for i, it := range items {
		k := it.name.key()
		if !strings.Contains(k, q) {
			continue
		}
		if !slices.Contains(names, k) {
			names = append(names, k)
			candidates = append(candidates, it)
		}
		hits = append(hits, i)
	}
	if len(names) > 1 {
		return nil, candidates
	}
	return hits, nil
}

// without returns items minus the ones at idx (sorted ascending).
func without(items []Item, idx []int) []Item {
	var out []Item
	for i, it := range items {
		if !slices.Contains(idx, i) {
			out = append(out, it)
		}
	}
	return out
}

func pick(items []Item, idx []int) []Item {
	out := make([]Item, 0, len(idx))
	for _, i := range idx {
		out = append(out, items[i])
	}
	return out
}
