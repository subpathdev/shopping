// Package auth turns a login or a token into the caller of a call: the member
// and household the use cases and the storage are scoped to. It is the part of
// the HTTP and MCP transports that knows about identity; the domain only knows
// the Caller it is handed (ADR-0029).
package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/subpathdev/shopping/internal/shopping"
)

// Dev authenticates every call as one fixed account. It is for local
// development only, never for the lab: whoever can reach the port is that
// account.
func Dev(acc shopping.Accounts, id shopping.Identity, log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The first call makes the account the owner of the unowned household.
		ctx := shopping.WithIdentity(r.Context(), id)
		if _, err := acc.Login(ctx, id); err != nil && !errors.Is(err, shopping.ErrNoMember) {
			Refuse(w, log, err)
			return
		}
		ctx, err := withAccount(ctx, acc, id)
		if err != nil {
			Refuse(w, log, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Refuse answers a call that has no caller: 403 for an account that is no
// member (with what to do), 401 for anything about the login, else 500.
func Refuse(w http.ResponseWriter, log *slog.Logger, err error) {
	status, msg := http.StatusInternalServerError, "the shopping list is not available, try again later"
	switch {
	case errors.Is(err, shopping.ErrNoMember):
		status, msg = http.StatusForbidden, "this account is not a member of a household yet: ask a member of your household for an invite link and open it while signed in"
	case errors.Is(err, shopping.ErrUnauthenticated):
		status, msg = http.StatusUnauthorized, "sign in first"
	default:
		log.Error("authentication failed", "err", err.Error())
	}
	WriteJSONError(w, status, msg)
}

// WriteJSONError answers with the API's error body.
func WriteJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
