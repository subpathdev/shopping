package shopping

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	// InviteLifetime is how long an invite link works.
	InviteLifetime = 7 * 24 * time.Hour
	// MaxMembers bounds the members of a household.
	MaxMembers = 20
)

func hashOf(s string) InviteHash {
	sum := sha256.Sum256([]byte(s))
	return InviteHash{s: hex.EncodeToString(sum[:])}
}

// Identity is who the identity provider says an account is. Whether the
// account may use the service at all (the access group) is decided before an
// Identity reaches the use cases.
type Identity struct {
	Subject Subject
	// Name is the display name from the provider, shown next to items.
	Name string
}

type identityKey struct{}

// WithIdentity returns a context that carries the signed-in account, which
// may be no member yet (it can still redeem an invite).
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFrom returns the signed-in account of ctx, if there is one.
func IdentityFrom(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// NewMember is what a directory needs to add a member.
type NewMember struct {
	Subject  Subject
	Name     string
	Language Language
	Role     Role
	JoinedAt time.Time
}

// MemberUpdate is a change of a member; nil leaves a field as it is, a zero
// Language goes back to the household's.
type MemberUpdate struct {
	Name     *string
	Language *Language
}

// Directory is the storage of households, members and invites, defined by the
// accounts use cases. Every method that takes a household scopes to it.
type Directory interface {
	// MemberBySubject returns the member and the household of an account, or
	// ErrNoMember.
	MemberBySubject(ctx context.Context, s Subject) (Member, Household, error)
	// ClaimUnowned makes the account the owner of a household that has no
	// member yet (the household the first migration made for the existing
	// list), or returns ErrNoMember if there is none.
	ClaimUnowned(ctx context.Context, m NewMember) (Member, error)
	// Redeem uses an invite in one step: it marks the invite used and adds the
	// member, to the invite's household or to a new one (with the seed
	// categories) for a household invite. It returns ErrInvalid for an invite
	// that is unknown, used or expired at now, and ErrConflict when the
	// household is full.
	Redeem(ctx context.Context, h InviteHash, now time.Time, m NewMember, seed []CategorySeed) (Member, error)
	Members(ctx context.Context, h HouseholdID) ([]Member, error)
	// UpdateMember changes a member of the household; ErrNotFound if it is not one.
	UpdateMember(ctx context.Context, h HouseholdID, id MemberID, u MemberUpdate) (Member, error)
	// RemoveMember removes a member of the household and deletes the private
	// items only that member could see.
	RemoveMember(ctx context.Context, h HouseholdID, id MemberID) error
	// DeleteHousehold deletes the household with its members, invites, items
	// (archived ones too) and categories.
	DeleteHousehold(ctx context.Context, h HouseholdID) error
	SaveInvite(ctx context.Context, i InviteRecord) (Invite, error)
	// Invites returns the invites of the household that are unused and not
	// expired at now.
	Invites(ctx context.Context, h HouseholdID, now time.Time) ([]Invite, error)
	// RevokeInvite deletes an invite of the household.
	RevokeInvite(ctx context.Context, h HouseholdID, id int64) error
}

// CategorySeed is the names of one category of a new household.
type CategorySeed map[Language][]Label

// DefaultCategories are the categories a new household starts with, the same
// as the first migration made for the first one. It returns a fresh copy.
func DefaultCategories() []CategorySeed {
	spec := []map[string][]string{
		{"de": {"Supermarkt", "Aldi", "Rewe", "Lidl"}, "en": {"supermarket", "grocery store"}},
		{"de": {"Drogerie", "dm", "Rossmann"}, "en": {"drugstore"}},
		{"de": {"Möbelhaus", "Ikea"}, "en": {"furniture store", "Ikea"}},
		{"de": {"Baumarkt"}, "en": {"hardware store"}},
		{"de": {"Apotheke"}, "en": {"pharmacy"}},
	}
	var out []CategorySeed
	for _, c := range spec {
		seed := CategorySeed{}
		for tag, names := range c {
			lang := Language{tag}
			for _, n := range names {
				seed[lang] = append(seed[lang], Label{n})
			}
		}
		out = append(out, seed)
	}
	return out
}

// CreatedInvite is a new invite with its code, which is shown once.
type CreatedInvite struct {
	Code   InviteCode
	Invite Invite
}

// ProfileChanges is the input of UpdateProfile.
type ProfileChanges struct {
	Name *string
	// Language is the member's language; a pointer to the zero Language goes
	// back to the household's.
	Language *Language
}

// Accounts is what members and the login can do.
type Accounts interface {
	// Login finds the member of an account, or makes the account the owner of
	// the household that has no owner yet. An account that is neither gets
	// ErrNoMember: it needs an invite link.
	Login(ctx context.Context, id Identity) (Caller, error)
	// Join redeems an invite for an account that is no member yet.
	Join(ctx context.Context, id Identity, code InviteCode) (Caller, error)
	// Resolve returns the caller for a subject, or ErrNoMember. The MCP
	// transport uses it after it has checked the token.
	Resolve(ctx context.Context, s Subject) (Caller, error)

	// The methods below act for the caller in ctx.

	Members(ctx context.Context) ([]Member, error)
	UpdateProfile(ctx context.Context, u ProfileChanges) (Member, error)
	// RemoveMember removes a member; only an owner may, and not the last owner.
	RemoveMember(ctx context.Context, id MemberID) error
	// DeleteHousehold deletes the caller's household for good; only an owner.
	DeleteHousehold(ctx context.Context) error
	// CreateInvite makes an invite link, valid for InviteLifetime. A household
	// invite needs an owner.
	CreateInvite(ctx context.Context, kind InviteKind) (CreatedInvite, error)
	Invites(ctx context.Context) ([]Invite, error)
	RevokeInvite(ctx context.Context, id int64) error
}

type accounts struct {
	dir   Directory
	clock Clock
	rand  io.Reader
}

// NewAccounts returns the accounts use cases on dir. entropy makes the invite
// codes; nil means crypto/rand.
func NewAccounts(dir Directory, clock Clock, entropy io.Reader) Accounts {
	if entropy == nil {
		entropy = rand.Reader
	}
	return &accounts{dir: dir, clock: clock, rand: entropy}
}

func (a *accounts) caller(m Member, h Household) (Caller, error) { return NewCaller(m, h) }

func (a *accounts) newMember(id Identity, role Role) (NewMember, error) {
	if id.Subject.IsZero() {
		return NewMember{}, fmt.Errorf("%w: the account has no subject", ErrInvalid)
	}
	name := id.Name
	if n, err := ParsePersonName(name); err == nil {
		name = n
	} else {
		name = "Member"
	}
	return NewMember{Subject: id.Subject, Name: name, Role: role, JoinedAt: stamp(a.clock.Now())}, nil
}

func (a *accounts) Login(ctx context.Context, id Identity) (Caller, error) {
	if m, h, err := a.dir.MemberBySubject(ctx, id.Subject); err == nil {
		return a.caller(m, h)
	} else if !errors.Is(err, ErrNoMember) {
		return nil, err
	}
	nm, err := a.newMember(id, OwnerRole())
	if err != nil {
		return nil, err
	}
	m, err := a.dir.ClaimUnowned(ctx, nm)
	if err != nil {
		return nil, err
	}
	return a.resolved(ctx, m.Subject())
}

func (a *accounts) resolved(ctx context.Context, s Subject) (Caller, error) {
	m, h, err := a.dir.MemberBySubject(ctx, s)
	if err != nil {
		return nil, err
	}
	return a.caller(m, h)
}

func (a *accounts) Resolve(ctx context.Context, s Subject) (Caller, error) {
	if s.IsZero() {
		return nil, ErrNoMember
	}
	return a.resolved(ctx, s)
}

func (a *accounts) Join(ctx context.Context, id Identity, code InviteCode) (Caller, error) {
	if code.IsZero() {
		return nil, fmt.Errorf("%w: this is not a valid invite link", ErrInvalid)
	}
	if _, _, err := a.dir.MemberBySubject(ctx, id.Subject); err == nil {
		return nil, fmt.Errorf("%w: this account is a member of a household already", ErrConflict)
	} else if !errors.Is(err, ErrNoMember) {
		return nil, err
	}
	nm, err := a.newMember(id, MemberRole())
	if err != nil {
		return nil, err
	}
	// A household invite makes the account an owner; the directory sets that.
	if _, err := a.dir.Redeem(ctx, code.Hash(), a.clock.Now(), nm, DefaultCategories()); err != nil {
		return nil, err
	}
	return a.resolved(ctx, id.Subject)
}

func (a *accounts) Members(ctx context.Context) ([]Member, error) {
	c, err := RequireCaller(ctx)
	if err != nil {
		return nil, err
	}
	return a.dir.Members(ctx, c.Household().ID())
}

func (a *accounts) UpdateProfile(ctx context.Context, u ProfileChanges) (Member, error) {
	c, err := RequireCaller(ctx)
	if err != nil {
		return nil, err
	}
	var mu MemberUpdate
	if u.Name != nil {
		n, err := ParsePersonName(*u.Name)
		if err != nil {
			return nil, err
		}
		mu.Name = &n
	}
	mu.Language = u.Language
	if mu.Name == nil && mu.Language == nil {
		return nil, fmt.Errorf("%w: pass a name or a language", ErrInvalid)
	}
	return a.dir.UpdateMember(ctx, c.Household().ID(), c.Member().ID(), mu)
}

func (a *accounts) owner(ctx context.Context) (Caller, error) {
	c, err := RequireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if !c.Member().IsOwner() {
		return nil, fmt.Errorf("%w: only an owner of the household can do this", ErrForbidden)
	}
	return c, nil
}

func (a *accounts) RemoveMember(ctx context.Context, id MemberID) error {
	c, err := a.owner(ctx)
	if err != nil {
		return err
	}
	members, err := a.dir.Members(ctx, c.Household().ID())
	if err != nil {
		return err
	}
	owners, found := 0, false
	var target Member
	for _, m := range members {
		if m.IsOwner() {
			owners++
		}
		if m.ID() == id {
			found, target = true, m
		}
	}
	switch {
	case !found:
		return fmt.Errorf("%w: no such member", ErrNotFound)
	case target.IsOwner() && owners == 1:
		return fmt.Errorf("%w: the last owner cannot be removed; delete the household instead", ErrConflict)
	}
	return a.dir.RemoveMember(ctx, c.Household().ID(), id)
}

func (a *accounts) DeleteHousehold(ctx context.Context) error {
	c, err := a.owner(ctx)
	if err != nil {
		return err
	}
	return a.dir.DeleteHousehold(ctx, c.Household().ID())
}

func (a *accounts) CreateInvite(ctx context.Context, kind InviteKind) (CreatedInvite, error) {
	var c Caller
	var err error
	switch kind {
	case NewHouseholdInvite():
		c, err = a.owner(ctx)
	case JoinInvite():
		c, err = RequireCaller(ctx)
	default:
		return CreatedInvite{}, fmt.Errorf("%w: unknown invite kind", ErrInvalid)
	}
	if err != nil {
		return CreatedInvite{}, err
	}
	raw := make([]byte, 32)
	if _, err := io.ReadFull(a.rand, raw); err != nil {
		return CreatedInvite{}, fmt.Errorf("make an invite code: %w", err)
	}
	code, err := ParseInviteCode(base64.RawURLEncoding.EncodeToString(raw))
	if err != nil {
		return CreatedInvite{}, err
	}
	now := stamp(a.clock.Now())
	inv, err := a.dir.SaveInvite(ctx, InviteRecord{
		Hash: code.Hash(), Household: c.Household().ID(), Kind: kind, CreatedBy: c.Member().ID(),
		CreatedAt: now, ExpiresAt: now.Add(InviteLifetime),
	})
	if err != nil {
		return CreatedInvite{}, err
	}
	return CreatedInvite{Code: code, Invite: inv}, nil
}

func (a *accounts) Invites(ctx context.Context) ([]Invite, error) {
	c, err := RequireCaller(ctx)
	if err != nil {
		return nil, err
	}
	return a.dir.Invites(ctx, c.Household().ID(), a.clock.Now())
}

func (a *accounts) RevokeInvite(ctx context.Context, id int64) error {
	c, err := RequireCaller(ctx)
	if err != nil {
		return err
	}
	return a.dir.RevokeInvite(ctx, c.Household().ID(), id)
}
