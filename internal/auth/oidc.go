package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/subpathdev/shopping/internal/shopping"
)

// OIDCConfig is the OpenID Connect client of the web app.
type OIDCConfig struct {
	// Issuer is the identity provider (Pocket ID), e.g. https://idp.example.
	Issuer string
	// ClientID and ClientSecret are the OIDC client of the web app. An empty
	// secret makes it a public client: PKCE alone protects the code.
	ClientID     string
	ClientSecret string
	// PublicURL is where the web app is reached, e.g.
	// https://shopping.example; the callback is PublicURL/auth/callback.
	PublicURL string
	// Group is the group whose members may sign in (default shopping);
	// GroupsClaim is the claim that lists a user's groups (default groups).
	Group       string
	GroupsClaim string
	// PostLogoutRedirectURL, when set, turns on signing out at the provider
	// too (OIDC RP-initiated logout): it is where the provider sends the
	// browser afterwards, and it must be registered at the provider as a
	// logout callback URL of this client. Empty: sign-out ends only this
	// app's session and the next login asks the provider to authenticate again.
	PostLogoutRedirectURL string
}

const loginTTL = 10 * time.Minute

// pending is a login that was started and not yet finished.
type pending struct {
	nonce, verifier, returnTo string
	expires                   time.Time
}

// OIDC is the login of the web app: authorization code flow with PKCE
// against the identity provider, and the session that follows.
type OIDC struct {
	cfg      OIDCConfig
	accounts shopping.Accounts
	sessions SessionStore
	clock    shopping.Clock
	log      *slog.Logger
	secure   bool

	mu       sync.Mutex
	provider *oidc.Provider // found on first use, so the service starts without the provider
	pend     map[string]pending
}

// NewOIDC returns the login. It does not contact the provider yet.
func NewOIDC(cfg OIDCConfig, accounts shopping.Accounts, sessions SessionStore, clock shopping.Clock, log *slog.Logger) (*OIDC, error) {
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("the public URL %q must be an http(s) URL", cfg.PublicURL)
	}
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, errors.New("the OIDC issuer and client id are required")
	}
	if cfg.Group == "" {
		cfg.Group = "shopping"
	}
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	return &OIDC{cfg: cfg, accounts: accounts, sessions: sessions, clock: clock, log: log, secure: u.Scheme == "https", pend: map[string]pending{}}, nil
}

func (o *OIDC) discover(ctx context.Context) (*oidc.Provider, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.provider != nil {
		return o.provider, nil
	}
	p, err := oidc.NewProvider(ctx, o.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	o.provider = p
	return p, nil
}

func (o *OIDC) oauth(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID: o.cfg.ClientID, ClientSecret: o.cfg.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: o.cfg.PublicURL + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile", "groups"},
	}
}

// Handler serves /auth/login, /auth/callback and /auth/logout.
func (o *OIDC) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/login", o.login)
	mux.HandleFunc("GET /auth/callback", o.callback)
	mux.Handle("POST /auth/logout", OriginGuard(http.HandlerFunc(o.logout)))
	return mux
}

// safeReturn accepts only a path on this site.
func safeReturn(s string) string {
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/\\") || strings.ContainsAny(s, "\r\n") {
		return "/"
	}
	return s
}

func random(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (o *OIDC) login(w http.ResponseWriter, r *http.Request) {
	p, err := o.discover(r.Context())
	if err != nil {
		o.log.Error("the identity provider is not reachable", "err", err.Error())
		http.Error(w, "The login is not available right now. Try again later.", http.StatusBadGateway)
		return
	}
	state, err1 := random(24)
	nonce, err2 := random(24)
	verifier := oauth2.GenerateVerifier()
	if err := errors.Join(err1, err2); err != nil {
		o.log.Error("random", "err", err.Error())
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := o.clock.Now()
	o.mu.Lock()
	for k, v := range o.pend {
		if now.After(v.expires) {
			delete(o.pend, k)
		}
	}
	if len(o.pend) >= 1000 {
		o.mu.Unlock()
		http.Error(w, "too many logins at once", http.StatusTooManyRequests)
		return
	}
	o.pend[state] = pending{nonce: nonce, verifier: verifier, returnTo: safeReturn(r.URL.Query().Get("return_to")), expires: now.Add(loginTTL)}
	o.mu.Unlock()
	// The state is also bound to this browser, so a link made by somebody else
	// does not log this browser into their account.
	http.SetCookie(w, cookie("shopping_oauth", state, o.secure, loginTTL))
	opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	if _, err := r.Cookie(signedOutCookie); err == nil {
		// After an explicit sign-out the provider must ask for the passkey or
		// password again, not log the person in from its own session (a shared
		// phone). A first visit, or an expired session, still uses single sign-on.
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "0"))
	}
	http.Redirect(w, r, o.oauth(p).AuthCodeURL(state, opts...), http.StatusFound)
}

func (o *OIDC) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	c, err := r.Cookie("shopping_oauth")
	o.mu.Lock()
	pend, known := o.pend[state]
	delete(o.pend, state)
	o.mu.Unlock()
	http.SetCookie(w, cookie("shopping_oauth", "", o.secure, -time.Second))
	if err != nil || state == "" || c.Value != state || !known || o.clock.Now().After(pend.expires) {
		o.refuse(w, http.StatusBadRequest, "This login did not start here or is too old. Open the app and sign in again.")
		return
	}
	if e := q.Get("error"); e != "" {
		o.log.Info("the provider refused the login", "error", e)
		o.refuse(w, http.StatusForbidden, "The login was refused.")
		return
	}
	p, err := o.discover(r.Context())
	if err != nil {
		o.log.Error("the identity provider is not reachable", "err", err.Error())
		http.Error(w, "The login is not available right now. Try again later.", http.StatusBadGateway)
		return
	}
	tok, err := o.oauth(p).Exchange(r.Context(), q.Get("code"), oauth2.VerifierOption(pend.verifier))
	if err != nil {
		o.log.Info("the code exchange failed", "err", err.Error())
		o.refuse(w, http.StatusBadRequest, "The login failed. Sign in again.")
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := p.Verifier(&oidc.Config{ClientID: o.cfg.ClientID}).Verify(r.Context(), raw)
	if err != nil || idt.Nonce != pend.nonce {
		o.log.Info("the id token was refused")
		o.refuse(w, http.StatusBadRequest, "The login failed. Sign in again.")
		return
	}
	claims := map[string]any{}
	if err := idt.Claims(&claims); err != nil {
		o.refuse(w, http.StatusBadRequest, "The login failed. Sign in again.")
		return
	}
	// Some providers leave the groups out of the ID token: ask userinfo then.
	if _, ok := claims[o.cfg.GroupsClaim]; !ok {
		if ui, err := p.UserInfo(r.Context(), oauth2.StaticTokenSource(tok)); err == nil {
			extra := map[string]any{}
			if ui.Claims(&extra) == nil {
				for k, v := range extra {
					if _, have := claims[k]; !have {
						claims[k] = v
					}
				}
			}
		}
	}
	if !slices.Contains(stringList(claims[o.cfg.GroupsClaim]), o.cfg.Group) {
		o.log.Info("sign-in refused: not in the access group", "group", o.cfg.Group)
		o.refuse(w, http.StatusForbidden, "This account may not use the shopping list: it is not in the group "+o.cfg.Group+".")
		return
	}
	sub, err := shopping.ParseSubject(idt.Subject)
	if err != nil {
		o.refuse(w, http.StatusBadRequest, "The login failed. Sign in again.")
		return
	}
	id := shopping.Identity{Subject: sub, Name: displayName(claims)}
	ctx := r.Context()
	// The first account on an empty service becomes the owner of the
	// household; everybody else needs an invite and is no member yet.
	if _, err := o.accounts.Login(ctx, id); err != nil && !errors.Is(err, shopping.ErrNoMember) {
		o.log.Error("login failed", "err", err.Error())
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	token, err := randomToken()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := o.clock.Now()
	if err := o.sessions.SaveSession(ctx, hashToken(token), id, raw, now, now.Add(SessionLifetime)); err != nil {
		o.log.Error("save session", "err", err.Error())
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, cookie(cookieName, token, o.secure, SessionLifetime))
	http.SetCookie(w, cookie(signedOutCookie, "", o.secure, -time.Second))
	http.Redirect(w, r, pend.returnTo, http.StatusFound)
}

func (o *OIDC) logout(w http.ResponseWriter, r *http.Request) {
	var hint string
	if c, err := r.Cookie(cookieName); err == nil {
		h := hashToken(c.Value)
		hint, _ = o.sessions.SessionIDToken(r.Context(), h)
		if err := o.sessions.DeleteSession(r.Context(), h); err != nil {
			o.log.Error("delete session", "err", err.Error())
		}
	}
	// Our session and cookie go first, whatever the provider does after.
	http.SetCookie(w, cookie(cookieName, "", o.secure, -time.Second))
	// The next login asks for the passkey or password again (this is also the
	// fallback when the provider is not told to end its own session).
	http.SetCookie(w, cookie(signedOutCookie, "1", o.secure, signedOutTTL))
	if next := o.endSessionURL(r.Context(), hint); next != "" {
		// The browser must visit the provider itself to end its session there.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"redirect": next})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// endSessionURL is where the browser goes to end the session at the provider,
// or "" if that is not set up: no post-logout address configured, or the
// provider's discovery document has no end_session_endpoint.
func (o *OIDC) endSessionURL(ctx context.Context, idTokenHint string) string {
	if o.cfg.PostLogoutRedirectURL == "" {
		return ""
	}
	p, err := o.discover(ctx)
	if err != nil {
		return ""
	}
	var meta struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if err := p.Claims(&meta); err != nil || meta.EndSession == "" {
		o.log.Warn("the provider has no end_session_endpoint; signing out here only")
		return ""
	}
	u, err := url.Parse(meta.EndSession)
	if err != nil {
		return ""
	}
	q := u.Query()
	if idTokenHint != "" {
		q.Set("id_token_hint", idTokenHint)
	}
	q.Set("client_id", o.cfg.ClientID)
	q.Set("post_logout_redirect_uri", o.cfg.PostLogoutRedirectURL)
	u.RawQuery = q.Encode()
	return u.String()
}

func (o *OIDC) refuse(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><meta name=viewport content=\"width=device-width\"><title>Shopping</title><body style=\"font:1.1rem system-ui;max-width:30rem;margin:3rem auto;padding:0 1rem\"><p>%s</p><p><a href=\"/\">Back</a></p>", html.EscapeString(msg))
}

// stringList reads a claim that is a list of strings (or one string).
func stringList(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func displayName(claims map[string]any) string {
	for _, k := range []string{"name", "preferred_username", "given_name", "email"} {
		if s, ok := claims[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// Session is the middleware of the API: it reads the session cookie and puts
// the account and, if it is a member, the caller into the context. A call
// without a session gets 401. An account that is no member yet passes with its
// identity only: it can ask who it is and redeem an invite, and every other
// call is refused with 403 and what to do.
func (o *OIDC) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			WriteJSONError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		id, err := o.sessions.Session(r.Context(), hashToken(c.Value), o.clock.Now())
		if errors.Is(err, ErrNoSession) {
			http.SetCookie(w, cookie(cookieName, "", o.secure, -time.Second))
			WriteJSONError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		if err != nil {
			Refuse(w, o.log, err)
			return
		}
		ctx, err := withAccount(r.Context(), o.accounts, id)
		if err != nil {
			Refuse(w, o.log, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// withAccount adds the identity, and the caller if the account is a member.
func withAccount(ctx context.Context, acc shopping.Accounts, id shopping.Identity) (context.Context, error) {
	ctx = shopping.WithIdentity(ctx, id)
	c, err := acc.Resolve(ctx, id.Subject)
	switch {
	case err == nil:
		return shopping.WithCaller(ctx, c), nil
	case errors.Is(err, shopping.ErrNoMember):
		return ctx, nil
	}
	return nil, err
}
