package shopping

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

// The category management use cases of ADR-0029. All of them are idempotent:
// a retry of a call that already worked answers "unchanged" and changes nothing.

var (
	outcomeRenamed = Outcome{"renamed"}
	outcomeDeleted = Outcome{"deleted"}
	outcomeMerged  = Outcome{"merged"}
	outcomePreview = Outcome{"preview"}
)

// RenameCategory replaces one name of a category in one language by another.
type RenameCategory struct {
	Category CategoryRef
	Language Language // zero means the caller's language
	From, To Label
}

// RemoveCategoryName removes one name (or alias) from a category.
type RemoveCategoryName struct {
	Category CategoryRef
	Name     Label
}

// DeleteCategory deletes a category. Without Confirm nothing is deleted: the
// result says how many items would lose their category.
type DeleteCategory struct {
	Category CategoryRef
	Confirm  bool
}

// MergeCategories moves the items and names of From into Into and deletes From.
type MergeCategories struct {
	From, Into CategoryRef
}

// CategoryChange is the result of the calls that change one category.
type CategoryChange struct {
	Category CategoryView // the category as it is now; zero ID after a delete
	Outcome  Outcome      // renamed, removed, merged, unchanged
}

// CategoryDeletion is the result of DeleteCategory.
type CategoryDeletion struct {
	Category CategoryView // the category that was (or would be) deleted
	Outcome  Outcome      // preview, deleted or unchanged
	// Open and Bought count the items of the category that the caller can see.
	// Open items fall back to no category; bought items keep their history
	// without one.
	Open, Bought int
}

func (s *service) RenameCategory(ctx context.Context, in RenameCategory) (CategoryChange, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return CategoryChange{}, err
	}
	if in.From.IsZero() || in.To.IsZero() {
		return CategoryChange{}, fmt.Errorf("%w: pass the old and the new name", ErrInvalid)
	}
	lang := s.language(in.Language)
	var id CategoryID
	sh, did, err := s.update(ctx, func(next shop) (shop, error) {
		var ok bool
		if id, ok = next.resolve(in.Category); !ok {
			return shop{}, s.unknownCategory(next, in.Category)
		}
		i := slices.IndexFunc(next.cats, func(c category) bool { return c.id == id })
		c := next.cats[i]
		names := c.Names(lang)
		at := slices.IndexFunc(names, func(l Label) bool { return l.key() == in.From.key() })
		if at < 0 {
			if slices.ContainsFunc(names, func(l Label) bool { return l.key() == in.To.key() }) {
				return next, ErrNoChange // a retry: already renamed
			}
			return shop{}, fmt.Errorf("%w: the category has no name %q in %s", ErrInvalid, in.From, lang)
		}
		if o, ok := next.owner(in.To); ok && o.id != id {
			return shop{}, s.collision(in.To, o)
		}
		if names[at] == in.To {
			return next, ErrNoChange
		}
		if slices.ContainsFunc(names, func(l Label) bool { return l.key() == in.To.key() && l.key() != in.From.key() }) {
			return shop{}, fmt.Errorf("%w: %q is already a name in %s", ErrConflict, in.To, lang)
		}
		names[at] = in.To
		c = c.replace(lang, names)
		if _, err := newCategory(id, c.names); err != nil {
			return shop{}, err
		}
		next.cats[i] = c
		return next, nil
	})
	return s.changed(sh, id, did, err, outcomeRenamed)
}

func (s *service) RemoveCategoryName(ctx context.Context, in RemoveCategoryName) (CategoryChange, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return CategoryChange{}, err
	}
	if in.Name.IsZero() {
		return CategoryChange{}, fmt.Errorf("%w: pass the name to remove", ErrInvalid)
	}
	var id CategoryID
	sh, did, err := s.update(ctx, func(next shop) (shop, error) {
		var ok bool
		if id, ok = next.resolve(in.Category); !ok {
			return shop{}, s.unknownCategory(next, in.Category)
		}
		i := slices.IndexFunc(next.cats, func(c category) bool { return c.id == id })
		c := next.cats[i]
		var lang Language
		for _, l := range c.Languages() {
			if slices.ContainsFunc(c.Names(l), func(x Label) bool { return x.key() == in.Name.key() }) {
				lang = l
			}
		}
		if lang.IsZero() {
			return next, ErrNoChange // a retry: already gone
		}
		if len(c.Labels()) == 1 {
			return shop{}, fmt.Errorf("%w: %q is the last name of the category; delete the category instead", ErrInvalid, in.Name)
		}
		if len(c.Names(s.fallback)) == 1 && lang == s.fallback {
			return shop{}, fmt.Errorf("%w: %q is the last name in the household's language %s; add another first", ErrInvalid, in.Name, s.fallback)
		}
		names := slices.DeleteFunc(c.Names(lang), func(l Label) bool { return l.key() == in.Name.key() })
		next.cats[i] = c.replace(lang, names)
		return next, nil
	})
	return s.changed(sh, id, did, err, outcomeRemoved)
}

func (s *service) DeleteCategory(ctx context.Context, in DeleteCategory) (CategoryDeletion, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return CategoryDeletion{}, err
	}
	var res CategoryDeletion
	_, changed, err := s.update(ctx, func(next shop) (shop, error) {
		res = CategoryDeletion{}
		id, ok := next.resolve(in.Category)
		if !ok {
			if !in.Category.id.IsZero() {
				res.Outcome = outcomeUnchanged // a retry: already deleted
				return next, ErrNoChange
			}
			return shop{}, s.unknownCategory(next, in.Category)
		}
		c, _ := next.category(id)
		res.Category = s.categoryView(c, s.lang)
		for _, it := range next.items {
			if it.rec.Category != id {
				continue
			}
			if it.IsOpen() {
				res.Open++
			} else if it.IsBought() {
				res.Bought++
			}
		}
		if !in.Confirm {
			res.Outcome = outcomePreview
			return next, ErrNoChange
		}
		next.cats = slices.DeleteFunc(next.cats, func(x category) bool { return x.id == id })
		next.items = slices.Clone(next.items)
		for i := range next.items {
			if next.items[i].rec.Category == id {
				next.items[i].rec.Category = CategoryID{}
			}
		}
		res.Outcome = outcomeDeleted
		return next, nil
	})
	if err != nil {
		return CategoryDeletion{}, err
	}
	if !changed && res.Outcome != outcomePreview {
		res.Outcome = outcomeUnchanged
	}
	return res, nil
}

func (s *service) MergeCategories(ctx context.Context, in MergeCategories) (CategoryChange, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return CategoryChange{}, err
	}
	var into CategoryID
	sh, did, err := s.update(ctx, func(next shop) (shop, error) {
		var ok bool
		if into, ok = next.resolve(in.Into); !ok {
			return shop{}, s.unknownCategory(next, in.Into)
		}
		from, ok := next.resolve(in.From)
		if !ok {
			if !in.From.id.IsZero() {
				return next, ErrNoChange // a retry: already merged
			}
			return shop{}, s.unknownCategory(next, in.From)
		}
		if from == into {
			return shop{}, fmt.Errorf("%w: a category cannot be merged into itself", ErrInvalid)
		}
		fi := slices.IndexFunc(next.cats, func(c category) bool { return c.id == from })
		ti := slices.IndexFunc(next.cats, func(c category) bool { return c.id == into })
		target := next.cats[ti]
		for _, l := range next.cats[fi].Languages() {
			target = target.with(l, next.cats[fi].Names(l))
		}
		if _, err := newCategory(into, target.names); err != nil {
			return shop{}, err
		}
		next.cats[ti] = target
		next.merged = maps.Clone(next.merged)
		if next.merged == nil {
			next.merged = map[CategoryID]CategoryID{}
		}
		next.merged[from] = into
		next.cats = slices.Delete(slices.Clone(next.cats), fi, fi+1)
		next.items = slices.Clone(next.items)
		for i := range next.items {
			if next.items[i].rec.Category == from {
				next.items[i].rec.Category = into
			}
		}
		return next, nil
	})
	return s.changed(sh, into, did, err, outcomeMerged)
}

// changed turns the result of update into the answer of a category call.
func (s *service) changed(sh Shop, id CategoryID, did bool, err error, outcome Outcome) (CategoryChange, error) {
	if err != nil {
		return CategoryChange{}, err
	}
	res := CategoryChange{Outcome: outcome}
	if !did {
		res.Outcome = outcomeUnchanged
	}
	if sh != nil {
		if c, ok := asShop(sh).category(id); ok {
			res.Category = s.categoryView(c, s.lang)
		}
	}
	return res, nil
}
