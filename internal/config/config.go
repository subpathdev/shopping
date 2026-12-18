// Package config reads the configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // so a time zone name works in a minimal container image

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
	// AuthMode is how callers are identified (AUTH_MODE): "dev" for one fixed
	// account, for local development only.
	AuthMode string
	// DevSubject and DevName are that account (DEV_SUBJECT, DEV_NAME).
	DevSubject shopping.Subject
	DevName    string
}

// Load reads the configuration with getenv.
func Load(getenv func(string) string) (Config, error) {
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
	default:
		return Config{}, errors.New("AUTH_MODE must be set: dev (local development only)")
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
