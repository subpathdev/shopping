// Package shopping is the domain of the shopping list (ADR-0027): items with
// a name, a quantity, a shop category and a buy-on date, and the categories
// with their names per language. It holds the rules (no duplicates, matching,
// categories, languages) and the use cases, and declares the ports the storage
// and the clock have to implement. It knows nothing about SQL, HTTP or MCP.
package shopping

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxNameRunes     = 100
	maxQuantityRunes = 40
	maxLabelRunes    = 60
)

// Clock tells the time; it is injected so the rules do not call time.Now.
type Clock interface{ Now() time.Time }

// oneLine checks the rules every text part shares. what names the part in the
// error, which the model reads.
func oneLine(what, s string, maxRunes int) error {
	switch {
	case utf8.RuneCountInString(s) > maxRunes:
		return fmt.Errorf("%w: %s longer than %d characters", ErrInvalid, what, maxRunes)
	case !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || (unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d')
	}):
		return fmt.Errorf("%w: %s must be one line of text", ErrInvalid, what)
	}
	return nil
}

// squash replaces every run of spaces with one space.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// Name is the name of an item, as it was said. Two names are the same item if
// they differ only in case and spacing. Item names are not translated.
type Name struct{ s string }

// ParseName cleans and checks a name: one line, not empty.
func ParseName(s string) (Name, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Name{}, fmt.Errorf("%w: an item needs a name", ErrInvalid)
	}
	if err := oneLine("name", s, maxNameRunes); err != nil {
		return Name{}, err
	}
	return Name{s: squash(s)}, nil
}

func (n Name) String() string { return n.s }

// IsZero reports whether n is no name.
func (n Name) IsZero() bool { return n.s == "" }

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
	return Quantity{s: squash(s)}, nil
}

func (q Quantity) String() string { return q.s }

// IsZero reports whether there is no quantity.
func (q Quantity) IsZero() bool { return q.s == "" }

// Label is one name of a category in one language: the display name or an
// alias, such as "Supermarkt" or "Aldi".
type Label struct{ s string }

// ParseLabel cleans and checks a category name. It may not be only digits,
// which would make it look like an ID.
func ParseLabel(s string) (Label, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Label{}, fmt.Errorf("%w: a category name must not be empty", ErrInvalid)
	}
	if err := oneLine("category name", s, maxLabelRunes); err != nil {
		return Label{}, err
	}
	s = squash(s)
	if strings.Trim(s, "0123456789") == "" {
		return Label{}, fmt.Errorf("%w: category name %q must not be only digits", ErrInvalid, s)
	}
	return Label{s: s}, nil
}

func (l Label) String() string { return l.s }

// IsZero reports whether l is no label.
func (l Label) IsZero() bool { return l.s == "" }

func (l Label) key() string { return strings.ToLower(l.s) }

var languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)

// Language is a language tag such as "de" or "en".
type Language struct{ s string }

// ParseLanguage checks a language tag (case-insensitive).
func ParseLanguage(s string) (Language, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if !languagePattern.MatchString(t) {
		return Language{}, fmt.Errorf("%w: language %q must be a tag such as de or en", ErrInvalid, s)
	}
	return Language{s: t}, nil
}

func (l Language) String() string { return l.s }

// IsZero reports whether l is no language.
func (l Language) IsZero() bool { return l.s == "" }

// Date is a day without a time, such as the buy-on date of an item. The zero
// Date is no date.
type Date struct{ t time.Time }

// ParseDate reads YYYY-MM-DD.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return Date{}, fmt.Errorf("%w: date %q must be YYYY-MM-DD", ErrInvalid, s)
	}
	return Date{t: t}, nil
}

// DateOf is the day t falls on in t's own time zone.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{t: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return d.t.Format(time.DateOnly)
}

// IsZero reports whether d is no date.
func (d Date) IsZero() bool { return d.t.IsZero() }

// Before reports whether d is a day earlier than o. A zero date is before
// nothing and after nothing.
func (d Date) Before(o Date) bool { return !d.IsZero() && !o.IsZero() && d.t.Before(o.t) }

// After reports whether d is a day later than o.
func (d Date) After(o Date) bool { return o.Before(d) }

// CategoryID identifies a category; it is an integer that is never reused.
type CategoryID struct{ n int64 }

// ParseCategoryID checks the ID of a stored category (1 or more).
func ParseCategoryID(n int64) (CategoryID, error) {
	if n < 1 {
		return CategoryID{}, fmt.Errorf("%w: category id %d must be 1 or more", ErrInvalid, n)
	}
	return CategoryID{n: n}, nil
}

// Int64 returns the number, for storage.
func (c CategoryID) Int64() int64 { return c.n }

func (c CategoryID) String() string {
	if c.IsZero() {
		return ""
	}
	return fmt.Sprint(c.n)
}

// IsZero reports whether c is no category.
func (c CategoryID) IsZero() bool { return c.n == 0 }

// ItemID identifies a stored item. Items that are not stored yet have none.
type ItemID struct{ n int64 }

// ParseItemID checks the ID of a stored item (1 or more).
func ParseItemID(n int64) (ItemID, error) {
	if n < 1 {
		return ItemID{}, fmt.Errorf("%w: item id %d must be 1 or more", ErrInvalid, n)
	}
	return ItemID{n: n}, nil
}

// Int64 returns the number, for storage.
func (i ItemID) Int64() int64 { return i.n }

// IsZero reports whether i is no ID.
func (i ItemID) IsZero() bool { return i.n == 0 }

// CategoryRef is how a caller names a category: a name or alias in any
// language, or the ID. The zero value names none.
type CategoryRef struct {
	id    CategoryID
	label Label
}

// ParseCategoryRef reads a category as a caller gives it; "" is none. Digits
// are an ID.
func ParseCategoryRef(s string) (CategoryRef, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return CategoryRef{}, nil
	}
	if strings.Trim(s, "0123456789") == "" {
		var n int64
		if _, err := fmt.Sscan(s, &n); err != nil || len(s) > 18 {
			return CategoryRef{}, fmt.Errorf("%w: category id %q is too large", ErrInvalid, s)
		}
		id, err := ParseCategoryID(n)
		return CategoryRef{id: id}, err
	}
	l, err := ParseLabel(s)
	return CategoryRef{label: l}, err
}

// RefOf names a category by its ID.
func RefOf(id CategoryID) CategoryRef { return CategoryRef{id: id} }

// IsZero reports whether r names no category.
func (r CategoryRef) IsZero() bool { return r.id.IsZero() && r.label.IsZero() }

func (r CategoryRef) String() string {
	if !r.id.IsZero() {
		return r.id.String()
	}
	return r.label.String()
}
