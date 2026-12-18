package shopping

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// HouseholdID identifies a household: the owner of items and categories.
type HouseholdID struct{ n int64 }

// ParseHouseholdID checks the ID of a stored household (1 or more).
func ParseHouseholdID(n int64) (HouseholdID, error) {
	if n < 1 {
		return HouseholdID{}, fmt.Errorf("%w: household id %d must be 1 or more", ErrInvalid, n)
	}
	return HouseholdID{n: n}, nil
}

// Int64 returns the number, for storage.
func (h HouseholdID) Int64() int64 { return h.n }

// IsZero reports whether h is no household.
func (h HouseholdID) IsZero() bool { return h.n == 0 }

func (h HouseholdID) String() string {
	if h.IsZero() {
		return ""
	}
	return fmt.Sprint(h.n)
}

// MemberID identifies a member of a household.
type MemberID struct{ n int64 }

// ParseMemberID checks the ID of a stored member (1 or more).
func ParseMemberID(n int64) (MemberID, error) {
	if n < 1 {
		return MemberID{}, fmt.Errorf("%w: member id %d must be 1 or more", ErrInvalid, n)
	}
	return MemberID{n: n}, nil
}

// Int64 returns the number, for storage.
func (m MemberID) Int64() int64 { return m.n }

// IsZero reports whether m is no member.
func (m MemberID) IsZero() bool { return m.n == 0 }

func (m MemberID) String() string {
	if m.IsZero() {
		return ""
	}
	return fmt.Sprint(m.n)
}

const maxSubjectRunes = 255

// Subject is the stable ID of an account at the identity provider (the `sub`
// claim). The service stores no password; the subject is the key of a member.
type Subject struct{ s string }

// ParseSubject checks a subject: not empty, one line.
func ParseSubject(s string) (Subject, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Subject{}, fmt.Errorf("%w: the account has no subject", ErrInvalid)
	}
	if err := oneLine("subject", s, maxSubjectRunes); err != nil {
		return Subject{}, err
	}
	return Subject{s: s}, nil
}

func (s Subject) String() string { return s.s }

// IsZero reports whether s is no subject.
func (s Subject) IsZero() bool { return s.s == "" }

// Role is what a member may do: an owner may also invite to a new household,
// remove members and delete the household; a member may do all else.
type Role struct{ s string }

var (
	roleOwner  = Role{"owner"}
	roleMember = Role{"member"}
)

// OwnerRole is the role that manages the household.
func OwnerRole() Role { return roleOwner }

// MemberRole is the role of everybody else.
func MemberRole() Role { return roleMember }

// ParseRole reads a stored role: owner or member.
func ParseRole(s string) (Role, error) {
	for _, r := range []Role{roleOwner, roleMember} {
		if r.s == s {
			return r, nil
		}
	}
	return Role{}, fmt.Errorf("%w: unknown role %q", ErrInvalid, s)
}

func (r Role) String() string { return r.s }

// IsZero reports whether r is no role.
func (r Role) IsZero() bool { return r.s == "" }

const maxPersonNameRunes = 60

// ParsePersonName cleans and checks the display name of a member: one line,
// not empty.
func ParsePersonName(s string) (string, error) {
	s = squash(strings.TrimSpace(s))
	if s == "" {
		return "", fmt.Errorf("%w: a name must not be empty", ErrInvalid)
	}
	if err := oneLine("name", s, maxPersonNameRunes); err != nil {
		return "", err
	}
	return s, nil
}

// MemberRecord is the stored form of a member, which adapters pass to
// RestoreMember.
type MemberRecord struct {
	ID        MemberID
	Household HouseholdID
	Subject   Subject
	Name      string
	Language  Language // zero: the household's
	Role      Role
	JoinedAt  time.Time
}

// Member is an account that belongs to a household. It is immutable.
type Member interface {
	ID() MemberID
	Household() HouseholdID
	Subject() Subject
	// Name is the display name shown next to the items the member added.
	Name() string
	// Language is the member's own language; zero means the household's.
	Language() Language
	Role() Role
	IsOwner() bool
	JoinedAt() time.Time
}

type member struct{ rec MemberRecord }

// RestoreMember is for adapters that read a stored member.
func RestoreMember(r MemberRecord) (Member, error) {
	switch {
	case r.ID.IsZero(), r.Household.IsZero(), r.Subject.IsZero():
		return nil, fmt.Errorf("%w: a stored member needs an id, a household and a subject", ErrInvalid)
	case r.Name == "":
		return nil, fmt.Errorf("%w: member %s has no name", ErrInvalid, r.ID)
	case r.Role.IsZero():
		return nil, fmt.Errorf("%w: member %s has no role", ErrInvalid, r.ID)
	}
	return member{rec: r}, nil
}

func (m member) ID() MemberID           { return m.rec.ID }
func (m member) Household() HouseholdID { return m.rec.Household }
func (m member) Subject() Subject       { return m.rec.Subject }
func (m member) Name() string           { return m.rec.Name }
func (m member) Language() Language     { return m.rec.Language }
func (m member) Role() Role             { return m.rec.Role }
func (m member) IsOwner() bool          { return m.rec.Role == roleOwner }
func (m member) JoinedAt() time.Time    { return m.rec.JoinedAt }

// HouseholdRecord is the stored form of a household.
type HouseholdRecord struct {
	ID              HouseholdID
	Name            string
	DefaultLanguage Language
	CreatedAt       time.Time
}

// Household is a group of members who share one list and its categories.
type Household interface {
	ID() HouseholdID
	Name() string
	// DefaultLanguage is the language of category names for members who set
	// none.
	DefaultLanguage() Language
	CreatedAt() time.Time
}

type household struct{ rec HouseholdRecord }

// RestoreHousehold is for adapters that read a stored household.
func RestoreHousehold(r HouseholdRecord) (Household, error) {
	if r.ID.IsZero() || r.Name == "" || r.DefaultLanguage.IsZero() {
		return nil, fmt.Errorf("%w: a stored household needs an id, a name and a default language", ErrInvalid)
	}
	return household{rec: r}, nil
}

func (h household) ID() HouseholdID           { return h.rec.ID }
func (h household) Name() string              { return h.rec.Name }
func (h household) DefaultLanguage() Language { return h.rec.DefaultLanguage }
func (h household) CreatedAt() time.Time      { return h.rec.CreatedAt }

// Caller is who a call is made for: a member and the household that owns the
// data the call may see. The transports make it from the login (web) or the
// token (MCP) and pass it in the context; every use case and the storage
// refuse a call without one.
type Caller interface {
	Member() Member
	Household() Household
}

type caller struct {
	m Member
	h Household
}

// NewCaller returns the caller for a member of a household.
func NewCaller(m Member, h Household) (Caller, error) {
	if m == nil || h == nil || m.Household() != h.ID() {
		return nil, fmt.Errorf("%w: the member does not belong to the household", ErrInvalid)
	}
	return caller{m: m, h: h}, nil
}

func (c caller) Member() Member       { return c.m }
func (c caller) Household() Household { return c.h }

type callerKey struct{}

// WithCaller returns a context that carries c.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// CallerFrom returns the caller of ctx, if there is one.
func CallerFrom(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(Caller)
	return c, ok
}

// RequireCaller returns the caller of ctx or ErrUnauthenticated. Adapters
// call it so that no query runs without a household to scope it to.
func RequireCaller(ctx context.Context) (Caller, error) {
	c, ok := CallerFrom(ctx)
	if ok {
		return c, nil
	}
	if _, signedIn := IdentityFrom(ctx); signedIn {
		return nil, fmt.Errorf("%w: this account is in no household yet; ask a member of your household for an invite link and open it in the web app while signed in", ErrNoMember)
	}
	return nil, ErrUnauthenticated
}

// InviteCode is the secret of an invite link. It prints redacted; Value gives
// the text for the link, which is shown once.
type InviteCode struct{ s string }

var inviteCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,64}$`)

// ParseInviteCode checks the code of an invite link.
func ParseInviteCode(s string) (InviteCode, error) {
	s = strings.TrimSpace(s)
	if !inviteCodePattern.MatchString(s) {
		return InviteCode{}, fmt.Errorf("%w: this is not a valid invite link", ErrInvalid)
	}
	return InviteCode{s: s}, nil
}

// Value is the code for the link.
func (c InviteCode) Value() string { return c.s }

// String is redacted, so a log line never holds a code.
func (c InviteCode) String() string {
	if c.IsZero() {
		return ""
	}
	return "invite-code(redacted)"
}

// IsZero reports whether c is no code.
func (c InviteCode) IsZero() bool { return c.s == "" }

// Hash is what the storage keeps of the code.
func (c InviteCode) Hash() InviteHash { return hashOf(c.s) }

// InviteHash is the stored form of an invite code (SHA-256, hex).
type InviteHash struct{ s string }

// ParseInviteHash reads a stored invite hash.
func ParseInviteHash(s string) (InviteHash, error) {
	if len(s) != 64 || strings.Trim(s, "0123456789abcdef") != "" {
		return InviteHash{}, fmt.Errorf("%w: an invite hash is 64 hex digits", ErrInvalid)
	}
	return InviteHash{s: s}, nil
}

func (h InviteHash) String() string { return h.s }

// IsZero reports whether h is no hash.
func (h InviteHash) IsZero() bool { return h.s == "" }

// InviteKind says what an invite grants.
type InviteKind struct{ s string }

var (
	inviteJoin         = InviteKind{"join"}
	inviteNewHousehold = InviteKind{"household"}
)

// JoinInvite adds the account to the household of the member who made it.
func JoinInvite() InviteKind { return inviteJoin }

// NewHouseholdInvite gives the account a household of its own, which it owns.
// Only an owner can make one.
func NewHouseholdInvite() InviteKind { return inviteNewHousehold }

// ParseInviteKind reads a stored or requested invite kind: join or household.
func ParseInviteKind(s string) (InviteKind, error) {
	for _, k := range []InviteKind{inviteJoin, inviteNewHousehold} {
		if k.s == s {
			return k, nil
		}
	}
	return InviteKind{}, fmt.Errorf("%w: invite kind %q must be join or household", ErrInvalid, s)
}

func (k InviteKind) String() string { return k.s }

// IsZero reports whether k is no kind.
func (k InviteKind) IsZero() bool { return k.s == "" }

// InviteRecord is the stored form of an invite.
type InviteRecord struct {
	ID        int64
	Hash      InviteHash
	Household HouseholdID
	Kind      InviteKind
	CreatedBy MemberID
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    time.Time
}

// Invite is a link that lets one account in.
type Invite interface {
	ID() int64
	Hash() InviteHash
	Household() HouseholdID
	Kind() InviteKind
	CreatedBy() MemberID
	CreatedAt() time.Time
	ExpiresAt() time.Time
	// UsedAt is zero while the invite is unused.
	UsedAt() time.Time
}

type invite struct{ rec InviteRecord }

// RestoreInvite is for adapters that read a stored invite.
func RestoreInvite(r InviteRecord) (Invite, error) {
	if r.Hash.IsZero() || r.Household.IsZero() || r.Kind.IsZero() || r.ExpiresAt.IsZero() {
		return nil, fmt.Errorf("%w: a stored invite needs a hash, a household, a kind and an expiry", ErrInvalid)
	}
	return invite{rec: r}, nil
}

func (i invite) ID() int64              { return i.rec.ID }
func (i invite) Hash() InviteHash       { return i.rec.Hash }
func (i invite) Household() HouseholdID { return i.rec.Household }
func (i invite) Kind() InviteKind       { return i.rec.Kind }
func (i invite) CreatedBy() MemberID    { return i.rec.CreatedBy }
func (i invite) CreatedAt() time.Time   { return i.rec.CreatedAt }
func (i invite) ExpiresAt() time.Time   { return i.rec.ExpiresAt }
func (i invite) UsedAt() time.Time      { return i.rec.UsedAt }
