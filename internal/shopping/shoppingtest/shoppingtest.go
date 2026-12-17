// Package shoppingtest has fakes for testing code that uses the shopping
// domain: an in-memory store and a clock you set.
package shoppingtest

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/subpathdev/shopping/internal/shopping"
)

// Clock is a clock that stands still until it is set.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// NewClock returns a clock at t.
func NewClock(t time.Time) *Clock { return &Clock{t: t} }

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance moves the clock on by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// Memory is a shopping.OnceList that keeps everything in memory.
type Memory struct {
	mu      sync.Mutex
	cats    []shopping.Category
	items   []shopping.Item // including archived ones
	applied map[string]bool
	nextCat int64
	nextItm int64
}

// NewMemory returns an empty store with the given categories; each is a map of
// language tag to names, the first name being the display name.
func NewMemory(cats ...map[string][]string) *Memory {
	m := &Memory{applied: map[string]bool{}}
	for _, c := range cats {
		names := map[shopping.Language][]shopping.Label{}
		for tag, labels := range c {
			lang, err := shopping.ParseLanguage(tag)
			if err != nil {
				panic(err)
			}
			for _, l := range labels {
				label, err := shopping.ParseLabel(l)
				if err != nil {
					panic(err)
				}
				names[lang] = append(names[lang], label)
			}
		}
		m.nextCat++
		id, _ := shopping.ParseCategoryID(m.nextCat)
		cat, err := shopping.RestoreCategory(id, names)
		if err != nil {
			panic(err)
		}
		m.cats = append(m.cats, cat)
	}
	return m
}

// Seeded returns a store with the categories of the first migration of the
// real service.
func Seeded() *Memory {
	return NewMemory(
		map[string][]string{"de": {"Supermarkt", "Aldi", "Rewe", "Lidl"}, "en": {"supermarket", "grocery store"}},
		map[string][]string{"de": {"Drogerie", "dm", "Rossmann"}, "en": {"drugstore"}},
		map[string][]string{"de": {"Möbelhaus", "Ikea"}, "en": {"furniture store", "Ikea"}},
		map[string][]string{"de": {"Baumarkt"}, "en": {"hardware store"}},
		map[string][]string{"de": {"Apotheke"}, "en": {"pharmacy"}},
	)
}

func (m *Memory) shop() (shopping.Shop, error) {
	var live []shopping.Item
	for _, it := range m.items {
		if it.IsOpen() || it.IsBought() {
			live = append(live, it)
		}
	}
	return shopping.RestoreShop(m.cats, live)
}

func (m *Memory) Load(context.Context) (shopping.Shop, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shop()
}

func (m *Memory) Update(ctx context.Context, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, error) {
	sh, _, err := m.update(ctx, shopping.OpID{}, change)
	return sh, err
}

func (m *Memory) UpdateOnce(ctx context.Context, id shopping.OpID, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	return m.update(ctx, id, change)
}

func (m *Memory) update(_ context.Context, id shopping.OpID, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !id.IsZero() {
		if m.applied[id.String()] {
			return nil, false, nil
		}
	}
	cur, err := m.shop()
	if err != nil {
		return nil, false, err
	}
	next, err := change(cur)
	if errors.Is(err, shopping.ErrNoChange) {
		if !id.IsZero() {
			m.applied[id.String()] = true
		}
		return cur, true, err
	}
	if err != nil {
		return nil, true, err
	}
	var cats []shopping.Category
	for _, c := range next.Categories() {
		if c.ID().IsZero() {
			m.nextCat++
			cid, _ := shopping.ParseCategoryID(m.nextCat)
			names := map[shopping.Language][]shopping.Label{}
			for _, l := range c.Languages() {
				names[l] = c.Names(l)
			}
			if c, err = shopping.RestoreCategory(cid, names); err != nil {
				return nil, true, err
			}
		}
		cats = append(cats, c)
	}
	items := make([]shopping.Item, 0, len(m.items))
	for _, it := range m.items {
		if !it.IsOpen() && !it.IsBought() {
			items = append(items, it) // history stays
		}
	}
	for _, it := range next.Items() {
		if it.ID().IsZero() {
			m.nextItm++
			iid, _ := shopping.ParseItemID(m.nextItm)
			if it, err = shopping.RestoreItem(shopping.ItemRecord{
				ID: iid, Name: it.Name(), Quantity: it.Quantity(), Category: it.Category(), BuyOn: it.BuyOn(),
				Status: it.Status(), AddedAt: it.AddedAt(), BoughtAt: it.BoughtAt(), ArchivedAt: it.ArchivedAt(),
			}); err != nil {
				return nil, true, err
			}
		}
		items = append(items, it)
	}
	m.cats, m.items = cats, items
	if !id.IsZero() {
		m.applied[id.String()] = true
	}
	sh, err := m.shop()
	return sh, true, err
}

// History returns the archived items, for tests.
func (m *Memory) History() []shopping.Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []shopping.Item
	for _, it := range m.items {
		if !it.IsOpen() && !it.IsBought() {
			out = append(out, it)
		}
	}
	return out
}
