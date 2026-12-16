package shopping

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

const (
	// MaxBatch bounds the items or names of one call.
	MaxBatch = 50
	// maxTries is how often a change is made when the stored list changed
	// while it was pushed; each try works on the newest list.
	maxTries = 3
)

// ShoppingList is the storage of the list, defined by the use cases. An
// adapter keeps one list; a change is one write and is made on the
// list as it is at that moment.
type ShoppingList interface {
	// Load returns the list, empty if nothing is stored yet.
	Load(ctx context.Context) (List, error)
	// Update applies change to the stored list and stores the result in one
	// step, returning only once it is durable. A list that does not exist yet
	// is passed as the empty list. If change returns ErrNoChange, nothing is
	// stored and Update returns that error. If the stored list changed while
	// the result was being stored, Update may call change again on the newer
	// list, or it returns ErrChanged. change must not have effects besides
	// its result.
	Update(ctx context.Context, change func(List) (List, error)) error
}

// Service is what the shopping tools can do.
type Service interface {
	// Add puts items on the list. An item that is already open is not added
	// again; a quantity passed for it replaces the old one.
	Add(ctx context.Context, a NewItems) (AddResult, error)
	// List returns the open items grouped by category, the bought ones on
	// request. It changes nothing.
	List(ctx context.Context, q ListQuery) (Listing, error)
	// Check moves the open items the names mean to the bought items.
	Check(ctx context.Context, m ByName) (MatchResult, error)
	// Remove deletes the items the names mean, open or bought.
	Remove(ctx context.Context, m ByName) (MatchResult, error)
	// ClearChecked empties the bought items.
	ClearChecked(ctx context.Context) (Cleared, error)
}

// NewItems is the input of Add.
type NewItems struct {
	Items []Item
}

// ByName is the input of Check and Remove: names as a person says them.
type ByName struct {
	Names []Name
}

// ListQuery is the input of List.
type ListQuery struct {
	// Category is only looked at if ByCategory is set: the zero Category is
	// Other, not "all".
	Category      Category
	ByCategory    bool
	IncludeBought bool
}

// Outcome says what happened to one item or name of a call.
type Outcome struct{ s string }

var (
	outcomeAdded         = Outcome{"added"}
	outcomeAlreadyListed = Outcome{"already_listed"}
	outcomeUpdated       = Outcome{"updated"}
	outcomeChecked       = Outcome{"checked"}
	outcomeAlreadyBought = Outcome{"already_bought"}
	outcomeRemoved       = Outcome{"removed"}
	outcomeNotFound      = Outcome{"not_found"}
	outcomeAmbiguous     = Outcome{"ambiguous"}
)

func (o Outcome) String() string { return o.s }

// AddEntry reports one item of Add.
type AddEntry struct {
	Item     Item // as it is on the list now
	Outcome  Outcome
	Previous Quantity // the replaced quantity, only for an update
}

// AddResult is the result of Add. Changed says whether the list was stored.
type AddResult struct {
	Entries []AddEntry
	Changed bool // false if the call changed nothing
}

// MatchEntry reports one name of Check or Remove. Items are the items it
// changed or, for an ambiguous or already bought one, the items it meant.
type MatchEntry struct {
	Name    Name // as it was passed
	Outcome Outcome
	Items   []Item
}

// MatchResult is the result of Check and Remove. Commit is zero if nothing
// changed.
type MatchResult struct {
	Entries []MatchEntry
	Changed bool // false if the call changed nothing
}

// Group is the open items of one category.
type Group struct {
	Category Category
	Items    []Item
}

// Listing is the result of List.
type Listing struct {
	Groups []Group
	Bought []Item // only if asked for
}

// Cleared is the result of ClearChecked. Changed is false if there was nothing
// to clear.
type Cleared struct {
	Items   []Item
	Changed bool // false if the call changed nothing
}

type service struct {
	store ShoppingList
	// once and id make the changes of this value apply only once; used by
	// Sync, which makes a service per operation.
	once OnceList
	id   OpID
}

// NewService returns the shopping use cases on store.
func NewService(store ShoppingList) Service { return &service{store: store} }

func (s *service) Add(ctx context.Context, a NewItems) (AddResult, error) {
	if err := checkBatch("items", len(a.Items)); err != nil {
		return AddResult{}, err
	}
	for _, i := range a.Items {
		if i.IsZero() {
			return AddResult{}, fmt.Errorf("%w: an item without a name", ErrInvalid)
		}
	}
	var res AddResult
	changed, err := s.update(ctx, func(l List) (List, error) {
		next, entries := asList(l).add(a.Items)
		res.Entries = entries
		if len(next.open) > maxItems {
			return nil, fmt.Errorf("%w: the list would have more than %d open items, nothing was added", ErrTooLarge, maxItems)
		}
		return next, noChangeIf(sameList(asList(l), next))
	})
	res.Changed = changed
	return res, err
}

func (s *service) List(ctx context.Context, q ListQuery) (Listing, error) {
	stored, err := s.store.Load(ctx)
	if err != nil {
		return Listing{}, err
	}
	l := asList(stored)
	var out Listing
	for _, it := range l.open {
		if q.ByCategory && it.category.key() != q.Category.key() {
			continue
		}
		g := -1
		for i := range out.Groups {
			if out.Groups[i].Category.key() == it.category.key() {
				g = i
			}
		}
		if g < 0 {
			out.Groups = append(out.Groups, Group{Category: it.category})
			g = len(out.Groups) - 1
		}
		out.Groups[g].Items = append(out.Groups[g].Items, it)
	}
	if q.IncludeBought {
		out.Bought = l.Bought()
	}
	return out, nil
}

func (s *service) Check(ctx context.Context, m ByName) (MatchResult, error) {
	return s.byName(ctx, m, list.check)
}

func (s *service) Remove(ctx context.Context, m ByName) (MatchResult, error) {
	return s.byName(ctx, m, list.remove)
}

func (s *service) byName(ctx context.Context, m ByName, apply func(list, []Name) (list, []MatchEntry)) (MatchResult, error) {
	if err := checkBatch("names", len(m.Names)); err != nil {
		return MatchResult{}, err
	}
	for _, n := range m.Names {
		if n.IsZero() {
			return MatchResult{}, fmt.Errorf("%w: an empty name", ErrInvalid)
		}
	}
	var res MatchResult
	changed, err := s.update(ctx, func(l List) (List, error) {
		next, entries := apply(asList(l), m.Names)
		res.Entries = entries
		return next, noChangeIf(sameList(asList(l), next))
	})
	res.Changed = changed
	return res, err
}

func (s *service) ClearChecked(ctx context.Context) (Cleared, error) {
	var res Cleared
	changed, err := s.update(ctx, func(l List) (List, error) {
		cur := asList(l)
		res.Items = cur.Bought()
		return list{open: cur.open}, noChangeIf(len(cur.bought) == 0)
	})
	res.Changed = changed
	return res, err
}

// update makes one change to the stored list, trying again on a newer list if
// it changed meanwhile. ErrNoChange is not a failure: the result the change
// worked out still counts, with changed false.
func (s *service) update(ctx context.Context, change func(List) (List, error)) (changed bool, err error) {
	for try := 1; ; try++ {
		var err error
		if s.id.IsZero() {
			err = s.store.Update(ctx, change)
		} else {
			var applied bool
			if applied, err = s.once.UpdateOnce(ctx, s.id, change); err == nil && !applied {
				return false, errDuplicate
			}
		}
		switch {
		case errors.Is(err, ErrNoChange):
			return false, nil
		case err == nil:
			return true, nil
		case !errors.Is(err, ErrChanged):
			return false, err
		case try == maxTries:
			return false, ErrBusy
		}
	}
}

func checkBatch(what string, n int) error {
	switch {
	case n == 0:
		return fmt.Errorf("%w: pass at least one of %s", ErrInvalid, what)
	case n > MaxBatch:
		return fmt.Errorf("%w: at most %d %s per call, got %d", ErrTooLarge, MaxBatch, what, n)
	}
	return nil
}

func noChangeIf(same bool) error {
	if same {
		return ErrNoChange
	}
	return nil
}

func sameList(a, b list) bool {
	eq := func(x, y []Item) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i] != y[i] {
				return false
			}
		}
		return true
	}
	return eq(a.open, b.open) && eq(a.bought, b.bought)
}

// add puts items on the list one after the other, so the same name twice in
// one call is a duplicate too.
func (l list) add(items []Item) (list, []AddEntry) {
	next := list{open: l.Open(), bought: l.Bought()}
	var entries []AddEntry
	for _, it := range items {
		if i := indexOf(next.open, it.name); i >= 0 {
			cur := next.open[i]
			if it.quantity.IsZero() || it.quantity == cur.quantity {
				entries = append(entries, AddEntry{Item: cur, Outcome: outcomeAlreadyListed})
				continue
			}
			prev := cur.quantity
			cur.quantity = it.quantity
			next.open[i] = cur
			entries = append(entries, AddEntry{Item: cur, Outcome: outcomeUpdated, Previous: prev})
			continue
		}
		// A category that is already on the list keeps its spelling.
		for _, o := range next.open {
			if o.category.key() == it.category.key() {
				it.category = o.category
				break
			}
		}
		next.open = append(next.open, it)
		entries = append(entries, AddEntry{Item: it, Outcome: outcomeAdded})
	}
	return next, entries
}

// check moves the open items the names mean to the bought ones. Every name
// is matched against the list as it was when the call started, so the result
// does not depend on the order of the names. A name that only fits a bought
// item, or items that an earlier name of the call already moved, is reported
// as already bought.
func (l list) check(names []Name) (list, []MatchEntry) {
	var entries []MatchEntry
	var moved []int
	for _, n := range names {
		hits, cands := match(l.open, n)
		switch {
		case len(cands) > 0:
			entries = append(entries, MatchEntry{Name: n, Outcome: outcomeAmbiguous, Items: cands})
		case len(hits) > 0:
			fresh := slices.DeleteFunc(slices.Clone(hits), func(h int) bool { return slices.Contains(moved, h) })
			if len(fresh) == 0 {
				entries = append(entries, MatchEntry{Name: n, Outcome: outcomeAlreadyBought, Items: pick(l.open, hits)})
				continue
			}
			moved = append(moved, fresh...)
			entries = append(entries, MatchEntry{Name: n, Outcome: outcomeChecked, Items: pick(l.open, fresh)})
		default:
			if bh, _ := match(l.bought, n); len(bh) > 0 {
				entries = append(entries, MatchEntry{Name: n, Outcome: outcomeAlreadyBought, Items: pick(l.bought, bh)})
			} else {
				entries = append(entries, MatchEntry{Name: n, Outcome: outcomeNotFound})
			}
		}
	}
	next := list{open: without(l.open, moved), bought: l.Bought()}
	for _, it := range pick(l.open, moved) {
		next.bought = append(next.bought, it.bought())
	}
	return next, entries
}

// remove deletes the items the names mean, from both sections, matching
// against the list as it was when the call started. A name that is open and
// bought at once removes both.
func (l list) remove(names []Name) (list, []MatchEntry) {
	all := append(l.Open(), l.bought...)
	var entries []MatchEntry
	var gone []int
	for _, n := range names {
		hits, cands := match(all, n)
		switch {
		case len(cands) > 0:
			entries = append(entries, MatchEntry{Name: n, Outcome: outcomeAmbiguous, Items: cands})
		case len(hits) > 0:
			gone = append(gone, hits...)
			entries = append(entries, MatchEntry{Name: n, Outcome: outcomeRemoved, Items: pick(all, hits)})
		default:
			entries = append(entries, MatchEntry{Name: n, Outcome: outcomeNotFound})
		}
	}
	var next list
	for i, it := range all {
		switch {
		case slices.Contains(gone, i):
		case i < len(l.open):
			next.open = append(next.open, it)
		default:
			next.bought = append(next.bought, it)
		}
	}
	return next, entries
}
