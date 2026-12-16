package shopping

import "errors"

// Errors a caller can act on. Their messages are written for the person or
// model that called, so they say what to do next.
var (
	ErrInvalid  = errors.New("invalid input")
	ErrTooLarge = errors.New("too large")
	// ErrChanged is what a ShoppingList returns when the stored list changed
	// while a change was being stored and it can't make the change again.
	ErrChanged = errors.New("the list changed meanwhile")
	// ErrBusy means the list kept changing while a change was stored, nothing
	// was changed; the call can be repeated.
	ErrBusy = errors.New("the list kept changing while the change was stored, nothing was changed; call again")
	// ErrNoChange is returned by a change that has nothing to do.
	ErrNoChange = errors.New("no change")
)
