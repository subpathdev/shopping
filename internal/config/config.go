// Package config reads the configuration from the environment.
package config

import (
	"errors"
	"path/filepath"
	"strings"
)

// Config is the configuration of the service.
type Config struct {
	// Addr is where the HTTP API listens.
	Addr string
	// MCPAddr is where the MCP endpoint listens.
	MCPAddr string
	// DBFile is the SQLite database file.
	DBFile string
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
	if c.Addr == c.MCPAddr {
		return Config{}, errors.New("SHOPPING_ADDR and SHOPPING_MCP_ADDR must differ")
	}
	return c, nil
}
