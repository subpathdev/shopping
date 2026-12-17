// Package config reads the configuration from the environment.
package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	_ "time/tzdata" // so a time zone name works in a minimal container image

	"github.com/subpathdev/shopping/internal/shopping"
)

// Config is the configuration of the service.
type Config struct {
	// Addr is where the HTTP API and the web app listen.
	Addr string
	// DBFile is the SQLite database file.
	DBFile string
	// DefaultLanguage is the language of category names when a call passes
	// none (DEFAULT_LANGUAGE, default de).
	DefaultLanguage shopping.Language
	// Location decides what "today" is (TIMEZONE, default Europe/Berlin).
	Location *time.Location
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
		Addr:   or("SHOPPING_ADDR", ":8080"),
		DBFile: filepath.Join(or("DATA_DIR", "data"), "shopping.db"),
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
