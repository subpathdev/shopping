package shopping

import (
	"fmt"
	"time"
)

// Status says where an item is: still to buy, bought, or archived by
// clear_bought (hidden, but kept as history).
type Status struct{ s string }

var (
	statusOpen     = Status{"open"}
	statusBought   = Status{"bought"}
	statusArchived = Status{"archived"}
)

// ParseStatus reads a stored status: open, bought or archived.
func ParseStatus(s string) (Status, error) {
	for _, st := range []Status{statusOpen, statusBought, statusArchived} {
		if st.s == s {
			return st, nil
		}
	}
	return Status{}, fmt.Errorf("%w: unknown item status %q", ErrInvalid, s)
}

func (s Status) String() string { return s.s }

// IsZero reports whether s is no status.
func (s Status) IsZero() bool { return s.s == "" }

// ItemRecord is the stored form of an item, which adapters pass to
// RestoreItem. It is a plain carrier: RestoreItem checks it.
type ItemRecord struct {
	ID         ItemID
	Name       Name
	Quantity   Quantity
	Category   CategoryID // zero: no category yet
	BuyOn      Date       // zero: whenever
	Status     Status
	AddedAt    time.Time
	BoughtAt   time.Time
	ArchivedAt time.Time
	// AddedBy and BoughtBy are zero for items from before there were members.
	AddedBy  MemberID
	BoughtBy MemberID
	// Private items are visible and changeable only by AddedBy.
	Private bool
	// Position orders the open items of a household by hand: lower comes
	// first. Zero means "not stored yet" and sorts last. It is a number with
	// no rule of its own, so it stays a plain int64.
	Position int64
}

// Item is one thing to buy. It is immutable; the use cases work out new items.
type Item interface {
	// ID is zero for an item that is not stored yet.
	ID() ItemID
	Name() Name
	Quantity() Quantity
	// Category is zero for "no category yet".
	Category() CategoryID
	// BuyOn is zero for "whenever".
	BuyOn() Date
	Status() Status
	IsOpen() bool
	IsBought() bool
	AddedAt() time.Time
	BoughtAt() time.Time
	ArchivedAt() time.Time
	// AddedBy is zero for an item from before there were members.
	AddedBy() MemberID
	// BoughtBy is zero while the item is open.
	BoughtBy() MemberID
	// Private says that only AddedBy sees the item.
	Private() bool
	// Position is the place in the household's manual order, zero if not
	// stored yet. Only the order of positions means something, never a value.
	Position() int64
}

type item struct{ rec ItemRecord }

// RestoreItem is for adapters that read a stored item.
func RestoreItem(r ItemRecord) (Item, error) {
	switch {
	case r.Name.IsZero():
		return nil, fmt.Errorf("%w: an item without a name", ErrInvalid)
	case r.Status.IsZero():
		return nil, fmt.Errorf("%w: item %q has no status", ErrInvalid, r.Name)
	case r.AddedAt.IsZero():
		return nil, fmt.Errorf("%w: item %q has no added time", ErrInvalid, r.Name)
	case r.Private && r.AddedBy.IsZero():
		return nil, fmt.Errorf("%w: private item %q has no owner", ErrInvalid, r.Name)
	}
	return item{rec: r}, nil
}

func (i item) ID() ItemID            { return i.rec.ID }
func (i item) Name() Name            { return i.rec.Name }
func (i item) Quantity() Quantity    { return i.rec.Quantity }
func (i item) Category() CategoryID  { return i.rec.Category }
func (i item) BuyOn() Date           { return i.rec.BuyOn }
func (i item) Status() Status        { return i.rec.Status }
func (i item) IsOpen() bool          { return i.rec.Status == statusOpen }
func (i item) IsBought() bool        { return i.rec.Status == statusBought }
func (i item) AddedAt() time.Time    { return i.rec.AddedAt }
func (i item) BoughtAt() time.Time   { return i.rec.BoughtAt }
func (i item) ArchivedAt() time.Time { return i.rec.ArchivedAt }
func (i item) AddedBy() MemberID     { return i.rec.AddedBy }
func (i item) BoughtBy() MemberID    { return i.rec.BoughtBy }
func (i item) Private() bool         { return i.rec.Private }
func (i item) Position() int64       { return i.rec.Position }

// asItem returns i as the implementation the rules work on.
func asItem(i Item) item {
	if v, ok := i.(item); ok {
		return v
	}
	return item{rec: ItemRecord{
		ID: i.ID(), Name: i.Name(), Quantity: i.Quantity(), Category: i.Category(), BuyOn: i.BuyOn(),
		Status: i.Status(), AddedAt: i.AddedAt(), BoughtAt: i.BoughtAt(), ArchivedAt: i.ArchivedAt(),
		AddedBy: i.AddedBy(), BoughtBy: i.BoughtBy(), Private: i.Private(), Position: i.Position(),
	}}
}

// stamp makes a time comparable and storable: UTC, whole seconds.
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }
