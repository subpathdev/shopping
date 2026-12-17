// Package shopping is the domain of the shopping list (ADR-0027): items with
// a name, an optional quantity and a category, open or bought. It holds the
// rules (no duplicates, matching, moves between the sections) and the use
// cases, and declares the port the storage has to implement. It knows nothing
// about Markdown, Git or MCP.
package shopping

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxNameRunes     = 100
	maxQuantityRunes = 40
	maxCategoryRunes = 40
	otherCategory    = "Other"
)

// oneLine checks the rules every part of an item line shares. what names the
// part in the error, which the model reads.
func oneLine(what, s string, maxRunes int) error {
	switch {
	case utf8.RuneCountInString(s) > maxRunes:
		return fmt.Errorf("%w: %s longer than %d characters", ErrInvalid, what, maxRunes)
	case !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl):
		return fmt.Errorf("%w: %s must be one line of text", ErrInvalid, what)
	}
	return nil
}

// squash replaces every run of spaces with one space.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// Name is the name of an item. Two names are the same item if they differ
// only in case and spacing.
type Name struct{ s string }

// ParseName cleans and checks a name: one line, no brackets or parentheses
// (the stored line is "name (quantity)", and "[ ]" would make it a task).
func ParseName(s string) (Name, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Name{}, fmt.Errorf("%w: an item needs a name", ErrInvalid)
	}
	if err := oneLine("name", s, maxNameRunes); err != nil {
		return Name{}, err
	}
	s = squash(s)
	if strings.ContainsAny(s, "()[]") {
		return Name{}, fmt.Errorf("%w: name %q must not contain ( ) [ ]: put an amount in quantity", ErrInvalid, s)
	}
	return Name{s: s}, nil
}

func (n Name) String() string { return n.s }

// IsZero reports whether n is no name.
func (n Name) IsZero() bool { return n.s == "" }

// key is what names are compared by.
func (n Name) key() string { return strings.ToLower(n.s) }

// Quantity is how much of an item to buy, free text such as "2" or "1 kg". It
// is never added up. The zero value means no quantity.
type Quantity struct{ s string }

// ParseQuantity cleans and checks a quantity; "" is no quantity.
func ParseQuantity(s string) (Quantity, error) {
	s = strings.TrimSpace(s)
	if err := oneLine("quantity", s, maxQuantityRunes); err != nil {
		return Quantity{}, err
	}
	s = squash(s)
	if strings.ContainsAny(s, "()[]") {
		return Quantity{}, fmt.Errorf("%w: quantity %q must not contain ( ) [ ]", ErrInvalid, s)
	}
	return Quantity{s: s}, nil
}

func (q Quantity) String() string { return q.s }

// IsZero reports whether there is no quantity.
func (q Quantity) IsZero() bool { return q.s == "" }

// Category groups the open items. The zero value is the default, Other.
type Category struct{ s string }

// ParseCategory cleans and checks a category; "" is Other.
func ParseCategory(s string) (Category, error) {
	s = strings.TrimSpace(s)
	if err := oneLine("category", s, maxCategoryRunes); err != nil {
		return Category{}, err
	}
	s = squash(s)
	if strings.HasPrefix(s, "#") {
		return Category{}, fmt.Errorf("%w: category %q must not start with #", ErrInvalid, s)
	}
	if strings.EqualFold(s, otherCategory) {
		s = ""
	}
	return Category{s: s}, nil
}

func (c Category) String() string {
	if c.s == "" {
		return otherCategory
	}
	return c.s
}

func (c Category) key() string { return strings.ToLower(c.String()) }

// Item is one thing to buy. All its parts are checked values; the zero Item
// has no name, and every function rejects it.
type Item struct {
	name     Name
	quantity Quantity
	category Category
}

// NewItem returns the item with the given parts.
func NewItem(n Name, q Quantity, c Category) Item { return Item{name: n, quantity: q, category: c} }

func (i Item) Name() Name         { return i.name }
func (i Item) Quantity() Quantity { return i.quantity }
func (i Item) Category() Category { return i.category }

// IsZero reports whether i is no item.
func (i Item) IsZero() bool { return i.name.IsZero() }

// bought is the item as it appears in the Bought section, which keeps no
// category.
func (i Item) bought() Item { return Item{name: i.name, quantity: i.quantity} }

func (i Item) String() string {
	if i.quantity.IsZero() {
		return i.name.s
	}
	return i.name.s + " (" + i.quantity.s + ")"
}
