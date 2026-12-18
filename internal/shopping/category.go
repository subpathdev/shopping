package shopping

import (
	"fmt"
	"maps"
	"slices"
)

const (
	maxCategories        = 100
	maxLabelsPerCategory = 40
)

// Category is a kind of shop (supermarket, drugstore, furniture …) with its
// names per language. The first name of a language is its display name, the
// others are aliases. Items store only the ID.
type Category interface {
	// ID is zero for a category that is not stored yet.
	ID() CategoryID
	// Languages lists the languages that have a name, sorted.
	Languages() []Language
	// Names returns the names in one language, display name first; none if
	// the category has no name in it.
	Names(l Language) []Label
	// Labels returns all names in all languages, one language after the other.
	Labels() []Label
	// Display returns the display name in l, or if there is none in the
	// fallback language, or in the first language that has one, and says
	// which language that is.
	Display(l, fallback Language) (Label, Language)
}

type category struct {
	id    CategoryID
	names map[Language][]Label
}

// RestoreCategory is for adapters that read a stored category.
func RestoreCategory(id CategoryID, names map[Language][]Label) (Category, error) {
	if id.IsZero() {
		return nil, fmt.Errorf("%w: a stored category needs an id", ErrInvalid)
	}
	return newCategory(id, names)
}

func newCategory(id CategoryID, names map[Language][]Label) (category, error) {
	c := category{id: id, names: map[Language][]Label{}}
	total := 0
	for lang, labels := range names {
		if lang.IsZero() {
			return category{}, fmt.Errorf("%w: a category name needs a language", ErrInvalid)
		}
		seen := map[string]bool{}
		for _, l := range labels {
			if l.IsZero() {
				return category{}, fmt.Errorf("%w: a category name must not be empty", ErrInvalid)
			}
			if seen[l.key()] {
				return category{}, fmt.Errorf("%w: %q is in %s twice", ErrInvalid, l, lang)
			}
			seen[l.key()] = true
			total++
		}
		if len(labels) > 0 {
			c.names[lang] = slices.Clone(labels)
		}
	}
	if total == 0 {
		return category{}, fmt.Errorf("%w: a category needs at least one name", ErrInvalid)
	}
	if total > maxLabelsPerCategory {
		return category{}, fmt.Errorf("%w: a category has at most %d names", ErrTooLarge, maxLabelsPerCategory)
	}
	return c, nil
}

func (c category) ID() CategoryID { return c.id }

func (c category) Languages() []Language {
	langs := slices.Collect(maps.Keys(c.names))
	slices.SortFunc(langs, func(a, b Language) int { return compareStrings(a.s, b.s) })
	return langs
}

func (c category) Names(l Language) []Label { return slices.Clone(c.names[l]) }

func (c category) Labels() []Label {
	var out []Label
	for _, l := range c.Languages() {
		out = append(out, c.names[l]...)
	}
	return out
}

func (c category) Display(l, fallback Language) (Label, Language) {
	for _, lang := range append([]Language{l, fallback}, c.Languages()...) {
		if ns := c.names[lang]; len(ns) > 0 {
			return ns[0], lang
		}
	}
	return Label{}, Language{}
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// asCategory returns c as the implementation the rules work on.
func asCategory(c Category) category {
	if v, ok := c.(category); ok {
		return v
	}
	names := map[Language][]Label{}
	for _, l := range c.Languages() {
		names[l] = c.Names(l)
	}
	return category{id: c.ID(), names: names}
}

// with returns c with the labels added to a language; the first label of a
// language that had none becomes its display name.
func (c category) with(lang Language, labels []Label) category {
	names := map[Language][]Label{}
	for l, ns := range c.names {
		names[l] = slices.Clone(ns)
	}
	names[lang] = append(names[lang], labels...)
	return category{id: c.id, names: names}
}

// replace returns c with the names of one language replaced; none removes it.
func (c category) replace(lang Language, labels []Label) category {
	names := map[Language][]Label{}
	for l, ns := range c.names {
		names[l] = slices.Clone(ns)
	}
	if len(labels) == 0 {
		delete(names, lang)
	} else {
		names[lang] = slices.Clone(labels)
	}
	return category{id: c.id, names: names}
}
