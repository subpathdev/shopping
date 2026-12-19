package httpapi

import (
	"fmt"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/subpathdev/shopping/internal/httpapi/gen"
	"github.com/subpathdev/shopping/internal/shopping"
)

func opError(i int, err error) string { return fmt.Sprintf("operation %d: %s", i+1, err.Error()) }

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

func optionalLanguage(s *string) (shopping.Language, error) {
	if s == nil || *s == "" {
		return shopping.Language{}, nil
	}
	return shopping.ParseLanguage(*s)
}

func optionalDate(s string) (shopping.Date, error) {
	if s == "" {
		return shopping.Date{}, nil
	}
	return shopping.ParseDate(s)
}

// listQuery maps the query parameters to the domain's input, checking every
// value.
func listQuery(p gen.GetListParams) (shopping.ListQuery, error) {
	var q shopping.ListQuery
	var err error
	q.IncludeBought = deref(p.IncludeBought)
	if q.Category, err = shopping.ParseCategoryRef(deref(p.Category)); err != nil {
		return q, err
	}
	if q.OnOrBefore, err = optionalDate(deref(p.OnOrBefore)); err != nil {
		return q, err
	}
	q.Language, err = optionalLanguage(p.Language)
	return q, err
}

// operation maps a wire operation to the domain's, checking every value.
func operation(w gen.Operation) (shopping.Operation, error) {
	id, err := shopping.ParseOpID(w.Id)
	if err != nil {
		return shopping.Operation{}, err
	}
	switch w.Type {
	case gen.Add:
		var items []shopping.NewItem
		for _, it := range deref(w.Items) {
			item, err := newItem(it)
			if err != nil {
				return shopping.Operation{}, err
			}
			items = append(items, item)
		}
		return shopping.AddOperation(id, items), nil
	case gen.Check, gen.Uncheck, gen.Remove, gen.Update, gen.Order:
		var names []shopping.Name
		for _, n := range deref(w.Names) {
			name, err := shopping.ParseName(n)
			if err != nil {
				return shopping.Operation{}, err
			}
			names = append(names, name)
		}
		switch w.Type {
		case gen.Check:
			return shopping.CheckOperation(id, names), nil
		case gen.Uncheck:
			return shopping.UncheckOperation(id, names), nil
		case gen.Update:
			c, err := itemChanges(w.Changes)
			if err != nil {
				return shopping.Operation{}, err
			}
			c.Names = names
			return shopping.UpdateOperation(id, c), nil
		case gen.Order:
			return shopping.OrderOperation(id, names), nil
		}
		return shopping.RemoveOperation(id, names), nil
	case gen.Clear:
		c, err := shopping.ParseCategoryRef(deref(w.Category))
		if err != nil {
			return shopping.Operation{}, err
		}
		return shopping.ClearOperation(id, c), nil
	}
	return shopping.Operation{}, fmt.Errorf("%w: type %q is not one of add, check, uncheck, remove, update, order, clear", shopping.ErrInvalid, w.Type)
}

// itemChanges maps the fields of an update operation: a field that is absent
// stays, an empty one clears.
func itemChanges(w *gen.ItemChanges) (shopping.ItemChanges, error) {
	var c shopping.ItemChanges
	if w == nil {
		return c, nil
	}
	if w.Category != nil {
		ref, err := shopping.ParseCategoryRef(*w.Category)
		if err != nil {
			return c, err
		}
		c.Category = &ref
	}
	if w.BuyOn != nil {
		d, err := optionalDate(*w.BuyOn)
		if err != nil {
			return c, err
		}
		c.BuyOn = &d
	}
	if w.Quantity != nil {
		q, err := shopping.ParseQuantity(*w.Quantity)
		if err != nil {
			return c, err
		}
		c.Quantity = &q
	}
	return c, nil
}

func newItem(w gen.Item) (shopping.NewItem, error) {
	var it shopping.NewItem
	var err error
	if it.Name, err = shopping.ParseName(w.Name); err != nil {
		return it, err
	}
	if it.Quantity, err = shopping.ParseQuantity(deref(w.Quantity)); err != nil {
		return it, err
	}
	if it.Category, err = shopping.ParseCategoryRef(deref(w.Category)); err != nil {
		return it, err
	}
	it.Private = deref(w.Private)
	it.BuyOn, err = optionalDate(deref(w.BuyOn))
	return it, err
}

func wireDate(d shopping.Date) *openapi_types.Date {
	if d.IsZero() {
		return nil
	}
	return &openapi_types.Date{Time: dateTime(d)}
}

func wireItem(v shopping.ItemView) gen.ListedItem {
	it := v.Item
	out := gen.ListedItem{Name: it.Name().String(), Quantity: optional(it.Quantity().String()), Category: optional(v.Category), BuyOn: wireDate(it.BuyOn())}
	if !it.Category().IsZero() {
		id := it.Category().Int64()
		out.CategoryId = &id
	}
	if v.Overdue {
		out.Overdue = &v.Overdue
	}
	out.AddedBy, out.BoughtBy = optional(v.AddedBy), optional(v.BoughtBy)
	if it.Private() {
		private := true
		out.Private = &private
	}
	return out
}

func wireItems(items []shopping.ItemView) []gen.ListedItem {
	out := make([]gen.ListedItem, 0, len(items))
	for _, i := range items {
		out = append(out, wireItem(i))
	}
	return out
}

func wireList(l shopping.Listing, withBought bool) gen.List {
	out := gen.List{Language: l.Language.String(), Today: *wireDate(l.Today), Open: []gen.Group{}}
	for _, g := range l.Groups {
		wg := gen.Group{Category: g.Name, Items: wireItems(g.Items)}
		if !g.Category.IsZero() {
			id := g.Category.Int64()
			wg.CategoryId = &id
		}
		out.Open = append(out.Open, wg)
	}
	if withBought {
		b := wireItems(l.Bought)
		out.Bought = &b
	}
	return out
}

func wireCategories(cats []shopping.CategoryView) gen.CategoryList {
	out := gen.CategoryList{Categories: make([]gen.Category, 0, len(cats))}
	for _, c := range cats {
		wc := gen.Category{Id: c.ID.Int64(), Name: c.Name.String(), Language: c.Language.String()}
		if len(c.Aliases) > 0 {
			aliases := make([]string, len(c.Aliases))
			for i, a := range c.Aliases {
				aliases[i] = a.String()
			}
			wc.Aliases = &aliases
		}
		out.Categories = append(out.Categories, wc)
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
			a := gen.AddedItem{Item: wireItem(e.Item), Outcome: gen.AddedItemOutcome(e.Outcome.String()), UnknownCategory: optional(e.UnknownCategory.String())}
			if e.Before.Item != nil {
				b := wireItem(e.Before)
				a.Before = &b
			}
			added = append(added, a)
		}
		out.Added = &added
	}
	if len(r.Matched) > 0 {
		matched := make([]gen.MatchedName, 0, len(r.Matched))
		for _, e := range r.Matched {
			m := gen.MatchedName{Name: e.Name.String(), Outcome: gen.MatchedNameOutcome(e.Outcome.String())}
			if len(e.Items) > 0 {
				items := wireItems(e.Items)
				m.Items = &items
			}
			matched = append(matched, m)
		}
		out.Matched = &matched
	}
	if len(r.Cleared) > 0 {
		c := wireItems(r.Cleared)
		out.Cleared = &c
	}
	return out
}

// dateTime is the day d as the generated date type wants it; d is always a
// valid day.
func dateTime(d shopping.Date) time.Time {
	t, _ := time.Parse(time.DateOnly, d.String())
	return t
}
