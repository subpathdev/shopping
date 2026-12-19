// Package shoppingtest has fakes for testing code that uses the shopping
// domain: an in-memory store and a clock you set.
package shoppingtest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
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
	members []shopping.Member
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

// hidden says whether an item is private to a member other than me.
func hidden(it shopping.Item, me shopping.MemberID) bool {
	return it.Private() && it.AddedBy() != me
}

func (m *Memory) shop(me shopping.MemberID) (shopping.Shop, error) {
	var live []shopping.Item
	for _, it := range m.items {
		if (it.IsOpen() || it.IsBought()) && !hidden(it, me) {
			live = append(live, it)
		}
	}
	return shopping.RestoreShop(m.cats, live, m.members)
}

// meFrom is the member of the call; a call without a caller is refused, as
// the real store does.
func meFrom(ctx context.Context) (shopping.MemberID, error) {
	c, err := shopping.RequireCaller(ctx)
	if err != nil {
		return shopping.MemberID{}, err
	}
	return c.Member().ID(), nil
}

func (m *Memory) Load(ctx context.Context) (shopping.Shop, error) {
	me, err := meFrom(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shop(me)
}

func (m *Memory) Update(ctx context.Context, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, error) {
	sh, _, err := m.update(ctx, shopping.OpID{}, change)
	return sh, err
}

func (m *Memory) UpdateOnce(ctx context.Context, id shopping.OpID, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	return m.update(ctx, id, change)
}

func (m *Memory) update(ctx context.Context, id shopping.OpID, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	me, err := meFrom(ctx)
	if err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !id.IsZero() {
		if m.applied[id.String()] {
			return nil, false, nil
		}
	}
	cur, err := m.shop(me)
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
	merges := shopping.Merges(next)
	items := make([]shopping.Item, 0, len(m.items))
	for _, it := range m.items {
		if (!it.IsOpen() && !it.IsBought()) || hidden(it, me) {
			items = append(items, followCategory(it, cats, merges)) // history and what others keep private stay
		}
	}
	for _, it := range next.Items() {
		if it.ID().IsZero() {
			m.nextItm++
			iid, _ := shopping.ParseItemID(m.nextItm)
			if it, err = shopping.RestoreItem(shopping.ItemRecord{
				ID: iid, Name: it.Name(), Quantity: it.Quantity(), Category: it.Category(), BuyOn: it.BuyOn(),
				Status: it.Status(), AddedAt: it.AddedAt(), BoughtAt: it.BoughtAt(), ArchivedAt: it.ArchivedAt(),
				AddedBy: it.AddedBy(), BoughtBy: it.BoughtBy(), Private: it.Private(),
				Position: int64(m.nextItm), // the next place at the end, as the SQLite store does
			}); err != nil {
				return nil, true, err
			}
		}
		items = append(items, it)
	}
	slices.SortStableFunc(items, func(a, b shopping.Item) int { return cmp.Compare(a.ID().Int64(), b.ID().Int64()) })
	m.cats, m.items = cats, items
	if !id.IsZero() {
		m.applied[id.String()] = true
	}
	sh, err := m.shop(me)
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

// SetMembers sets the members the shops of this store list.
func (m *Memory) SetMembers(members ...shopping.Member) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.members = members
}

// Member returns a member of household 1 for tests: id n, named name, in the
// language lang (a tag, or "" for the household's).
func Member(n int64, name, lang string) shopping.Member {
	id, _ := shopping.ParseMemberID(n)
	hid, _ := shopping.ParseHouseholdID(1)
	sub, _ := shopping.ParseSubject(fmt.Sprint("subject-", n))
	rec := shopping.MemberRecord{ID: id, Household: hid, Subject: sub, Name: name, Role: shopping.MemberRole(), JoinedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	if lang != "" {
		rec.Language, _ = shopping.ParseLanguage(lang)
	}
	if n == 1 {
		rec.Role = shopping.OwnerRole()
	}
	m, err := shopping.RestoreMember(rec)
	if err != nil {
		panic(err)
	}
	return m
}

// As returns ctx with the member as caller, in a household whose default
// language is de.
func As(ctx context.Context, m shopping.Member) context.Context {
	hid, _ := shopping.ParseHouseholdID(m.Household().Int64())
	h, err := shopping.RestoreHousehold(shopping.HouseholdRecord{ID: hid, Name: "Test", DefaultLanguage: mustLang("de"), CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		panic(err)
	}
	c, err := shopping.NewCaller(m, h)
	if err != nil {
		panic(err)
	}
	return shopping.WithCaller(ctx, c)
}

// Context returns ctx for the first test member, "Jan" (owner), and makes
// the store list him.
func Context(ctx context.Context) context.Context { return As(ctx, Member(1, "Jan", "")) }

func mustLang(s string) shopping.Language {
	l, err := shopping.ParseLanguage(s)
	if err != nil {
		panic(err)
	}
	return l
}

// followCategory moves an item the change did not see into the category its
// own was merged into, or drops the category if that was deleted.
func followCategory(it shopping.Item, cats []shopping.Category, merges map[int64]int64) shopping.Item {
	cur := it.Category()
	if cur.IsZero() {
		return it
	}
	for _, c := range cats {
		if c.ID() == cur {
			return it
		}
	}
	to, _ := shopping.ParseCategoryID(merges[cur.Int64()]) // zero if it was deleted
	rec := shopping.ItemRecord{
		ID: it.ID(), Name: it.Name(), Quantity: it.Quantity(), Category: to, BuyOn: it.BuyOn(),
		Status: it.Status(), AddedAt: it.AddedAt(), BoughtAt: it.BoughtAt(), ArchivedAt: it.ArchivedAt(),
		AddedBy: it.AddedBy(), BoughtBy: it.BoughtBy(), Private: it.Private(),
	}
	if moved, err := shopping.RestoreItem(rec); err == nil {
		return moved
	}
	return it
}
