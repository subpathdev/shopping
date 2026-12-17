package sqlite

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations are run in order, once each; the database remembers how many in
// its user_version. A migration is never edited after it has been released: a
// change is a new migration.
var migrations = []string{
	// 1: the tables, and the categories of ADR-0027.
	`
CREATE TABLE category (
	id INTEGER PRIMARY KEY AUTOINCREMENT
) STRICT;
-- The names of a category per language tag; position 0 is the display name.
CREATE TABLE category_name (
	category_id INTEGER NOT NULL REFERENCES category (id),
	language    TEXT NOT NULL CHECK (language <> ''),
	position    INTEGER NOT NULL CHECK (position >= 0),
	is_display  INTEGER NOT NULL CHECK (is_display IN (0, 1)),
	name        TEXT NOT NULL CHECK (name <> ''),
	PRIMARY KEY (category_id, language, position)
) STRICT;
-- A name is unique per language, whatever its case.
CREATE UNIQUE INDEX category_name_unique ON category_name (language, lower(name));
CREATE TABLE items (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	name        TEXT NOT NULL CHECK (name <> ''),
	quantity    TEXT NOT NULL,
	category_id INTEGER REFERENCES category (id),
	buy_on      TEXT CHECK (buy_on IS NULL OR buy_on GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
	status      TEXT NOT NULL CHECK (status IN ('open', 'bought', 'archived')),
	added_at    TEXT NOT NULL,
	bought_at   TEXT,
	archived_at TEXT
) STRICT;
-- An item is open once, whatever its case; bought and archived items may repeat.
CREATE UNIQUE INDEX items_open_name ON items (lower(name)) WHERE status = 'open';
-- The operation IDs of clients that were applied; only the newest are kept.
CREATE TABLE applied_ops (
	id TEXT NOT NULL PRIMARY KEY
) STRICT;

INSERT INTO category (id) VALUES (1), (2), (3), (4), (5);
INSERT INTO category_name (category_id, language, position, is_display, name) VALUES
	(1, 'de', 0, 1, 'Supermarkt'), (1, 'de', 1, 0, 'Aldi'), (1, 'de', 2, 0, 'Rewe'), (1, 'de', 3, 0, 'Lidl'),
	(1, 'en', 0, 1, 'supermarket'), (1, 'en', 1, 0, 'grocery store'),
	(2, 'de', 0, 1, 'Drogerie'), (2, 'de', 1, 0, 'dm'), (2, 'de', 2, 0, 'Rossmann'),
	(2, 'en', 0, 1, 'drugstore'),
	(3, 'de', 0, 1, 'Möbelhaus'), (3, 'de', 1, 0, 'Ikea'),
	(3, 'en', 0, 1, 'furniture store'), (3, 'en', 1, 0, 'Ikea'),
	(4, 'de', 0, 1, 'Baumarkt'),
	(4, 'en', 0, 1, 'hardware store'),
	(5, 'de', 0, 1, 'Apotheke'),
	(5, 'en', 0, 1, 'pharmacy');
`,
}

// migrate brings the database up to the newest version, in one transaction. A
// database from a newer version of the service is refused, not changed.
func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("the database is at version %d, newer than this service (%d)", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	if v < len(migrations) {
		// PRAGMA takes no parameters.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations))); err != nil {
			return err
		}
	}
	return tx.Commit()
}
