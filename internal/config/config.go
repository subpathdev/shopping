// Package config reads the configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // so a time zone name works in a minimal container image

	"github.com/subpathdev/shopping/internal/auth"
	"github.com/subpathdev/shopping/internal/shopping"
)

// Config is the configuration of the service.
type Config struct {
	// Addr is where the HTTP API listens.
	Addr string
	// MCPAddr is where the MCP endpoint listens.
	MCPAddr string
	// DBFile is the SQLite database file.
	DBFile string
	// DefaultLanguage is the language of category names when a call passes
	// none (DEFAULT_LANGUAGE, default de).
	DefaultLanguage shopping.Language
	// Location decides what "today" is (TIMEZONE, default Europe/Berlin).
	Location *time.Location
	// AuthMode is how callers are identified (AUTH_MODE): "oidc" for the login
	// with Pocket ID and the MCP identity of MCPIdentity, "dev" for one fixed
	// account, for local development only.
	AuthMode string
	// DevSubject and DevName are that account (DEV_SUBJECT, DEV_NAME).
	DevSubject shopping.Subject
	DevName    string
	// OIDC is the login of the web app and HTTP API (AuthMode oidc).
	OIDC auth.OIDCConfig
	// MCP says how the identity of an MCP call is found (AuthMode oidc).
	MCP auth.MCPConfig
}

// redact shows only whether a secret is set.
func redact(s string) string {
	if s == "" {
		return ""
	}
	return "(set)"
}

// String is the configuration for a log line, without secrets.
func (c Config) String() string {
	return fmt.Sprintf("auth=%s issuer=%s client=%s secret=%s public=%s group=%s mcp=%s", c.AuthMode, c.OIDC.Issuer, c.OIDC.ClientID, redact(c.OIDC.ClientSecret), c.OIDC.PublicURL, c.OIDC.Group, c.MCP.Mode)
}

// Load reads the configuration with getenv.
func Load(getenv func(string) string) (Config, error) {
	return LoadWithFiles(getenv, os.ReadFile)
}

// LoadWithFiles is Load with the way to read a secret file (OIDC_CLIENT_SECRET_FILE).
func LoadWithFiles(getenv func(string) string, readFile func(string) ([]byte, error)) (Config, error) {
	or := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	c := Config{
		Addr:    or("SHOPPING_ADDR", ":8080"),
		MCPAddr: or("SHOPPING_MCP_ADDR", ":8081"),
		DBFile:  filepath.Join(or("DATA_DIR", "data"), "shopping.db"),
	}
	c.AuthMode = or("AUTH_MODE", "")
	switch c.AuthMode {
	case "dev":
		var err error
		if c.DevSubject, err = shopping.ParseSubject(or("DEV_SUBJECT", "dev")); err != nil {
			return Config{}, fmt.Errorf("DEV_SUBJECT: %w", err)
		}
		c.DevName = or("DEV_NAME", "Dev")
	case "oidc":
		if err := c.loadOIDC(or, readFile); err != nil {
			return Config{}, err
		}
	default:
		return Config{}, errors.New("AUTH_MODE must be set: oidc, or dev (local development only)")
	}
	if c.Addr == c.MCPAddr {
		return Config{}, errors.New("SHOPPING_ADDR and SHOPPING_MCP_ADDR must differ")
	}
	var err error
	if c.DefaultLanguage, err = shopping.ParseLanguage(or("DEFAULT_LANGUAGE", "de")); err != nil {
		return Config{}, fmt.Errorf("DEFAULT_LANGUAGE: %w", err)
	}
	if c.Location, err = time.LoadLocation(or("TIMEZONE", "Europe/Berlin")); err != nil {
		return Config{}, fmt.Errorf("TIMEZONE: %w", err)
	}
	return c, nil
}

func (c *Config) loadOIDC(or func(key, def string) string, readFile func(string) ([]byte, error)) error {
	c.OIDC = auth.OIDCConfig{
		Issuer: or("OIDC_ISSUER", ""), ClientID: or("OIDC_CLIENT_ID", ""), ClientSecret: or("OIDC_CLIENT_SECRET", ""),
		PublicURL: or("PUBLIC_URL", ""), Group: or("OIDC_GROUP", "shopping"), GroupsClaim: or("OIDC_GROUPS_CLAIM", "groups"),
		PostLogoutRedirectURL: or("OIDC_POST_LOGOUT_REDIRECT_URL", ""),
	}
	if f := or("OIDC_CLIENT_SECRET_FILE", ""); f != "" && c.OIDC.ClientSecret == "" {
		b, err := readFile(f)
		if err != nil {
			return fmt.Errorf("OIDC_CLIENT_SECRET_FILE: %w", err)
		}
		c.OIDC.ClientSecret = strings.TrimSpace(string(b))
	}
	for k, v := range map[string]string{"OIDC_ISSUER": c.OIDC.Issuer, "OIDC_CLIENT_ID": c.OIDC.ClientID, "PUBLIC_URL": c.OIDC.PublicURL} {
		if v == "" {
			return fmt.Errorf("%s is required with AUTH_MODE=oidc", k)
		}
	}
	c.MCP = auth.MCPConfig{
		Mode: auth.MCPMode(or("MCP_IDENTITY", "jwt")), Issuer: c.OIDC.Issuer, Audience: or("MCP_AUDIENCE", ""),
		SubjectHeader: or("MCP_SUBJECT_HEADER", "X-Authenticated-Subject"),
	}
	if s := or("MCP_SUBJECT", ""); s != "" {
		sub, err := shopping.ParseSubject(s)
		if err != nil {
			return fmt.Errorf("MCP_SUBJECT: %w", err)
		}
		c.MCP.Subject = sub
	}
	return c.MCP.Validate()
}
