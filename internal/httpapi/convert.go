package httpapi

import (
	"fmt"

	"github.com/subpathdev/shopping/internal/httpapi/gen"
	"github.com/subpathdev/shopping/internal/shopping"
)

func opError(i int, err error) string { return fmt.Sprintf("operation %d: %s", i+1, err.Error()) }

// operation maps a wire operation to the domain's, checking every value.
func operation(w gen.Operation) (shopping.Operation, error) {
	id, err := shopping.ParseOpID(w.Id)
	if err != nil {
		return shopping.Operation{}, err
	}
	switch w.Type {
	case gen.Add:
		var items []shopping.Item
		for _, it := range deref(w.Items) {
			item, err := domainItem(it)
			if err != nil {
				return shopping.Operation{}, err
			}
			items = append(items, item)
		}
		return shopping.AddOperation(id, items), nil
	case gen.Check, gen.Remove:
		var names []shopping.Name
		for _, n := range deref(w.Names) {
			name, err := shopping.ParseName(n)
			if err != nil {
				return shopping.Operation{}, err
			}
			names = append(names, name)
		}
		if w.Type == gen.Check {
			return shopping.CheckOperation(id, names), nil
		}
		return shopping.RemoveOperation(id, names), nil
	case gen.Clear:
		return shopping.ClearOperation(id), nil
	}
	return shopping.Operation{}, fmt.Errorf("%w: type %q is not one of add, check, remove, clear", shopping.ErrInvalid, w.Type)
}

func domainItem(w gen.Item) (shopping.Item, error) {
	n, err := shopping.ParseName(w.Name)
	if err != nil {
		return shopping.Item{}, err
	}
	q, err := shopping.ParseQuantity(deref(w.Quantity))
	if err != nil {
		return shopping.Item{}, err
	}
	c, err := shopping.ParseCategory(deref(w.Category))
	if err != nil {
		return shopping.Item{}, err
	}
	return shopping.NewItem(n, q, c), nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func wireItem(i shopping.Item) gen.Item {
	c := i.Category().String()
	return gen.Item{Name: i.Name().String(), Quantity: optional(i.Quantity().String()), Category: &c}
}

func wireListed(items []shopping.Item) []gen.ListedItem {
	out := make([]gen.ListedItem, 0, len(items))
	for _, i := range items {
		out = append(out, gen.ListedItem{Name: i.Name().String(), Quantity: optional(i.Quantity().String())})
	}
	return out
}

func wireList(l shopping.Listing, withBought bool) gen.List {
	out := gen.List{Open: []gen.Group{}}
	for _, g := range l.Groups {
		out.Open = append(out.Open, gen.Group{Category: g.Category.String(), Items: wireListed(g.Items)})
	}
	if withBought {
		b := wireListed(l.Bought)
		out.Bought = &b
	}
	return out
}

func wireResult(r shopping.OperationResult) gen.OperationResult {
	out := gen.OperationResult{Id: r.ID.String(), Status: gen.Applied}
	switch {
	case r.Duplicate:
		out.Status = gen.Duplicate
		return out
	case r.Rejected != nil:
		out.Status = gen.Rejected
		msg := r.Rejected.Error()
		out.Error = &msg
		return out
	}
	out.Changed = &r.Changed
	if len(r.Added) > 0 {
		added := make([]gen.AddedItem, 0, len(r.Added))
		for _, e := range r.Added {
			added = append(added, gen.AddedItem{Item: wireItem(e.Item), Outcome: gen.AddedItemOutcome(e.Outcome.String()), PreviousQuantity: optional(e.Previous.String())})
		}
		out.Added = &added
	}
	if len(r.Matched) > 0 {
		matched := make([]gen.MatchedName, 0, len(r.Matched))
		for _, e := range r.Matched {
			m := gen.MatchedName{Name: e.Name.String(), Outcome: gen.MatchedNameOutcome(e.Outcome.String())}
			if len(e.Items) > 0 {
				items := wireListed(e.Items)
				m.Items = &items
			}
			matched = append(matched, m)
		}
		out.Matched = &matched
	}
	if len(r.Cleared) > 0 {
		c := wireListed(r.Cleared)
		out.Cleared = &c
	}
	return out
}
