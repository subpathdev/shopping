package shopping

import "errors"

// Errors a caller can act on. Their messages are written for the person or
// model that called, so they say what to do next.
var (
	ErrInvalid  = errors.New("invalid input")
	ErrTooLarge = errors.New("too large")
	// ErrConflict means a name already belongs to another category.
	ErrConflict = errors.New("conflict")
	// ErrNoChange is returned by a change that has nothing to do.
	ErrNoChange = errors.New("no change")
)

// Errors of accounts.
var (
	// ErrUnauthenticated means a call came without a caller.
	ErrUnauthenticated = errors.New("not signed in")
	// ErrNoMember means the account is not a member of any household yet.
	ErrNoMember = errors.New("not a member of a household")
	// ErrForbidden means the caller may not do this.
	ErrForbidden = errors.New("not allowed")
	// ErrNotFound means what the call names does not exist (or is not the
	// caller's to see).
	ErrNotFound = errors.New("not found")
)
