package auth

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/subpathdev/shopping/internal/shopping"
)

// MCPMode says where the identity of an MCP call comes from.
type MCPMode string

const (
	// MCPJWT: the call carries the user's access token (Authorization:
	// Bearer), signed by the identity provider, with the audience of the
	// shopping endpoint. This is what ADR-0029 asks for; it needs a gateway
	// that passes the token on.
	MCPJWT MCPMode = "jwt"
	// MCPHeader: a gateway that has checked the token puts the subject into a
	// header. Only for a service that nothing but that gateway can reach.
	MCPHeader MCPMode = "header"
	// MCPSubject: every call is made as one configured subject. A stop-gap for
	// a gateway that passes neither; whoever may reach the port is that account.
	MCPSubject MCPMode = "subject"
)

// MCPConfig is how MCP calls are identified.
type MCPConfig struct {
	Mode MCPMode
	// Issuer and Audience are for MCPJWT: the provider and the resource the
	// token was issued for (https://mcp.subpath.de/shopping/mcp).
	Issuer, Audience string
	// SubjectHeader is the header of MCPHeader.
	SubjectHeader string
	// Subject is the account of MCPSubject.
	Subject shopping.Subject
}

// Validate checks that the settings of the mode are there.
func (c MCPConfig) Validate() error {
	switch c.Mode {
	case MCPJWT:
		if c.Issuer == "" || c.Audience == "" {
			return errors.New("MCP_IDENTITY=jwt needs OIDC_ISSUER and MCP_AUDIENCE")
		}
	case MCPHeader:
		if c.SubjectHeader == "" {
			return errors.New("MCP_IDENTITY=header needs MCP_SUBJECT_HEADER")
		}
	case MCPSubject:
		if c.Subject.IsZero() {
			return errors.New("MCP_IDENTITY=subject needs MCP_SUBJECT")
		}
	default:
		return fmt.Errorf("MCP_IDENTITY %q must be jwt, header or subject", c.Mode)
	}
	return nil
}

// MCP maps an MCP call to the member and household it is made for.
type MCP struct {
	cfg      MCPConfig
	accounts shopping.Accounts
	log      *slog.Logger

	mu       sync.Mutex
	provider *oidc.Provider
}

// NewMCP returns the identity middleware of the MCP endpoint.
func NewMCP(cfg MCPConfig, accounts shopping.Accounts, log *slog.Logger) (*MCP, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &MCP{cfg: cfg, accounts: accounts, log: log}, nil
}

func (m *MCP) verifier(r *http.Request) (*oidc.IDTokenVerifier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.provider == nil {
		p, err := oidc.NewProvider(r.Context(), m.cfg.Issuer)
		if err != nil {
			return nil, err
		}
		m.provider = p
	}
	return m.provider.Verifier(&oidc.Config{ClientID: m.cfg.Audience}), nil
}

// subject finds who the call is for. A missing or wrong token is 401; a
// subject that is no member passes (without a caller), so that every tool
// answers with what to do instead of the client seeing a transport error.
func (m *MCP) subject(r *http.Request) (shopping.Subject, int, string) {
	switch m.cfg.Mode {
	case MCPSubject:
		return m.cfg.Subject, 0, ""
	case MCPHeader:
		s, err := shopping.ParseSubject(r.Header.Get(m.cfg.SubjectHeader))
		if err != nil {
			return shopping.Subject{}, http.StatusUnauthorized, "the call carries no account"
		}
		return s, 0, ""
	}
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || raw == "" {
		return shopping.Subject{}, http.StatusUnauthorized, "the call carries no access token"
	}
	v, err := m.verifier(r)
	if err != nil {
		m.log.Error("the identity provider is not reachable", "err", err.Error())
		return shopping.Subject{}, http.StatusBadGateway, "the login is not available right now"
	}
	tok, err := v.Verify(r.Context(), raw)
	if err != nil {
		m.log.Info("an access token was refused", "err", err.Error())
		return shopping.Subject{}, http.StatusUnauthorized, "the access token is not valid for the shopping list"
	}
	s, err := shopping.ParseSubject(tok.Subject)
	if err != nil {
		return shopping.Subject{}, http.StatusUnauthorized, "the access token has no subject"
	}
	return s, 0, ""
}

// Middleware puts the account and, for a member, the caller into the context.
func (m *MCP) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, status, msg := m.subject(r)
		if status != 0 {
			WriteJSONError(w, status, msg)
			return
		}
		ctx, err := withAccount(r.Context(), m.accounts, shopping.Identity{Subject: s})
		if err != nil {
			Refuse(w, m.log, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
