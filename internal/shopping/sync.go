package shopping

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

// MaxOperations bounds the operations of one Apply call.
const MaxOperations = 100

var errDuplicate = errors.New("operation already applied")

var opIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// OpID names one operation of a client, chosen by the client (a UUID, say),
// so that sending it again is harmless.
type OpID struct{ s string }

// ParseOpID checks an operation ID: 8 to 64 letters, digits, - and _.
func ParseOpID(s string) (OpID, error) {
	if !opIDPattern.MatchString(s) {
		return OpID{}, fmt.Errorf("%w: operation id %q must be 8 to 64 letters, digits, - or _", ErrInvalid, s)
	}
	return OpID{s: s}, nil
}

func (o OpID) String() string { return o.s }

// IsZero reports whether o is no ID.
func (o OpID) IsZero() bool { return o.s == "" }

// OnceList is a ShoppingList that can also apply a change at most once per
// operation ID.
type OnceList interface {
	ShoppingList
	// UpdateOnce is Update, but only if id has not been applied before; it
	// records id in the same step. applied is false if it had been, and
	// change was not called. If change returns ErrNoChange, id is recorded
	// all the same and the error is returned.
	UpdateOnce(ctx context.Context, id OpID, change func(Shop) (Shop, error)) (sh Shop, applied bool, err error)
}

// Sync applies the queued operations of a client, the way a phone that was
// offline sends them.
type Sync interface {
	// Apply applies the operations in order, each at most once ever. An
	// operation that is wrong (invalid or too large) is reported as rejected
	// and does not stop the others; any other error stops the call, and the
	// operations before it stay applied.
	Apply(ctx context.Context, ops []Operation) ([]OperationResult, error)
}

type opKind int

const (
	opAdd opKind = iota + 1
	opCheck
	opRemove
	opClear
	opUncheck
	opUpdate
	opOrder
)

// Operation is one queued change: add, check, uncheck, remove, update, order
// or clear bought.
type Operation struct {
	id       OpID
	kind     opKind
	items    []NewItem
	names    []Name
	category CategoryRef
	changes  ItemChanges
}

// AddOperation queues Add.
func AddOperation(id OpID, items []NewItem) Operation {
	return Operation{id: id, kind: opAdd, items: items}
}

// CheckOperation queues Check.
func CheckOperation(id OpID, names []Name) Operation {
	return Operation{id: id, kind: opCheck, names: names}
}

// UncheckOperation queues Update with Bought false: bought items go back on
// the list. Repeating it is harmless: the name is open then.
func UncheckOperation(id OpID, names []Name) Operation {
	return Operation{id: id, kind: opUncheck, names: names}
}

// RemoveOperation queues Remove.
func RemoveOperation(id OpID, names []Name) Operation {
	return Operation{id: id, kind: opRemove, names: names}
}

// UpdateOperation queues Update for the open items the names mean; the
// names are exact. At least one field of c must be set.
func UpdateOperation(id OpID, c ItemChanges) Operation {
	return Operation{id: id, kind: opUpdate, names: c.Names, changes: c}
}

// OrderOperation queues Reorder: the open items of the names, exact, in this
// order. Repeating it changes nothing.
func OrderOperation(id OpID, names []Name) Operation {
	return Operation{id: id, kind: opOrder, names: names}
}

// ClearOperation queues ClearBought; the zero category clears all.
func ClearOperation(id OpID, c CategoryRef) Operation {
	return Operation{id: id, kind: opClear, category: c}
}

// ID returns the operation's ID.
func (o Operation) ID() OpID { return o.id }

// OperationResult says what one operation did.
type OperationResult struct {
	ID OpID
	// Duplicate means the operation was applied before; nothing was done.
	Duplicate bool
	// Rejected is ErrInvalid or ErrTooLarge: the operation can never work and
	// should be dropped by the client.
	Rejected error
	Added    []AddEntry
	Matched  []MatchEntry
	Cleared  []ItemView
	Changed  bool
}

type syncer struct {
	store OnceList
	clock Clock
	set   Settings
}

// NewSync returns the sync use case on store.
func NewSync(store OnceList, clock Clock, set Settings) Sync {
	return &syncer{store: store, clock: clock, set: set}
}

func (s *syncer) Apply(ctx context.Context, ops []Operation) ([]OperationResult, error) {
	if err := checkBatch("operations", len(ops)); err != nil {
		return nil, err
	}
	if len(ops) > MaxOperations {
		return nil, fmt.Errorf("%w: at most %d operations per call, got %d", ErrTooLarge, MaxOperations, len(ops))
	}
	out := make([]OperationResult, 0, len(ops))
	for _, op := range ops {
		if op.id.IsZero() || op.kind == 0 {
			return nil, fmt.Errorf("%w: an operation without id or kind", ErrInvalid)
		}
		r, err := s.apply(ctx, op)
		switch {
		case errors.Is(err, errDuplicate):
			r.Duplicate = true
		case errors.Is(err, ErrInvalid), errors.Is(err, ErrTooLarge):
			r.Rejected = err
		case err != nil:
			return out, err
		}
		r.ID = op.id
		out = append(out, r)
	}
	return out, nil
}

func (s *syncer) apply(ctx context.Context, op Operation) (OperationResult, error) {
	svc := newService(s.store, s.clock, s.set)
	svc.once, svc.id = s.store, op.id
	var r OperationResult
	var err error
	switch op.kind {
	case opAdd:
		var a AddResult
		a, err = svc.Add(ctx, NewItems{Items: op.items})
		r.Added, r.Changed = a.Entries, a.Changed
	case opCheck:
		var m MatchResult
		m, err = svc.Check(ctx, ByName{Names: op.names, Exact: true})
		r.Matched, r.Changed = m.Entries, m.Changed
	case opRemove:
		var m MatchResult
		m, err = svc.Remove(ctx, ByName{Names: op.names, Exact: true})
		r.Matched, r.Changed = m.Entries, m.Changed
	case opUncheck:
		var m MatchResult
		reopen := false
		m, err = svc.Update(ctx, ItemChanges{Names: op.names, Exact: true, Bought: &reopen})
		r.Matched, r.Changed = m.Entries, m.Changed
	case opUpdate:
		var m MatchResult
		ch := op.changes
		ch.Exact = true
		m, err = svc.Update(ctx, ch)
		r.Matched, r.Changed = m.Entries, m.Changed
	case opOrder:
		var m MatchResult
		m, err = svc.Reorder(ctx, Order{Names: op.names, Exact: true})
		r.Matched, r.Changed = m.Entries, m.Changed
	case opClear:
		var c Cleared
		c, err = svc.ClearBought(ctx, ClearQuery{Category: op.category})
		r.Cleared, r.Changed = c.Items, c.Changed
	}
	return r, err
}
