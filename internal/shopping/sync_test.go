package shopping

import (
	"context"
	"errors"
	"testing"
)

// memOnce is a memStore that remembers operation IDs.
type memOnce struct {
	memStore
	seen map[OpID]bool
}

func (m *memOnce) UpdateOnce(ctx context.Context, id OpID, change func(List) (List, error)) (bool, error) {
	if m.seen[id] {
		return false, nil
	}
	if m.seen == nil {
		m.seen = map[OpID]bool{}
	}
	m.seen[id] = true
	return true, m.Update(ctx, change)
}

func opID(t *testing.T, s string) OpID {
	t.Helper()
	id, err := ParseOpID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestParseOpID(t *testing.T) {
	for _, in := range []string{"", "short", "has space 123", "ünicode-123", "a/b/c/d/e/f/g"} {
		if _, err := ParseOpID(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseOpID(%q) = %v", in, err)
		}
	}
	for _, in := range []string{"12345678", "0b3f6a1e-7c1d-4b53-9c1a-2f6a3d9b8e11", "op_1-a2b3c4"} {
		if _, err := ParseOpID(in); err != nil {
			t.Errorf("ParseOpID(%q) = %v", in, err)
		}
	}
}

func TestApplyQueue(t *testing.T) {
	ctx := context.Background()
	m := &memOnce{}
	s := NewSync(m)
	queue := []Operation{
		AddOperation(opID(t, "op-000001"), []Item{item(t, "milk", "1 l", "Dairy"), item(t, "salt", "", "")}),
		CheckOperation(opID(t, "op-000002"), names(t, "salt", "bread")),
		AddOperation(opID(t, "op-000003"), []Item{item(t, "milk", "", "")}),
		ClearOperation(opID(t, "op-000004")),
	}
	res, err := s.Apply(ctx, queue)
	if err != nil || len(res) != 4 {
		t.Fatal(res, err)
	}
	if !res[0].Changed || len(res[0].Added) != 2 || res[1].Matched[1].Outcome != outcomeNotFound || res[2].Changed || len(res[3].Cleared) != 1 {
		t.Errorf("results %+v", res)
	}
	if got := line(m.list.Open()); got != "milk (1 l)" || len(m.list.Bought()) != 0 {
		t.Errorf("list %q", got)
	}
	// Sending the same queue again, as a phone does after a lost answer, is
	// harmless.
	again, err := s.Apply(ctx, queue)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range again {
		if !r.Duplicate || r.Changed {
			t.Errorf("replay %+v", r)
		}
	}
	if line(m.list.Open()) != "milk (1 l)" {
		t.Errorf("list after replay %q", line(m.list.Open()))
	}
}

func TestApplyRejectsBadOperationsOnly(t *testing.T) {
	ctx := context.Background()
	m := &memOnce{}
	res, err := NewSync(m).Apply(ctx, []Operation{
		CheckOperation(opID(t, "op-000001"), nil), // no names: wrong for ever
		AddOperation(opID(t, "op-000002"), []Item{item(t, "milk", "", "")}),
	})
	if err != nil || !errors.Is(res[0].Rejected, ErrInvalid) || res[1].Rejected != nil || !res[1].Changed {
		t.Errorf("res %+v err %v", res, err)
	}
	if _, err := NewSync(m).Apply(ctx, nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty queue: %v", err)
	}
	if _, err := NewSync(m).Apply(ctx, []Operation{{}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("zero operation: %v", err)
	}
	many := make([]Operation, MaxOperations+1)
	for i := range many {
		many[i] = ClearOperation(opID(t, "op-0000001"))
	}
	if _, err := NewSync(m).Apply(ctx, many); !errors.Is(err, ErrTooLarge) {
		t.Errorf("long queue: %v", err)
	}
}

func TestApplyStopsOnStorageError(t *testing.T) {
	boom := errors.New("disk")
	s := NewSync(failingOnce{boom})
	res, err := s.Apply(context.Background(), []Operation{ClearOperation(opID(t, "op-000001"))})
	if !errors.Is(err, boom) || len(res) != 0 {
		t.Errorf("res %v err %v", res, err)
	}
}

type failingOnce struct{ err error }

func (f failingOnce) Load(context.Context) (List, error) { return nil, f.err }
func (f failingOnce) Update(context.Context, func(List) (List, error)) error {
	return f.err
}
func (f failingOnce) UpdateOnce(context.Context, OpID, func(List) (List, error)) (bool, error) {
	return false, f.err
}
