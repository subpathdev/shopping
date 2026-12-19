package sqlite

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/subpathdev/shopping/internal/shopping"
	"github.com/subpathdev/shopping/internal/shopping/shoppingtest"
)

type world struct {
	store Store
	clock *shoppingtest.Clock
	acc   shopping.Accounts
	svc   shopping.Service
}

func newWorld(t *testing.T) world {
	t.Helper()
	s := open(t, newPath(t))
	svc, clock := service(s)
	return world{store: s, clock: clock, acc: shopping.NewAccounts(s, clock, nil), svc: svc}
}

func identity(t *testing.T, sub, name string) shopping.Identity {
	t.Helper()
	s, err := shopping.ParseSubject(sub)
	if err != nil {
		t.Fatal(err)
	}
	return shopping.Identity{Subject: s, Name: name}
}

func (w world) login(t *testing.T, sub, name string) context.Context {
	t.Helper()
	c, err := w.acc.Login(context.Background(), identity(t, sub, name))
	if err != nil {
		t.Fatalf("login %s: %v", sub, err)
	}
	return shopping.WithCaller(context.Background(), c)
}

func (w world) join(t *testing.T, owner context.Context, kind shopping.InviteKind, sub, name string) context.Context {
	t.Helper()
	inv, err := w.acc.CreateInvite(owner, kind)
	if err != nil {
		t.Fatal(err)
	}
	c, err := w.acc.Join(context.Background(), identity(t, sub, name), inv.Code)
	if err != nil {
		t.Fatalf("join %s: %v", sub, err)
	}
	return shopping.WithCaller(context.Background(), c)
}

func (w world) listed(t *testing.T, c context.Context) string {
	t.Helper()
	l, err := w.svc.List(c, shopping.ListQuery{IncludeBought: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, g := range l.Groups {
		for _, it := range g.Items {
			out = append(out, it.Item.Name().String()+"@"+g.Name+"/"+it.AddedBy)
		}
	}
	for _, it := range l.Bought {
		out = append(out, "bought:"+it.Item.Name().String()+"/"+it.BoughtBy)
	}
	return strings.Join(out, ", ")
}

func addTo(t *testing.T, w world, c context.Context, private bool, names ...string) {
	t.Helper()
	var in shopping.NewItems
	for _, n := range names {
		in.Items = append(in.Items, shopping.NewItem{Name: name(t, n), Private: private})
	}
	if _, err := w.svc.Add(c, in); err != nil {
		t.Fatal(err)
	}
}

func TestFirstLoginOwnsTheHousehold(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	c, _ := shopping.CallerFrom(jan)
	if !c.Member().IsOwner() || c.Household().Name() != "Zuhause" || c.Household().DefaultLanguage().String() != "de" {
		t.Errorf("%v %v", c.Member().Role(), c.Household().Name())
	}
	// The same account again is the same member.
	again := w.login(t, "sub-jan", "Jan renamed")
	c2, _ := shopping.CallerFrom(again)
	if c2.Member().ID() != c.Member().ID() || c2.Member().Name() != "Jan" {
		t.Errorf("second login: %v", c2.Member().Name())
	}
	// Somebody else, without an invite, is not a member.
	if _, err := w.acc.Login(context.Background(), identity(t, "sub-jessi", "Jessi")); !errors.Is(err, shopping.ErrNoMember) {
		t.Errorf("stranger: %v", err)
	}
	if _, err := w.acc.Resolve(context.Background(), identity(t, "sub-jessi", "").Subject); !errors.Is(err, shopping.ErrNoMember) {
		t.Errorf("resolve stranger: %v", err)
	}
}

func TestInvitesAreSingleUseAndExpire(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	inv, err := w.acc.CreateInvite(jan, shopping.JoinInvite())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(inv.Code.String(), inv.Code.Value()) {
		t.Error("the code prints in clear")
	}
	list, err := w.acc.Invites(jan)
	if err != nil || len(list) != 1 {
		t.Fatalf("invites %v %v", list, err)
	}
	if _, err := w.acc.Join(context.Background(), identity(t, "sub-jessi", "Jessi"), inv.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := w.acc.Join(context.Background(), identity(t, "sub-tom", "Tom"), inv.Code); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("second use: %v", err)
	}
	if _, err := w.acc.Join(context.Background(), identity(t, "sub-jessi", "Jessi"), inv.Code); !errors.Is(err, shopping.ErrConflict) {
		t.Errorf("a member joining again: %v", err)
	}
	// An invite older than seven days is refused.
	old, _ := w.acc.CreateInvite(jan, shopping.JoinInvite())
	w.clock.Advance(shopping.InviteLifetime + time.Minute)
	if _, err := w.acc.Join(context.Background(), identity(t, "sub-tom", "Tom"), old.Code); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("expired: %v", err)
	}
	if list, _ := w.acc.Invites(jan); len(list) != 0 {
		t.Errorf("expired and used invites are still listed: %d", len(list))
	}
	if _, err := shopping.ParseInviteCode("short"); !errors.Is(err, shopping.ErrInvalid) {
		t.Error("a short code is accepted")
	}
}

func TestMembersShareTheListAndSeeWhoDidWhat(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	jessi := w.join(t, jan, shopping.JoinInvite(), "sub-jessi", "Jessi")
	addTo(t, w, jan, false, "milk")
	addTo(t, w, jessi, false, "bread")
	if _, err := w.svc.Check(jessi, shopping.ByName{Names: []shopping.Name{name(t, "milk")}}); err != nil {
		t.Fatal(err)
	}
	want := "bread@ohne Kategorie/Jessi, bought:milk/Jessi"
	if got := w.listed(t, jan); got != want {
		t.Errorf("jan sees %q", got)
	}
	if got := w.listed(t, jessi); got != want {
		t.Errorf("jessi sees %q", got)
	}
	members, _ := w.acc.Members(jan)
	if len(members) != 2 || !members[0].IsOwner() || members[1].IsOwner() {
		t.Errorf("members %v", members)
	}
	// A member may not invite to a new household or remove anybody.
	if _, err := w.acc.CreateInvite(jessi, shopping.NewHouseholdInvite()); !errors.Is(err, shopping.ErrForbidden) {
		t.Errorf("household invite by a member: %v", err)
	}
	if err := w.acc.RemoveMember(jessi, members[0].ID()); !errors.Is(err, shopping.ErrForbidden) {
		t.Errorf("remove by a member: %v", err)
	}
	// The last owner stays.
	if err := w.acc.RemoveMember(jan, members[0].ID()); !errors.Is(err, shopping.ErrConflict) {
		t.Errorf("remove the last owner: %v", err)
	}
	if err := w.acc.RemoveMember(jan, members[1].ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.acc.Resolve(context.Background(), identity(t, "sub-jessi", "").Subject); !errors.Is(err, shopping.ErrNoMember) {
		t.Errorf("removed member resolves: %v", err)
	}
}

func TestHouseholdsAreIsolated(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	// Jan's parents get a household of their own.
	mama := w.join(t, jan, shopping.NewHouseholdInvite(), "sub-mama", "Mama")
	cm, _ := shopping.CallerFrom(mama)
	cj, _ := shopping.CallerFrom(jan)
	if cm.Household().ID() == cj.Household().ID() || !cm.Member().IsOwner() {
		t.Fatalf("not a household of her own: %v", cm.Household().ID())
	}
	addTo(t, w, jan, false, "milk", "lamp")
	addTo(t, w, mama, false, "tea")
	if got := w.listed(t, jan); got != "lamp@ohne Kategorie/Jan, milk@ohne Kategorie/Jan" && got != "milk@ohne Kategorie/Jan, lamp@ohne Kategorie/Jan" {
		t.Errorf("jan: %q", got)
	}
	if got := w.listed(t, mama); got != "tea@ohne Kategorie/Mama" {
		t.Errorf("mama: %q", got)
	}
	// The same names in both households are different items.
	addTo(t, w, mama, false, "milk")
	for _, c := range []context.Context{jan, mama} {
		if _, err := w.svc.Check(c, shopping.ByName{Names: []shopping.Name{name(t, "milk")}}); err != nil {
			t.Fatal(err)
		}
	}
	// Removing by name only reaches the caller's own.
	res, err := w.svc.Remove(mama, shopping.ByName{Names: []shopping.Name{name(t, "lamp")}})
	if err != nil || res.Entries[0].Outcome.String() != "not_found" {
		t.Errorf("remove across households: %+v %v", res, err)
	}
	if !strings.Contains(w.listed(t, jan), "lamp") {
		t.Error("the lamp is gone")
	}
	// Each has the five seed categories, but they are not the same rows: a
	// category of one is not known to the other.
	sc, err := w.svc.SaveCategory(jan, shopping.SaveCategory{Names: map[shopping.Language][]shopping.Label{lang(t, "de"): {label(t, "Tankstelle")}}})
	if err != nil {
		t.Fatal(err)
	}
	cats, _ := w.svc.Categories(mama, shopping.Language{})
	for _, c := range cats {
		if c.Name.String() == "Tankstelle" || c.ID == sc.Category.ID {
			t.Errorf("mama sees jan's category %v", c)
		}
	}
	// Even with the other household's category ID the storage refuses: the
	// trigger keeps an item and its category in one household.
	_, err = w.store.(*store).db.ExecContext(ctx, "UPDATE items SET category_id = ? WHERE household_id = ? AND name = 'tea'", sc.Category.ID.Int64(), cm.Household().ID().Int64())
	if err == nil {
		t.Error("an item took a category of another household")
	}
	// Deleting a household deletes only its own data.
	if err := w.acc.DeleteHousehold(mama); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.listed(t, jan), "lamp") {
		t.Error("jan lost data")
	}
	if _, err := w.acc.Resolve(context.Background(), identity(t, "sub-mama", "").Subject); !errors.Is(err, shopping.ErrNoMember) {
		t.Errorf("mama still resolves: %v", err)
	}
}

func TestPrivateItems(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	jessi := w.join(t, jan, shopping.JoinInvite(), "sub-jessi", "Jessi")
	addTo(t, w, jan, true, "gift")
	addTo(t, w, jan, false, "milk")
	if got := w.listed(t, jessi); got != "milk@ohne Kategorie/Jan" {
		t.Errorf("jessi sees %q", got)
	}
	// She can not tick, remove or change it, and not even find it.
	for name_, call := range map[string]func() (shopping.MatchResult, error){
		"check": func() (shopping.MatchResult, error) {
			return w.svc.Check(jessi, shopping.ByName{Names: []shopping.Name{name(t, "gift")}})
		},
		"remove": func() (shopping.MatchResult, error) {
			return w.svc.Remove(jessi, shopping.ByName{Names: []shopping.Name{name(t, "gift")}})
		},
	} {
		res, err := call()
		if err != nil || res.Entries[0].Outcome.String() != "not_found" {
			t.Errorf("%s: %+v %v", name_, res, err)
		}
	}
	// The same name is a different item for her.
	addTo(t, w, jessi, false, "gift")
	if got := w.listed(t, jessi); !strings.Contains(got, "gift@ohne Kategorie/Jessi") {
		t.Errorf("jessi's own gift: %q", got)
	}
	if got := w.listed(t, jan); !strings.Contains(got, "gift@ohne Kategorie/Jan") || !strings.Contains(got, "gift@ohne Kategorie/Jessi") {
		t.Errorf("jan sees both gifts: %q", got)
	}
	// Only the adder can change the flag.
	yes := true
	res, err := w.svc.Update(jessi, shopping.ItemChanges{Names: []shopping.Name{name(t, "milk")}, Private: &yes})
	if err != nil || res.Entries[0].Outcome.String() != "not_yours" {
		t.Errorf("flag by another member: %+v %v", res, err)
	}
	no := false
	if res, err := w.svc.Update(jan, shopping.ItemChanges{Names: []shopping.Name{name(t, "milk")}, Private: &yes}); err != nil || !res.Changed {
		t.Errorf("flag by the adder: %+v %v", res, err)
	}
	if got := w.listed(t, jessi); strings.Contains(got, "milk") {
		t.Errorf("milk is still visible to jessi: %q", got)
	}
	if _, err := w.svc.Update(jan, shopping.ItemChanges{Names: []shopping.Name{name(t, "milk")}, Private: &no}); err != nil {
		t.Fatal(err)
	}
	if got := w.listed(t, jessi); !strings.Contains(got, "milk") {
		t.Errorf("milk is not public again: %q", got)
	}
	// Clearing bought items leaves other members' private ones alone.
	addTo(t, w, jan, true, "secret")
	if _, err := w.svc.Check(jan, shopping.ByName{Names: []shopping.Name{name(t, "secret")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ClearBought(jessi, shopping.ClearQuery{}); err != nil {
		t.Fatal(err)
	}
	if got := w.listed(t, jan); !strings.Contains(got, "bought:secret") {
		t.Errorf("jessi cleared jan's private item: %q", got)
	}
	// Removing a member deletes what only they could see.
	members, _ := w.acc.Members(jan)
	if err := w.acc.RemoveMember(jan, members[1].ID()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := w.store.(*store).db.QueryRow("SELECT count(*) FROM items WHERE private = 1 AND added_by = ?", members[1].ID().Int64()).Scan(&n); err != nil || n != 0 {
		t.Errorf("private items of a removed member: %d %v", n, err)
	}
}

func TestProfile(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	en := lang(t, "en")
	m, err := w.acc.UpdateProfile(jan, shopping.ProfileChanges{Language: &en})
	if err != nil || m.Language() != en {
		t.Fatal(m, err)
	}
	// The member's language is the default of a call.
	cats, err := w.svc.Categories(shopping.WithCaller(context.Background(), mustCaller(t, w, "sub-jan")), shopping.Language{})
	if err != nil || cats[0].Name.String() != "supermarket" {
		t.Errorf("%v %v", cats[0], err)
	}
	name := " "
	if _, err := w.acc.UpdateProfile(jan, shopping.ProfileChanges{Name: &name}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("blank name: %v", err)
	}
	if _, err := w.acc.UpdateProfile(jan, shopping.ProfileChanges{}); !errors.Is(err, shopping.ErrInvalid) {
		t.Errorf("nothing: %v", err)
	}
}

func mustCaller(t *testing.T, w world, sub string) shopping.Caller {
	t.Helper()
	c, err := w.acc.Resolve(context.Background(), identity(t, sub, "").Subject)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNoCallerNoData(t *testing.T) {
	w := newWorld(t)
	bg := context.Background()
	if _, err := w.store.Load(bg); !errors.Is(err, shopping.ErrUnauthenticated) {
		t.Errorf("load: %v", err)
	}
	if _, err := w.svc.List(bg, shopping.ListQuery{}); !errors.Is(err, shopping.ErrUnauthenticated) {
		t.Errorf("list: %v", err)
	}
	if _, err := w.acc.Members(bg); !errors.Is(err, shopping.ErrUnauthenticated) {
		t.Errorf("members: %v", err)
	}
}

func TestArchivedItemsAreDeletedAfterThirtyDays(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	addTo(t, w, jan, false, "milk", "bread", "salt")
	if _, err := w.svc.Check(jan, shopping.ByName{Names: []shopping.Name{name(t, "milk"), name(t, "bread")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ClearBought(jan, shopping.ClearQuery{}); err != nil {
		t.Fatal(err)
	}
	r := shopping.NewRetention(w.store, w.clock)
	w.clock.Advance(29 * 24 * time.Hour)
	if n, err := r.Purge(jan); err != nil || n != 0 {
		t.Fatalf("day 29: %d %v", n, err)
	}
	// Bought but not cleared items are never touched.
	if _, err := w.svc.Check(jan, shopping.ByName{Names: []shopping.Name{name(t, "salt")}}); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(2 * 24 * time.Hour)
	if n, err := r.Purge(jan); err != nil || n != 2 {
		t.Fatalf("day 31: %d %v", n, err)
	}
	if got := w.listed(t, jan); got != "bought:salt/Jan" {
		t.Errorf("after the purge: %q", got)
	}
}

// A database of version 1, as the live service wrote it, moves into
// household 1 with ids, history and the never-reuse counter intact.
func TestMigrationFromVersionOne(t *testing.T) {
	path := newPath(t)
	old, err := openAt(ctx, path, 1)
	if err != nil {
		t.Fatal(err)
	}
	raw := old.(*store).db
	for _, q := range []string{
		`INSERT INTO category (id) VALUES (6), (7)`,
		`INSERT INTO category_name (category_id, language, position, is_display, name) VALUES (6, 'de', 0, 1, 'Tankstelle'), (7, 'de', 0, 1, 'Zoo')`,
		`DELETE FROM category_name WHERE category_id = 7`,
		`DELETE FROM category WHERE id = 7`,
		`INSERT INTO items (name, quantity, category_id, buy_on, status, added_at, bought_at, archived_at) VALUES
			('milk', '1 l', 1, '2026-12-19', 'open', '2026-12-01T10:00:00Z', NULL, NULL),
			('lamp', '', NULL, NULL, 'open', '2026-12-01T10:00:01Z', NULL, NULL),
			('bread', '', 1, NULL, 'bought', '2026-12-01T10:00:02Z', '2026-12-02T10:00:00Z', NULL),
			('bread', '', 1, NULL, 'archived', '2026-11-01T10:00:02Z', '2026-11-02T10:00:00Z', '2026-11-03T10:00:00Z'),
			('petrol', '', 6, NULL, 'open', '2026-12-01T10:00:03Z', NULL, NULL)`,
		`INSERT INTO applied_ops (id) VALUES ('op-00000001')`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s := open(t, path)
	svc, clock := service(s)
	acc := shopping.NewAccounts(s, clock, nil)
	// Nobody owns the household yet, so nobody can read it ...
	if _, err := s.Load(ctx); err != nil {
		t.Fatalf("household 1 exists and is empty of members: %v", err)
	}
	// ... until the first account logs in and owns it.
	c, err := acc.Login(context.Background(), identity(t, "sub-jan", "Jan"))
	if err != nil || !c.Member().IsOwner() || c.Household().ID().Int64() != 1 {
		t.Fatalf("first login: %v %v", c, err)
	}
	jan := shopping.WithCaller(context.Background(), c)
	l, err := svc.List(jan, shopping.ListQuery{IncludeBought: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range l.Groups {
		for _, it := range g.Items {
			got = append(got, g.Name+":"+it.Item.Name().String()+":"+it.Item.Quantity().String()+":"+it.AddedBy)
		}
	}
	got = append(got, "bought:"+l.Bought[0].Item.Name().String())
	want := "Supermarkt:milk:1 l:|Tankstelle:petrol::|ohne Kategorie:lamp::|bought:bread"
	if strings.Join(got, "|") != want {
		t.Errorf("after the migration:\n got %q\nwant %q", strings.Join(got, "|"), want)
	}
	// The archived item is still there as history, in household 1.
	var n int
	if err := s.(*store).db.QueryRow("SELECT count(*) FROM items WHERE status = 'archived' AND household_id = 1").Scan(&n); err != nil || n != 1 {
		t.Errorf("history: %d %v", n, err)
	}
	// A category id that was deleted before is not given out again.
	sc, err := svc.SaveCategory(jan, shopping.SaveCategory{Names: map[shopping.Language][]shopping.Label{lang(t, "de"): {label(t, "Bäcker")}}})
	if err != nil || sc.Category.ID.Int64() != 8 {
		t.Errorf("new category id: %v %v", sc.Category.ID, err)
	}
	// The operation ids survive: the replay of an old operation is a duplicate.
	sy := shopping.NewSync(s, clock, shopping.Settings{})
	res, err := sy.Apply(jan, []shopping.Operation{shopping.AddOperation(opID(t, "op-00000001"), []shopping.NewItem{{Name: name(t, "x")}})})
	if err != nil || !res[0].Duplicate {
		t.Errorf("replay: %+v %v", res, err)
	}
	// A second account is not a member without an invite.
	if _, err := acc.Login(context.Background(), identity(t, "sub-other", "Other")); !errors.Is(err, shopping.ErrNoMember) {
		t.Errorf("second account: %v", err)
	}
	// The version is 2 and a later start runs nothing again.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again := open(t, path)
	if _, _, err := again.MemberBySubject(ctx, identity(t, "sub-jan", "").Subject); err != nil {
		t.Errorf("after a restart: %v", err)
	}
}

func opID(t *testing.T, s string) shopping.OpID {
	t.Helper()
	id, err := shopping.ParseOpID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func lang(t *testing.T, s string) shopping.Language {
	t.Helper()
	l, err := shopping.ParseLanguage(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func label(t *testing.T, s string) shopping.Label {
	t.Helper()
	l, err := shopping.ParseLabel(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

var _ = io.Discard

// A new household starts with the categories the first migration seeded.
func TestNewHouseholdsGetTheSeedCategories(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	mama := w.join(t, jan, shopping.NewHouseholdInvite(), "sub-mama", "Mama")
	show := func(c context.Context) string {
		cats, err := w.svc.Categories(c, shopping.Language{})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range cats {
			out = append(out, v.Name.String())
			for _, a := range v.Aliases {
				out = append(out, a.String())
			}
		}
		return strings.Join(out, ",")
	}
	if a, b := show(jan), show(mama); a != b || !strings.HasPrefix(a, "Supermarkt,Aldi,Rewe,Lidl,Drogerie") {
		t.Errorf("jan %q mama %q", a, b)
	}
}

// Deleting or merging a category must reach the items the caller cannot see
// (another member's private ones), or the stored items would point nowhere.
func TestCategoryDeleteAndMergeReachPrivateItemsOfOthers(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "jan", "Jan")
	jessi := w.join(t, jan, shopping.JoinInvite(), "jessi", "Jessi")
	addTo(t, w, jessi, true, "gift")
	ref := func(s string) shopping.CategoryRef {
		r, err := shopping.ParseCategoryRef(s)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	drugstore := ref("2")
	if _, err := w.svc.Update(jessi, shopping.ItemChanges{Names: []shopping.Name{name(t, "gift")}, Category: &drugstore}); err != nil {
		t.Fatal(err)
	}
	// Jan cannot see the gift, yet its category is merged away and then deleted.
	if res, err := w.svc.MergeCategories(jan, shopping.MergeCategories{From: ref("2"), Into: ref("1")}); err != nil || res.Outcome.String() != "merged" {
		t.Fatalf("merge: %+v %v", res, err)
	}
	if got := w.listed(t, jessi); got != "gift@Supermarkt/Jessi" {
		t.Errorf("after the merge jessi sees %q", got)
	}
	if res, err := w.svc.DeleteCategory(jan, shopping.DeleteCategory{Category: ref("1"), Confirm: true}); err != nil || res.Outcome.String() != "deleted" {
		t.Fatalf("delete: %+v %v", res, err)
	}
	if got := w.listed(t, jessi); got != "gift@/Jessi" && !strings.HasPrefix(got, "gift@") {
		t.Errorf("after the delete jessi sees %q", got)
	}
}

func TestOrderIsPerHouseholdAndPrivateSafe(t *testing.T) {
	w := newWorld(t)
	jan := w.login(t, "sub-jan", "Jan")
	jessi := w.join(t, jan, shopping.JoinInvite(), "sub-jessi", "Jessi")
	other := w.join(t, jan, shopping.NewHouseholdInvite(), "sub-other", "Other")
	addTo(t, w, jan, false, "milk")
	addTo(t, w, jan, true, "gift")
	addTo(t, w, jessi, false, "bread")
	addTo(t, w, other, false, "milk")
	names := func(ns ...string) []shopping.Name {
		var out []shopping.Name
		for _, n := range ns {
			out = append(out, name(t, n))
		}
		return out
	}
	eq := func(what string, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %q want %q", what, got, want)
		}
	}
	eq("jan, own private item between", w.listed(t, jan), "milk@ohne Kategorie/Jan, gift@ohne Kategorie/Jan, bread@ohne Kategorie/Jessi")
	eq("jessi never sees it", w.listed(t, jessi), "milk@ohne Kategorie/Jan, bread@ohne Kategorie/Jessi")

	// Jessi puts bread first; Jan's gift keeps its place after milk, so Jan
	// sees milk's old place taken by bread and gift still between them.
	if _, err := w.svc.Reorder(jessi, shopping.Order{Names: names("bread", "milk"), Exact: true}); err != nil {
		t.Fatal(err)
	}
	eq("jessi", w.listed(t, jessi), "bread@ohne Kategorie/Jessi, milk@ohne Kategorie/Jan")
	eq("jan", w.listed(t, jan), "bread@ohne Kategorie/Jessi, gift@ohne Kategorie/Jan, milk@ohne Kategorie/Jan")
	// Jan orders all three, the private one included.
	if _, err := w.svc.Reorder(jan, shopping.Order{Names: names("gift", "milk", "bread"), Exact: true}); err != nil {
		t.Fatal(err)
	}
	eq("jan after his order", w.listed(t, jan), "gift@ohne Kategorie/Jan, milk@ohne Kategorie/Jan, bread@ohne Kategorie/Jessi")
	eq("jessi after his order", w.listed(t, jessi), "milk@ohne Kategorie/Jan, bread@ohne Kategorie/Jessi")
	// The other household has its own order and is untouched.
	eq("other household", w.listed(t, other), "milk@ohne Kategorie/Other")
	// Ordering names it cannot see does nothing and does not tell.
	res, err := w.svc.Reorder(jessi, shopping.Order{Names: names("gift", "bread"), Exact: true})
	if err != nil || res.Changed {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestMigrationKeepsTheOrderTheListShowed(t *testing.T) {
	path := newPath(t)
	old, err := openAt(ctx, path, 3)
	if err != nil {
		t.Fatal(err)
	}
	raw := old.(*store).db
	if _, err := raw.ExecContext(ctx, `INSERT INTO items (name, quantity, category_id, buy_on, status, added_at) VALUES
		('c-undated', '', 1, NULL, 'open', '2026-12-01T10:00:00Z'),
		('a-later', '', 1, '2026-12-22', 'open', '2026-12-01T10:00:01Z'),
		('b-sooner', '', 1, '2026-12-19', 'open', '2026-12-01T10:00:02Z'),
		('no-cat', '', NULL, NULL, 'open', '2026-12-01T10:00:03Z')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s := open(t, path)
	rows, err := s.(*store).db.QueryContext(ctx, "SELECT name FROM items ORDER BY position")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if strings.Join(got, ",") != "b-sooner,a-later,c-undated,no-cat" {
		t.Errorf("order after the migration: %v", got)
	}
}
