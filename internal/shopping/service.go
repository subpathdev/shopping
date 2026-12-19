package shopping

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// MaxBatch bounds the items or names of one call.
const MaxBatch = 50

// ShoppingList is the storage, defined by the use cases. A change is one
// write on the data as it is at that moment.
type ShoppingList interface {
	// Load returns the shop, empty if nothing is stored yet.
	Load(ctx context.Context) (Shop, error)
	// Update applies change to the stored shop and stores the result in one
	// step, returning the stored shop (with the IDs of what is new) once it
	// is durable. Items and categories that have no ID yet are stored with
	// one; items that are missing from the result are deleted, except
	// archived ones, which are history. If change returns ErrNoChange,
	// nothing is stored and Update returns the current shop with that error.
	// change must not have effects besides its result.
	Update(ctx context.Context, change func(Shop) (Shop, error)) (Shop, error)
}

// Settings are the service's defaults. The zero value is German and UTC.
type Settings struct {
	// DefaultLanguage is the language of names when a call passes none.
	DefaultLanguage Language
	// Location decides what "today" is, for overdue dates.
	Location *time.Location
}

// Service is what the shopping tools can do.
type Service interface {
	// Add puts items on the list. An item that is already open is not added
	// again; a quantity, category or date passed for it replaces the old one.
	Add(ctx context.Context, a NewItems) (AddResult, error)
	// List returns the open items grouped by category. It changes nothing.
	List(ctx context.Context, q ListQuery) (Listing, error)
	// Categories returns the known categories. It changes nothing.
	Categories(ctx context.Context, l Language) ([]CategoryView, error)
	// SaveCategory creates a category or adds names to one.
	SaveCategory(ctx context.Context, s SaveCategory) (SavedCategory, error)
	// RenameCategory replaces one name of a category in one language.
	RenameCategory(ctx context.Context, r RenameCategory) (CategoryChange, error)
	// RemoveCategoryName removes one name; the last name cannot go.
	RemoveCategoryName(ctx context.Context, r RemoveCategoryName) (CategoryChange, error)
	// DeleteCategory deletes a category after a preview with confirm set.
	DeleteCategory(ctx context.Context, d DeleteCategory) (CategoryDeletion, error)
	// MergeCategories moves the items and names of one category into another.
	MergeCategories(ctx context.Context, m MergeCategories) (CategoryChange, error)
	// Check marks the open items the names mean as bought.
	Check(ctx context.Context, m ByName) (MatchResult, error)
	// Update changes fields of the open items the names mean.
	Update(ctx context.Context, u ItemChanges) (MatchResult, error)
	// Remove deletes the items the names mean, open or bought.
	Remove(ctx context.Context, m ByName) (MatchResult, error)
	// ClearBought archives the bought items.
	ClearBought(ctx context.Context, c ClearQuery) (Cleared, error)
	// Reorder puts the open items the names mean into the given order, the
	// way a person sorts the shop route by hand.
	Reorder(ctx context.Context, o Order) (MatchResult, error)
}

// MaxOrderNames bounds the names of one Reorder call: a whole category.
const MaxOrderNames = 200

// Order is the input of Reorder: names in the order they should have.
type Order struct {
	Names []Name
	// Exact as in ByName.
	Exact bool
}

// NewItem is one item to add. Category and BuyOn may be zero.
type NewItem struct {
	Name     Name
	Quantity Quantity
	Category CategoryRef
	BuyOn    Date
	// Private makes the item visible to the caller only. It is applied when
	// the item is new; for an open item of the same kind (private or not) the
	// usual rules for duplicates hold.
	Private bool
}

// NewItems is the input of Add.
type NewItems struct{ Items []NewItem }

// ByName is the input of Check and Remove: names as a person says them.
type ByName struct {
	Names []Name
	// Exact makes a name mean only an item of that name (ignoring case), never
	// an item it is part of. Queued operations of a client use it.
	Exact bool
}

// ItemChanges is the input of Update. A nil field is left as it is; a pointer
// to a zero value clears the field.
type ItemChanges struct {
	Names []Name
	// Exact as in ByName.
	Exact    bool
	Category *CategoryRef
	BuyOn    *Date
	Quantity *Quantity
	// Private changes the flag of items the caller added; for any other item
	// it is refused.
	Private *bool
	// Bought false puts bought items back on the list ("reopens" them, the
	// last one bought of a name); true marks open items as bought. Nil leaves
	// the status alone and works on the open items.
	Bought *bool
}

// ListQuery is the input of List.
type ListQuery struct {
	Category      CategoryRef // zero: all
	OnOrBefore    Date        // zero: no limit; undated items always count
	Language      Language    // zero: the default
	IncludeBought bool
}

// ClearQuery is the input of ClearBought.
type ClearQuery struct {
	Category CategoryRef // zero: all
}

// SaveCategory is the input of SaveCategory. Without Category a new one is
// created; the first name of a language is its display name.
type SaveCategory struct {
	Names    map[Language][]Label
	Category CategoryRef
}

// Outcome says what happened to one item or name of a call.
type Outcome struct{ s string }

var (
	outcomeAdded         = Outcome{"added"}
	outcomeAlreadyListed = Outcome{"already_listed"}
	outcomeUpdated       = Outcome{"updated"}
	outcomeOrdered       = Outcome{"ordered"}
	outcomeUnchanged     = Outcome{"unchanged"}
	outcomeChecked       = Outcome{"checked"}
	outcomeReopened      = Outcome{"reopened"}
	outcomeAlreadyOpen   = Outcome{"already_open"}
	outcomeAlreadyBought = Outcome{"already_bought"}
	outcomeRemoved       = Outcome{"removed"}
	outcomeNotFound      = Outcome{"not_found"}
	outcomeAmbiguous     = Outcome{"ambiguous"}
	// outcomeNotYours: only the member who added an item may make it private.
	outcomeNotYours        = Outcome{"not_yours"}
	outcomeUnknownCategory = Outcome{"unknown_category"}
	outcomeCreated         = Outcome{"created"}
	outcomeExtended        = Outcome{"extended"}
)

func (o Outcome) String() string { return o.s }

// ItemView is an item as a person sees it: with the name of its category.
type ItemView struct {
	Item Item
	// Category is the display name of the item's category in the language of
	// the call; empty if it has none.
	Category string
	// Overdue is set for an open item whose buy-on date is before today.
	Overdue bool
	// AddedBy and BoughtBy are the display names of the members, empty if
	// unknown (the item is from before there were members).
	AddedBy  string
	BoughtBy string
}

// CategoryView is a category as a person sees it, in one language.
type CategoryView struct {
	ID       CategoryID
	Language Language // the language Name and Aliases are in
	Name     Label
	Aliases  []Label
}

// AddEntry reports one item of Add.
type AddEntry struct {
	Item    ItemView // as it is on the list now
	Outcome Outcome
	// Before is the item as it was, for an update; its Item is nil otherwise.
	Before ItemView
	// UnknownCategory is the category the caller named that does not exist;
	// the item has no category (or keeps its old one).
	UnknownCategory CategoryRef
}

// AddResult is the result of Add.
type AddResult struct {
	Entries []AddEntry
	// Known lists the categories when one was unknown, so they can be
	// corrected.
	Known   []CategoryView
	Changed bool
}

// MatchEntry reports one name of Check, Update or Remove. Items are the items
// it changed or, for an ambiguous or already bought one, the items it meant.
type MatchEntry struct {
	Name    Name // as it was passed
	Outcome Outcome
	Items   []ItemView
}

// MatchResult is the result of Check, Update and Remove.
type MatchResult struct {
	Entries []MatchEntry
	// Known lists the categories when one was unknown (Update).
	Known   []CategoryView
	Changed bool
}

// Group is the open items of one category, ordered by buy-on date with the
// undated last.
type Group struct {
	// Category is zero for the items that have none.
	Category CategoryID
	// Name is the display name in the language of the call, or a text for
	// "no category yet".
	Name  string
	Items []ItemView
}

// Listing is the result of List.
type Listing struct {
	Language Language // the language of the names
	Today    Date
	Groups   []Group
	Bought   []ItemView // only if asked for
}

// Cleared is the result of ClearBought.
type Cleared struct {
	Items   []ItemView
	Changed bool
}

// SavedCategory is the result of SaveCategory.
type SavedCategory struct {
	Category CategoryView
	Outcome  Outcome // created, extended or unchanged
	Added    []Label
}

type service struct {
	// caller, lang and fallback are set per call by scoped.
	caller Caller
	// fallback is the household's default language, where a name has none in
	// the language asked for.
	fallback Language
	store    ShoppingList
	// once and id make the changes of this value apply only once; used by
	// Sync, which makes a service per operation.
	once  OnceList
	id    OpID
	clock Clock
	lang  Language
	loc   *time.Location
}

// NewService returns the shopping use cases on store.
func NewService(store ShoppingList, clock Clock, set Settings) Service {
	return newService(store, clock, set)
}

func newService(store ShoppingList, clock Clock, set Settings) *service {
	s := &service{store: store, clock: clock, lang: set.DefaultLanguage, loc: set.Location}
	if s.lang.IsZero() {
		s.lang = Language{"de"}
	}
	if s.loc == nil {
		s.loc = time.UTC
	}
	return s
}

// scoped returns the service for the caller of ctx: its language settings
// are the member's and its household's. A call without a caller is refused.
func (s *service) scoped(ctx context.Context) (*service, error) {
	c, err := RequireCaller(ctx)
	if err != nil {
		return nil, err
	}
	cp := *s
	cp.caller = c
	cp.fallback = c.Household().DefaultLanguage()
	cp.lang = cp.fallback
	if l := c.Member().Language(); !l.IsZero() {
		cp.lang = l
	}
	return &cp, nil
}

func (s *service) me() MemberID { return s.caller.Member().ID() }

func (s *service) today() Date { return DateOf(s.clock.Now().In(s.loc)) }

func (s *service) language(l Language) Language {
	if l.IsZero() {
		return s.lang
	}
	return l
}

// update makes one change to the stored shop. ErrNoChange is not a failure:
// the result the change worked out still counts, with changed false.
func (s *service) update(ctx context.Context, change func(shop) (shop, error)) (sh Shop, changed bool, err error) {
	wrapped := func(cur Shop) (Shop, error) {
		next, err := change(asShop(cur))
		if err != nil {
			return nil, err
		}
		if err := next.check(); err != nil {
			return nil, err
		}
		return next, nil
	}
	if s.id.IsZero() {
		sh, err = s.store.Update(ctx, wrapped)
	} else {
		var applied bool
		if sh, applied, err = s.once.UpdateOnce(ctx, s.id, wrapped); err == nil && !applied {
			return nil, false, errDuplicate
		}
	}
	if errors.Is(err, ErrNoChange) {
		return sh, false, nil
	}
	return sh, err == nil, err
}

func checkBatch(what string, n int) error {
	switch {
	case n == 0:
		return fmt.Errorf("%w: pass at least one of %s", ErrInvalid, what)
	case n > MaxBatch:
		return fmt.Errorf("%w: at most %d %s per call, got %d", ErrTooLarge, MaxBatch, what, n)
	}
	return nil
}

func (s *service) view(sh shop, lang Language, today Date, it item) ItemView {
	v := ItemView{Item: it, Overdue: it.IsOpen() && it.rec.BuyOn.Before(today)}
	if c, ok := sh.category(it.rec.Category); ok {
		name, _ := c.Display(lang, s.fallback)
		v.Category = name.String()
	}
	v.AddedBy, v.BoughtBy = sh.memberName(it.rec.AddedBy), sh.memberName(it.rec.BoughtBy)
	return v
}

func (s *service) views(sh shop, items []item) []ItemView {
	today := s.today()
	out := make([]ItemView, len(items))
	for i, it := range items {
		out[i] = s.view(sh, s.lang, today, it)
	}
	return out
}

func (s *service) categoryView(c category, lang Language) CategoryView {
	name, actual := c.Display(lang, s.fallback)
	names := c.Names(actual)
	return CategoryView{ID: c.id, Language: actual, Name: name, Aliases: slices.Clone(names[min(1, len(names)):])}
}

func (s *service) categoryViews(sh shop, lang Language) []CategoryView {
	out := make([]CategoryView, len(sh.cats))
	for i, c := range sh.cats {
		out[i] = s.categoryView(c, lang)
	}
	return out
}

func (s *service) Add(ctx context.Context, a NewItems) (AddResult, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return AddResult{}, err
	}
	if err := checkBatch("items", len(a.Items)); err != nil {
		return AddResult{}, err
	}
	for _, in := range a.Items {
		if in.Name.IsZero() {
			return AddResult{}, fmt.Errorf("%w: an item without a name", ErrInvalid)
		}
	}
	var res AddResult
	_, changed, err := s.update(ctx, func(next shop) (shop, error) {
		res = AddResult{}
		type entry struct {
			item    item
			outcome Outcome
			before  *item
			unknown CategoryRef
		}
		var entries []entry
		now := stamp(s.clock.Now())
		anyChange := false
		for _, in := range a.Items {
			var cat CategoryID
			var unknown CategoryRef
			if !in.Category.IsZero() {
				id, ok := next.resolve(in.Category)
				if ok {
					cat = id
				} else {
					unknown = in.Category
				}
			}
			if i := next.indexOpen(in.Name, in.Private); i >= 0 {
				old := next.items[i]
				upd := old
				if !in.Quantity.IsZero() {
					upd.rec.Quantity = in.Quantity
				}
				if !cat.IsZero() {
					upd.rec.Category = cat
				}
				if !in.BuyOn.IsZero() {
					upd.rec.BuyOn = in.BuyOn
				}
				e := entry{item: old, outcome: outcomeAlreadyListed, unknown: unknown}
				if upd.rec != old.rec {
					next.items[i] = upd
					e.item, e.outcome, e.before = upd, outcomeUpdated, &old
					anyChange = true
				}
				entries = append(entries, e)
				continue
			}
			next.items = append(next.items, item{rec: ItemRecord{
				Name: in.Name, Quantity: in.Quantity, Category: cat, BuyOn: in.BuyOn, Status: statusOpen, AddedAt: now,
				AddedBy: s.me(), Private: in.Private,
			}})
			entries = append(entries, entry{item: next.items[len(next.items)-1], outcome: outcomeAdded, unknown: unknown})
			anyChange = true
		}
		today := s.today()
		for _, e := range entries {
			ae := AddEntry{Item: s.view(next, s.lang, today, e.item), Outcome: e.outcome, UnknownCategory: e.unknown}
			if e.before != nil {
				ae.Before = s.view(next, s.lang, today, *e.before)
			}
			res.Entries = append(res.Entries, ae)
			if !e.unknown.IsZero() && res.Known == nil {
				res.Known = s.categoryViews(next, s.lang)
			}
		}
		if !anyChange {
			return next, ErrNoChange
		}
		if err := next.checkSize(); err != nil {
			return shop{}, err
		}
		return next, nil
	})
	res.Changed = changed
	return res, err
}

func (s *service) List(ctx context.Context, q ListQuery) (Listing, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return Listing{}, err
	}
	stored, err := s.store.Load(ctx)
	if err != nil {
		return Listing{}, err
	}
	sh := asShop(stored)
	lang := s.language(q.Language)
	today := s.today()
	var only CategoryID
	if !q.Category.IsZero() {
		id, ok := sh.resolve(q.Category)
		if !ok {
			return Listing{}, s.unknownCategory(sh, q.Category)
		}
		only = id
	}
	out := Listing{Language: lang, Today: today}
	// Groups follow the order of the categories; items without one come last.
	order := []CategoryID{}
	for _, c := range sh.cats {
		order = append(order, c.id)
	}
	order = append(order, CategoryID{})
	for _, id := range order {
		if !only.IsZero() && id != only {
			continue
		}
		var items []item
		for _, it := range sh.items {
			if !it.IsOpen() || it.rec.Category != id {
				continue
			}
			if !q.OnOrBefore.IsZero() && it.rec.BuyOn.After(q.OnOrBefore) {
				continue
			}
			items = append(items, it)
		}
		if len(items) == 0 {
			continue
		}
		// The household's manual order; items not stored yet (position 0) last.
		slices.SortStableFunc(items, func(a, b item) int {
			pa, pb := positionKey(a), positionKey(b)
			return cmp.Compare(pa, pb)
		})
		g := Group{Category: id, Name: noCategory(lang)}
		if c, ok := sh.category(id); ok {
			name, _ := c.Display(lang, s.fallback)
			g.Name = name.String()
		}
		for _, it := range items {
			g.Items = append(g.Items, s.view(sh, lang, today, it))
		}
		out.Groups = append(out.Groups, g)
	}
	if q.IncludeBought {
		for _, it := range sh.items {
			if it.IsBought() && (only.IsZero() || it.rec.Category == only) {
				out.Bought = append(out.Bought, s.view(sh, lang, today, it))
			}
		}
	}
	return out, nil
}

// positionKey sorts items by their manual position, the unstored ones last.
func positionKey(it item) int64 {
	if it.rec.Position == 0 {
		return math.MaxInt64
	}
	return it.rec.Position
}

// noCategory is the heading of the items without a category.
func noCategory(l Language) string {
	if l.s == "de" || strings.HasPrefix(l.s, "de-") {
		return "ohne Kategorie"
	}
	return "no category yet"
}

// unknownCategory is the error for a category a caller named that does not
// exist; it lists the known ones.
func (s *service) unknownCategory(sh shop, r CategoryRef) error {
	var known []string
	for _, v := range s.categoryViews(sh, s.lang) {
		known = append(known, fmt.Sprintf("%s (%s)", v.Name, v.ID))
	}
	return fmt.Errorf("%w: unknown category %q; known: %s", ErrInvalid, r, strings.Join(known, ", "))
}

func (s *service) Categories(ctx context.Context, l Language) ([]CategoryView, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := s.store.Load(ctx)
	if err != nil {
		return nil, err
	}
	return s.categoryViews(asShop(stored), s.language(l)), nil
}

func (s *service) SaveCategory(ctx context.Context, in SaveCategory) (SavedCategory, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return SavedCategory{}, err
	}
	var res SavedCategory
	var target CategoryID
	var first Label
	for _, l := range sortedLangs(in.Names) {
		if len(in.Names[l]) > 0 && first.IsZero() {
			first = in.Names[l][0]
		}
	}
	if first.IsZero() {
		return res, fmt.Errorf("%w: pass at least one name", ErrInvalid)
	}
	sh, changed, err := s.update(ctx, func(next shop) (shop, error) {
		res = SavedCategory{}
		if in.Category.IsZero() {
			c, err := newCategory(CategoryID{}, in.Names)
			if err != nil {
				return shop{}, err
			}
			for _, l := range c.Labels() {
				if o, ok := next.owner(l); ok {
					return shop{}, s.collision(l, o)
				}
				res.Added = append(res.Added, l)
			}
			next.cats = append(next.cats, c)
			res.Outcome = outcomeCreated
			return next, nil
		}
		id, ok := next.resolve(in.Category)
		if !ok {
			return shop{}, s.unknownCategory(next, in.Category)
		}
		target = id
		i := slices.IndexFunc(next.cats, func(c category) bool { return c.id == id })
		c := next.cats[i]
		for _, lang := range sortedLangs(in.Names) {
			var add []Label
			for _, l := range in.Names[lang] {
				if l.IsZero() {
					return shop{}, fmt.Errorf("%w: a category name must not be empty", ErrInvalid)
				}
				if o, ok := next.owner(l); ok && o.id != id {
					return shop{}, s.collision(l, o)
				}
				if slices.ContainsFunc(c.Names(lang), func(x Label) bool { return x.key() == l.key() }) ||
					slices.ContainsFunc(add, func(x Label) bool { return x.key() == l.key() }) {
					continue
				}
				add = append(add, l)
			}
			if len(add) > 0 {
				c = c.with(lang, add)
				res.Added = append(res.Added, add...)
			}
		}
		if len(res.Added) == 0 {
			return next, ErrNoChange
		}
		if _, err := newCategory(id, c.names); err != nil {
			return shop{}, err
		}
		next.cats[i] = c
		res.Outcome = outcomeExtended
		return next, nil
	})
	if err != nil {
		return SavedCategory{}, err
	}
	if !changed {
		res.Outcome = outcomeUnchanged
	}
	stored := asShop(sh)
	var c category
	var found bool
	if target.IsZero() {
		c, found = stored.owner(first)
	} else {
		c, found = stored.category(target)
	}
	if !found {
		return SavedCategory{}, errors.New("the category was saved but could not be read back")
	}
	res.Category = s.categoryView(c, s.lang)
	return res, nil
}

func (s *service) collision(l Label, o category) error {
	name, _ := o.Display(s.lang, s.fallback)
	return fmt.Errorf("%w: the name %q already belongs to category %s (%s)", ErrConflict, l, o.id, name)
}

// matchRaw is one name of Check, Update or Remove with the items (indexes in
// the base items of the call) it meant.
type matchRaw struct {
	name    Name
	outcome Outcome
	idx     []int
}

// byName runs apply on the shop and turns what it found into a result. apply
// returns the changed shop, the items its indexes refer to, one matchRaw per
// name, and whether anything changed.
func (s *service) byName(ctx context.Context, names []Name, apply func(shop) (shop, []item, []matchRaw, bool)) (MatchResult, error) {
	if err := checkBatch("names", len(names)); err != nil {
		return MatchResult{}, err
	}
	return s.byNameUnbounded(ctx, names, apply)
}

// byNameUnbounded is byName for a caller that has checked the batch size.
func (s *service) byNameUnbounded(ctx context.Context, names []Name, apply func(shop) (shop, []item, []matchRaw, bool)) (MatchResult, error) {
	for _, n := range names {
		if n.IsZero() {
			return MatchResult{}, fmt.Errorf("%w: an empty name", ErrInvalid)
		}
	}
	var res MatchResult
	_, changed, err := s.update(ctx, func(cur shop) (shop, error) {
		next, base, raws, did := apply(cur)
		res = MatchResult{}
		today := s.today()
		for _, r := range raws {
			e := MatchEntry{Name: r.name, Outcome: r.outcome}
			for _, i := range r.idx {
				e.Items = append(e.Items, s.view(next, s.lang, today, base[i]))
			}
			res.Entries = append(res.Entries, e)
			if r.outcome == outcomeUnknownCategory && res.Known == nil {
				res.Known = s.categoryViews(next, s.lang)
			}
		}
		if !did {
			return next, ErrNoChange
		}
		return next, nil
	})
	res.Changed = changed
	return res, err
}

func (s *service) Check(ctx context.Context, m ByName) (MatchResult, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return MatchResult{}, err
	}
	return s.byName(ctx, m.Names, func(sh shop) (shop, []item, []matchRaw, bool) {
		open := sh.pool(item.IsOpen)
		bought := sh.pool(item.IsBought)
		var raws []matchRaw
		var moved []int
		for _, n := range m.Names {
			hits, cands := sh.match(open, n, m.Exact)
			switch {
			case len(cands) > 0:
				raws = append(raws, matchRaw{n, outcomeAmbiguous, cands})
			case len(hits) > 0:
				fresh := slices.DeleteFunc(slices.Clone(hits), func(h int) bool { return slices.Contains(moved, h) })
				if len(fresh) == 0 {
					raws = append(raws, matchRaw{n, outcomeAlreadyBought, hits})
					continue
				}
				moved = append(moved, fresh...)
				raws = append(raws, matchRaw{n, outcomeChecked, fresh})
			default:
				if bh, _ := sh.match(bought, n, m.Exact); len(bh) > 0 {
					raws = append(raws, matchRaw{n, outcomeAlreadyBought, bh})
				} else {
					raws = append(raws, matchRaw{n, outcomeNotFound, nil})
				}
			}
		}
		now := stamp(s.clock.Now())
		for _, i := range moved {
			sh.items[i].rec.Status = statusBought
			sh.items[i].rec.BoughtAt = now
			sh.items[i].rec.BoughtBy = s.me()
		}
		return sh, sh.items, raws, len(moved) > 0
	})
}

func (s *service) Remove(ctx context.Context, m ByName) (MatchResult, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return MatchResult{}, err
	}
	return s.byName(ctx, m.Names, func(sh shop) (shop, []item, []matchRaw, bool) {
		pool := sh.pool(func(item) bool { return true })
		var raws []matchRaw
		var del []int
		for _, n := range m.Names {
			hits, cands := sh.match(pool, n, m.Exact)
			switch {
			case len(cands) > 0:
				raws = append(raws, matchRaw{n, outcomeAmbiguous, cands})
			case len(hits) > 0:
				del = append(del, hits...)
				raws = append(raws, matchRaw{n, outcomeRemoved, hits})
			default:
				raws = append(raws, matchRaw{n, outcomeNotFound, nil})
			}
		}
		base := slices.Clone(sh.items)
		var kept []item
		for i, it := range base {
			if !slices.Contains(del, i) {
				kept = append(kept, it)
			}
		}
		sh.items = kept
		return sh, base, raws, len(del) > 0
	})
}

func (s *service) Update(ctx context.Context, u ItemChanges) (MatchResult, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return MatchResult{}, err
	}
	if u.Category == nil && u.BuyOn == nil && u.Quantity == nil && u.Bought == nil && u.Private == nil {
		return MatchResult{}, fmt.Errorf("%w: pass at least one of category, buy_on, quantity, private, bought", ErrInvalid)
	}
	reopen := u.Bought != nil && !*u.Bought
	return s.byName(ctx, u.Names, func(sh shop) (shop, []item, []matchRaw, bool) {
		var cat CategoryID
		unknown := false
		if u.Category != nil && !u.Category.IsZero() {
			id, ok := sh.resolve(*u.Category)
			cat, unknown = id, !ok
		}
		from := item.IsOpen
		if reopen {
			from = item.IsBought
		}
		pool := sh.pool(from)
		now := stamp(s.clock.Now())
		var raws []matchRaw
		did := false
		for _, n := range u.Names {
			hits, cands := sh.match(pool, n, u.Exact)
			switch {
			case len(cands) > 0:
				raws = append(raws, matchRaw{n, outcomeAmbiguous, cands})
			case len(hits) == 0:
				if reopen && sh.anyOpen(n) >= 0 {
					raws = append(raws, matchRaw{n, outcomeAlreadyOpen, []int{sh.anyOpen(n)}})
					continue
				}
				raws = append(raws, matchRaw{n, outcomeNotFound, nil})
			case unknown:
				raws = append(raws, matchRaw{n, outcomeUnknownCategory, hits})
			case reopen:
				// A name can be bought more than once; the last one comes back.
				// The same second is a tie: the item stored later wins.
				last := slices.MaxFunc(hits, func(a, b int) int {
					if c := sh.items[a].rec.BoughtAt.Compare(sh.items[b].rec.BoughtAt); c != 0 {
						return c
					}
					return cmp.Compare(sh.items[a].rec.ID.Int64(), sh.items[b].rec.ID.Int64())
				})
				if o := sh.indexOpen(sh.items[last].rec.Name, sh.items[last].rec.Private); o >= 0 {
					raws = append(raws, matchRaw{n, outcomeAlreadyOpen, []int{o}})
					continue
				}
				sh.items[last].rec.Status = statusOpen
				sh.items[last].rec.BoughtAt = time.Time{}
				sh.items[last].rec.BoughtBy = MemberID{}
				s.apply(&sh.items[last].rec, u, cat)
				raws = append(raws, matchRaw{n, outcomeReopened, []int{last}})
				did = true
			default:
				outcome := outcomeUnchanged
				if u.Private != nil && slices.ContainsFunc(hits, func(i int) bool { return sh.items[i].rec.AddedBy != s.me() }) {
					raws = append(raws, matchRaw{n, outcomeNotYours, hits})
					continue
				}
				for _, i := range hits {
					old := sh.items[i].rec
					s.apply(&sh.items[i].rec, u, cat)
					if u.Bought != nil && *u.Bought {
						sh.items[i].rec.Status = statusBought
						sh.items[i].rec.BoughtAt = now
						sh.items[i].rec.BoughtBy = s.me()
					}
					if sh.items[i].rec != old {
						outcome, did = outcomeUpdated, true
					}
				}
				raws = append(raws, matchRaw{n, outcome, hits})
			}
		}
		return sh, sh.items, raws, did
	})
}

// apply sets the fields u asks to change on r.
func (s *service) apply(r *ItemRecord, u ItemChanges, cat CategoryID) {
	if u.Category != nil {
		r.Category = cat
	}
	if u.BuyOn != nil {
		r.BuyOn = *u.BuyOn
	}
	if u.Quantity != nil {
		r.Quantity = *u.Quantity
	}
	if u.Private != nil {
		r.Private = *u.Private
	}
}

func (s *service) Reorder(ctx context.Context, o Order) (MatchResult, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return MatchResult{}, err
	}
	if len(o.Names) > MaxOrderNames {
		return MatchResult{}, fmt.Errorf("%w: at most %d names to order, got %d", ErrTooLarge, MaxOrderNames, len(o.Names))
	}
	// byName bounds the batch at MaxBatch, which is too small for a category,
	// so the bound is checked here and byName is given the names in parts.
	return s.byNameUnbounded(ctx, o.Names, func(sh shop) (shop, []item, []matchRaw, bool) {
		pool := sh.pool(item.IsOpen)
		var raws []matchRaw
		var hit []int
		for _, n := range o.Names {
			hits, cands := sh.match(pool, n, o.Exact)
			switch {
			case len(cands) > 0:
				raws = append(raws, matchRaw{n, outcomeAmbiguous, cands})
			case len(hits) == 0:
				raws = append(raws, matchRaw{n, outcomeNotFound, nil})
			default:
				fresh := slices.DeleteFunc(slices.Clone(hits), func(h int) bool { return slices.Contains(hit, h) })
				hit = append(hit, fresh...)
				raws = append(raws, matchRaw{n, outcomeUnchanged, hits})
			}
		}
		// The items take the places they hold now, in the new order, so every
		// item that is not named, hidden private ones of others included,
		// keeps its place relative to them.
		places := make([]int64, len(hit))
		for k, i := range hit {
			places[k] = sh.items[i].rec.Position
		}
		slices.Sort(places)
		did := false
		for k, i := range hit {
			if sh.items[i].rec.Position != places[k] {
				sh.items[i].rec.Position = places[k]
				did = true
			}
		}
		if did {
			for ri := range raws {
				if raws[ri].outcome == outcomeUnchanged {
					raws[ri].outcome = outcomeOrdered
				}
			}
		}
		return sh, sh.items, raws, did
	})
}

func (s *service) ClearBought(ctx context.Context, q ClearQuery) (Cleared, error) {
	s, err := s.scoped(ctx)
	if err != nil {
		return Cleared{}, err
	}
	var res Cleared
	_, changed, err := s.update(ctx, func(next shop) (shop, error) {
		var only CategoryID
		if !q.Category.IsZero() {
			id, ok := next.resolve(q.Category)
			if !ok {
				return shop{}, s.unknownCategory(next, q.Category)
			}
			only = id
		}
		res = Cleared{}
		now := stamp(s.clock.Now())
		var cleared []item
		var kept []item
		for _, it := range next.items {
			if it.IsBought() && (only.IsZero() || it.rec.Category == only) {
				cleared = append(cleared, it)
				it.rec.Status, it.rec.ArchivedAt = statusArchived, now
				// Archived items leave the shop; the adapter keeps them.
				kept = append(kept, it)
				continue
			}
			kept = append(kept, it)
		}
		res.Items = s.views(next, cleared)
		if len(cleared) == 0 {
			return next, ErrNoChange
		}
		next.items = kept
		return next, nil
	})
	res.Changed = changed
	return res, err
}

func sortedLangs(m map[Language][]Label) []Language {
	langs := make([]Language, 0, len(m))
	for l := range m {
		langs = append(langs, l)
	}
	slices.SortFunc(langs, func(a, b Language) int { return compareStrings(a.s, b.s) })
	return langs
}
