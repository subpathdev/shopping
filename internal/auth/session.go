package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/subpathdev/shopping/internal/shopping"
)

// ErrNoSession means there is no valid session for a cookie.
var ErrNoSession = errors.New("no session")

// SessionStore keeps the web sessions, defined by this package. Only the hash
// of the cookie's token is stored.
type SessionStore interface {
	// SaveSession stores a login; idToken is the provider's ID token, kept only
	// to name the session when the provider is told to end it.
	SaveSession(ctx context.Context, tokenHash string, id shopping.Identity, idToken string, now, expires time.Time) error
	// SessionIDToken returns that ID token, or ErrNoSession.
	SessionIDToken(ctx context.Context, tokenHash string) (string, error)
	// Session returns the identity of a session that has not expired at now,
	// or ErrNoSession.
	Session(ctx context.Context, tokenHash string, now time.Time) (shopping.Identity, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error)
}

const (
	// SessionLifetime is how long a login lasts.
	SessionLifetime = 30 * 24 * time.Hour
	cookieName      = "shopping_session"
	// signedOutCookie is set by an explicit sign-out and read by the next login,
	// which then asks the identity provider to authenticate again.
	signedOutCookie = "shopping_signed_out"
	signedOutTTL    = 30 * 24 * time.Hour
)

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// cookie makes the session cookie: not readable by scripts, only over HTTPS
// when the service is served that way, never sent along with cross-site
// sub-requests (Lax still lets the redirect back from the login through).
func cookie(name, value string, secure bool, maxAge time.Duration) *http.Cookie {
	return &http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(maxAge.Seconds()),
	}
}
