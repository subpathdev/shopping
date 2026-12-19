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
	// 2: households, members and invites (ADR-0029). Everything that exists
	// moves into household 1, which has no member yet: the first account that
	// logs in becomes its owner. The columns are added in place (no table is
	// rebuilt, so no item or category id changes); triggers keep an item and
	// its category in one household, and the unique indexes become per household.
	`
CREATE TABLE household (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	name             TEXT NOT NULL CHECK (name <> ''),
	default_language TEXT NOT NULL CHECK (default_language <> ''),
	created_at       TEXT NOT NULL
) STRICT;
CREATE TABLE member (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	household_id INTEGER NOT NULL REFERENCES household (id),
	subject      TEXT NOT NULL UNIQUE CHECK (subject <> ''),
	display_name TEXT NOT NULL CHECK (display_name <> ''),
	language     TEXT,
	role         TEXT NOT NULL CHECK (role IN ('owner', 'member')),
	joined_at    TEXT NOT NULL
) STRICT;
-- Only the SHA-256 of the code is stored; the link is shown once.
CREATE TABLE invite (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	code_hash    TEXT NOT NULL UNIQUE,
	household_id INTEGER NOT NULL REFERENCES household (id),
	kind         TEXT NOT NULL CHECK (kind IN ('join', 'household')),
	created_by   INTEGER REFERENCES member (id) ON DELETE SET NULL,
	created_at   TEXT NOT NULL,
	expires_at   TEXT NOT NULL,
	used_at      TEXT
) STRICT;
INSERT INTO household (id, name, default_language, created_at) VALUES (1, 'Zuhause', 'de', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));

ALTER TABLE category ADD COLUMN household_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE category_name ADD COLUMN household_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE items ADD COLUMN household_id INTEGER NOT NULL DEFAULT 1;
ALTER TABLE items ADD COLUMN added_by INTEGER;
ALTER TABLE items ADD COLUMN bought_by INTEGER;
ALTER TABLE items ADD COLUMN private INTEGER NOT NULL DEFAULT 0 CHECK (private IN (0, 1));
CREATE INDEX category_household ON category (household_id);
CREATE INDEX items_household ON items (household_id, status);

DROP INDEX category_name_unique;
CREATE UNIQUE INDEX category_name_unique ON category_name (household_id, language, lower(name));
DROP INDEX items_open_name;
-- An item is open once per household and name; a private one once per member.
CREATE UNIQUE INDEX items_open_name ON items (household_id, lower(name)) WHERE status = 'open' AND private = 0;
CREATE UNIQUE INDEX items_open_name_private ON items (household_id, added_by, lower(name)) WHERE status = 'open' AND private = 1;

CREATE TRIGGER category_has_household BEFORE INSERT ON category
WHEN NOT EXISTS (SELECT 1 FROM household WHERE id = NEW.household_id)
BEGIN SELECT RAISE(ABORT, 'the household does not exist'); END;
CREATE TRIGGER items_has_household BEFORE INSERT ON items
WHEN NOT EXISTS (SELECT 1 FROM household WHERE id = NEW.household_id)
BEGIN SELECT RAISE(ABORT, 'the household does not exist'); END;
CREATE TRIGGER items_category_same_household_insert BEFORE INSERT ON items
WHEN NEW.category_id IS NOT NULL AND (SELECT household_id FROM category WHERE id = NEW.category_id) IS NOT NEW.household_id
BEGIN SELECT RAISE(ABORT, 'an item and its category must belong to one household'); END;
CREATE TRIGGER items_category_same_household_update BEFORE UPDATE OF category_id, household_id ON items
WHEN NEW.category_id IS NOT NULL AND (SELECT household_id FROM category WHERE id = NEW.category_id) IS NOT NEW.household_id
BEGIN SELECT RAISE(ABORT, 'an item and its category must belong to one household'); END;
`,
	// 3: web sessions. The cookie holds a random token; only its SHA-256 is stored.
	`
CREATE TABLE session (
	token_hash TEXT NOT NULL PRIMARY KEY,
	subject    TEXT NOT NULL CHECK (subject <> ''),
	name       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
) STRICT;
CREATE INDEX session_expires ON session (expires_at);
`,
	// 4: the manual order of the list. position is unique within a household
	// (a new item gets the next one when it is stored) and only its order
	// means something. Existing items keep what the list showed so far:
	// by category, then by date with the undated last.
	`
ALTER TABLE items ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
WITH ranked AS (
	SELECT id, ROW_NUMBER() OVER (PARTITION BY household_id ORDER BY category_id IS NULL, category_id, buy_on IS NULL, buy_on, id) AS rn
	FROM items
)
UPDATE items SET position = (SELECT rn FROM ranked WHERE ranked.id = items.id);
CREATE INDEX items_position ON items (household_id, position);
`,
	// 5: the ID token of a login is kept with its session, only to hint the
	// provider which session to end when the person signs out.
	`ALTER TABLE session ADD COLUMN id_token TEXT NOT NULL DEFAULT '';`,
}

// migrateTo brings the database up to version n, in one transaction (Open
// passes the newest; the tests of a migration pass an older one). A database
// from a newer version of the service is refused, not changed.
func migrateTo(ctx context.Context, db *sql.DB, n int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > n {
		return fmt.Errorf("the database is at version %d, newer than this service (%d)", v, n)
	}
	for i := v; i < n; i++ {
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	if v < n {
		// PRAGMA takes no parameters.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", n)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
