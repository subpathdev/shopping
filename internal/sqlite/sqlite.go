// Package sqlite is the SQLite adapter of the shopping list (ADR-0027,
// ADR-0007): the ShoppingList port on one database file. A change runs in one
// immediate transaction, so it is made on the list as it is at that moment and
// is durable when Update returns.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	_ "modernc.org/sqlite" // the driver, registered as "sqlite"

	"github.com/subpathdev/shopping/internal/shopping"
)

// Store is the list in a database file.
type Store interface {
	shopping.OnceList
	// Backup writes a consistent copy of the database to dest, a file that
	// must not exist yet. Open it as a database to restore.
	Backup(ctx context.Context, dest string) error
	// Close closes the database.
	Close() error
}

type store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS items (
	position INTEGER NOT NULL PRIMARY KEY,
	name     TEXT NOT NULL CHECK (name <> ''),
	quantity TEXT NOT NULL,
	category TEXT NOT NULL,
	state    TEXT NOT NULL CHECK (state IN ('open', 'bought'))
) STRICT;
-- The operation IDs of clients that were applied; only the newest are kept.
CREATE TABLE IF NOT EXISTS applied_ops (
	id TEXT NOT NULL PRIMARY KEY
) STRICT;
-- An item is open once, whatever its case; bought items may repeat.
CREATE UNIQUE INDEX IF NOT EXISTS items_open_name ON items (lower(name)) WHERE state = 'open';
`

// Open opens the database at path, creating the file and its tables if they
// are missing.
func Open(ctx context.Context, path string) (Store, error) {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection: writes are serialised anyway, and an in-memory or
	// transaction-bound state never differs between two connections.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create the tables in %s: %w", path, err)
	}
	return &store{db: db}, nil
}

func (s *store) Close() error { return s.db.Close() }

func (s *store) Load(ctx context.Context) (shopping.List, error) {
	return load(ctx, s.db)
}

// keepOps is how many applied operation IDs are remembered.
const keepOps = 10000

func (s *store) Update(ctx context.Context, change func(shopping.List) (shopping.List, error)) error {
	_, err := s.update(ctx, shopping.OpID{}, change)
	return err
}

func (s *store) UpdateOnce(ctx context.Context, id shopping.OpID, change func(shopping.List) (shopping.List, error)) (bool, error) {
	return s.update(ctx, id, change)
}

// update runs change in one transaction. With an id it records the id first
// and does nothing if it is there already; the id is kept even if change has
// nothing to do.
func (s *store) update(ctx context.Context, id shopping.OpID, change func(shopping.List) (shopping.List, error)) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if !id.IsZero() {
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO applied_ops (id) VALUES (?)", id.String())
		if err != nil {
			return false, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM applied_ops WHERE rowid <= (SELECT max(rowid) FROM applied_ops) - ?", keepOps); err != nil {
			return false, err
		}
	}
	cur, err := load(ctx, tx)
	if err != nil {
		return false, err
	}
	next, err := change(cur)
	if errors.Is(err, shopping.ErrNoChange) && !id.IsZero() {
		if cerr := tx.Commit(); cerr != nil {
			return true, cerr
		}
		return true, err
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM items"); err != nil {
		return false, err
	}
	pos := 0
	insert := func(state string, it shopping.Item) error {
		pos++
		_, err := tx.ExecContext(ctx, "INSERT INTO items (position, name, quantity, category, state) VALUES (?, ?, ?, ?, ?)",
			pos, it.Name().String(), it.Quantity().String(), it.Category().String(), state)
		return err
	}
	for _, it := range next.Open() {
		if err := insert("open", it); err != nil {
			return false, err
		}
	}
	for _, it := range next.Bought() {
		if err := insert("bought", it); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func (s *store) Backup(ctx context.Context, dest string) error {
	if strings.ContainsAny(dest, "\x00") {
		return errors.New("backup path contains a NUL byte")
	}
	// VACUUM INTO takes a string literal, not a parameter.
	_, err := s.db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(dest, "'", "''")+"'")
	return err
}

// querier is what load needs from a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// load maps the rows to the domain's list. The rows are this adapter's type
// and go no further.
func load(ctx context.Context, q querier) (shopping.List, error) {
	rows, err := q.QueryContext(ctx, "SELECT name, quantity, category, state FROM items ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var open, bought []shopping.Item
	for rows.Next() {
		var name, qty, cat, state string
		if err := rows.Scan(&name, &qty, &cat, &state); err != nil {
			return nil, err
		}
		it, err := item(name, qty, cat)
		if err != nil {
			return nil, fmt.Errorf("stored item %q: %w", name, err)
		}
		if state == "open" {
			open = append(open, it)
		} else {
			bought = append(bought, it)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return shopping.RestoreList(open, bought)
}

func item(name, qty, cat string) (shopping.Item, error) {
	n, err := shopping.ParseName(name)
	if err != nil {
		return shopping.Item{}, err
	}
	q, err := shopping.ParseQuantity(qty)
	if err != nil {
		return shopping.Item{}, err
	}
	c, err := shopping.ParseCategory(cat)
	if err != nil {
		return shopping.Item{}, err
	}
	return shopping.NewItem(n, q, c), nil
}
