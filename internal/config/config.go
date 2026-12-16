// Package config reads the configuration from the environment.
package config

import (
	"path/filepath"
	"strings"
)

// Config is the configuration of the service.
type Config struct {
	// Addr is where the HTTP API listens.
	Addr string
	// DBFile is the SQLite database file.
	DBFile string
}

// Load reads the configuration with getenv.
func Load(getenv func(string) string) Config {
	or := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	return Config{
		Addr:   or("SHOPPING_ADDR", ":8080"),
		DBFile: filepath.Join(or("DATA_DIR", "data"), "shopping.db"),
	}
}
