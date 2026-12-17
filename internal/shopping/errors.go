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
