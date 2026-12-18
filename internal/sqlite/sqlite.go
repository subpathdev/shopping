// Package sqlite is the SQLite adapter of the shopping list (ADR-0027,
// ADR-0007): the OnceList port on one database file. A change runs in one
// transaction, so it is made on the data as it is at that moment and is
// durable when Update returns. The tables are this package's own types; the
// domain's values are mapped explicitly at the boundary.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the driver, registered as "sqlite"

	"github.com/subpathdev/shopping/internal/shopping"
)

// Store is the shopping data in a database file.
type Store interface {
	shopping.OnceList
	// Backup writes a consistent copy of the database to dest, a file that
	// must not exist yet. Open it as a database to restore.
	Backup(ctx context.Context, dest string) error
	// Close closes the database.
	Close() error
}

type store struct{ db *sql.DB }

// Open opens the database at path, creating the file and running the
// migrations that have not run yet.
func Open(ctx context.Context, path string) (Store, error) {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", "foreign_keys(1)")
	db, err := sql.Open("sqlite", fileURI(path, q))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection: writes are serialised anyway, and a transaction never
	// sees a state that differs between two connections.
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	return &store{db: db}, nil
}

// fileURI is the SQLite URI of a path; ? and # in the path are escaped.
func fileURI(path string, q url.Values) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + q.Encode()
}

func (s *store) Close() error { return s.db.Close() }

func (s *store) Load(ctx context.Context) (shopping.Shop, error) { return load(ctx, s.db) }

// keepOps is how many applied operation IDs are remembered.
const keepOps = 10000

func (s *store) Update(ctx context.Context, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, error) {
	sh, _, err := s.update(ctx, shopping.OpID{}, change)
	return sh, err
}

func (s *store) UpdateOnce(ctx context.Context, id shopping.OpID, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	return s.update(ctx, id, change)
}

// update runs change in one transaction. With an id it records the id first
// and does nothing if it is there already; the id is kept even if change has
// nothing to do.
func (s *store) update(ctx context.Context, id shopping.OpID, change func(shopping.Shop) (shopping.Shop, error)) (shopping.Shop, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if !id.IsZero() {
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO applied_ops (id) VALUES (?)", id.String())
		if err != nil {
			return nil, false, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return nil, false, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM applied_ops WHERE rowid <= (SELECT max(rowid) FROM applied_ops) - ?", keepOps); err != nil {
			return nil, false, err
		}
	}
	cur, err := load(ctx, tx)
	if err != nil {
		return nil, false, err
	}
	next, err := change(cur)
	if errors.Is(err, shopping.ErrNoChange) {
		if !id.IsZero() {
			if cerr := tx.Commit(); cerr != nil {
				return nil, true, cerr
			}
		}
		return cur, true, err
	}
	if err != nil {
		return nil, false, err
	}
	if err := save(ctx, tx, cur, next); err != nil {
		return nil, false, err
	}
	// Read back inside the transaction: once it is committed the change is
	// durable, so a failing read must not turn it into an error.
	stored, err := load(ctx, tx)
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return stored, true, nil
}

func (s *store) Backup(ctx context.Context, dest string) error {
	if strings.ContainsAny(dest, "\x00") {
		return errors.New("backup path contains a NUL byte")
	}
	// VACUUM INTO takes a string literal, not a parameter.
	_, err := s.db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(dest, "'", "''")+"'")
	return err
}

// execer is what save needs from a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// querier is what load needs from a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// itemRow is an item as the items table holds it. It is this package's type
// and goes no further.
type itemRow struct {
	id         int64
	name       string
	quantity   string
	categoryID sql.NullInt64
	buyOn      sql.NullString
	status     string
	addedAt    string
	boughtAt   sql.NullString
	archivedAt sql.NullString
}

const timeLayout = "2006-01-02T15:04:05Z"

func nullTime(t time.Time) sql.NullString {
	if t.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(timeLayout), Valid: true}
}

func toRow(it shopping.Item) itemRow {
	r := itemRow{
		id: it.ID().Int64(), name: it.Name().String(), quantity: it.Quantity().String(), status: it.Status().String(),
		addedAt: it.AddedAt().UTC().Format(timeLayout), boughtAt: nullTime(it.BoughtAt()), archivedAt: nullTime(it.ArchivedAt()),
	}
	if !it.Category().IsZero() {
		r.categoryID = sql.NullInt64{Int64: it.Category().Int64(), Valid: true}
	}
	if !it.BuyOn().IsZero() {
		r.buyOn = sql.NullString{String: it.BuyOn().String(), Valid: true}
	}
	return r
}

func fromRow(r itemRow) (shopping.Item, error) {
	var rec shopping.ItemRecord
	var err error
	if rec.ID, err = shopping.ParseItemID(r.id); err != nil {
		return nil, err
	}
	if rec.Name, err = shopping.ParseName(r.name); err != nil {
		return nil, err
	}
	if rec.Quantity, err = shopping.ParseQuantity(r.quantity); err != nil {
		return nil, err
	}
	if r.categoryID.Valid {
		if rec.Category, err = shopping.ParseCategoryID(r.categoryID.Int64); err != nil {
			return nil, err
		}
	}
	if r.buyOn.Valid {
		if rec.BuyOn, err = shopping.ParseDate(r.buyOn.String); err != nil {
			return nil, err
		}
	}
	if rec.Status, err = shopping.ParseStatus(r.status); err != nil {
		return nil, err
	}
	parse := func(s string) (time.Time, error) {
		t, err := time.Parse(timeLayout, s)
		if err != nil {
			return t, fmt.Errorf("%w: time %q", shopping.ErrInvalid, s)
		}
		return t, nil
	}
	if rec.AddedAt, err = parse(r.addedAt); err != nil {
		return nil, err
	}
	if r.boughtAt.Valid {
		if rec.BoughtAt, err = parse(r.boughtAt.String); err != nil {
			return nil, err
		}
	}
	if r.archivedAt.Valid {
		if rec.ArchivedAt, err = parse(r.archivedAt.String); err != nil {
			return nil, err
		}
	}
	return shopping.RestoreItem(rec)
}

// load maps the rows to the domain's shop. Archived items are history and not
// loaded.
func load(ctx context.Context, q querier) (shopping.Shop, error) {
	cats, err := loadCategories(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, name, quantity, category_id, buy_on, status, added_at, bought_at, archived_at
		FROM items WHERE status <> 'archived' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var items []shopping.Item
	for rows.Next() {
		var r itemRow
		if err := rows.Scan(&r.id, &r.name, &r.quantity, &r.categoryID, &r.buyOn, &r.status, &r.addedAt, &r.boughtAt, &r.archivedAt); err != nil {
			return nil, err
		}
		it, err := fromRow(r)
		if err != nil {
			return nil, fmt.Errorf("stored item %d: %w", r.id, err)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return shopping.RestoreShop(cats, items)
}

func loadCategories(ctx context.Context, q querier) ([]shopping.Category, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, n.language, n.name
		FROM category c LEFT JOIN category_name n ON n.category_id = c.id ORDER BY c.id, n.language, n.position`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []shopping.Category
	var curID int64
	var names map[shopping.Language][]shopping.Label
	flush := func() error {
		if curID == 0 {
			return nil
		}
		id, err := shopping.ParseCategoryID(curID)
		if err != nil {
			return err
		}
		c, err := shopping.RestoreCategory(id, names)
		if err != nil {
			return fmt.Errorf("stored category %d: %w", curID, err)
		}
		out = append(out, c)
		return nil
	}
	for rows.Next() {
		var id int64
		var lang, name sql.NullString
		if err := rows.Scan(&id, &lang, &name); err != nil {
			return nil, err
		}
		if id != curID {
			if err := flush(); err != nil {
				return nil, err
			}
			curID, names = id, map[shopping.Language][]shopping.Label{}
		}
		if !lang.Valid {
			continue
		}
		l, err := shopping.ParseLanguage(lang.String)
		if err != nil {
			return nil, err
		}
		label, err := shopping.ParseLabel(name.String)
		if err != nil {
			return nil, err
		}
		names[l] = append(names[l], label)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, flush()
}

// save writes what differs between cur and next: new and changed categories,
// then the deleted, changed and new items, in this order so that a name
// freed by one change can be used by the next. Items that were archived
// earlier are not in cur and stay as they are.
func save(ctx context.Context, tx execer, cur, next shopping.Shop) error {
	old := map[int64]shopping.Category{}
	for _, c := range cur.Categories() {
		old[c.ID().Int64()] = c
	}
	for _, c := range next.Categories() {
		id := c.ID().Int64()
		if o, ok := old[id]; ok && sameNames(o, c) {
			continue
		}
		if id == 0 {
			res, err := tx.ExecContext(ctx, "INSERT INTO category DEFAULT VALUES")
			if err != nil {
				return err
			}
			if id, err = res.LastInsertId(); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, "DELETE FROM category_name WHERE category_id = ?", id); err != nil {
			return err
		}
		for _, lang := range c.Languages() {
			for pos, l := range c.Names(lang) {
				if _, err := tx.ExecContext(ctx, "INSERT INTO category_name (category_id, language, position, is_display, name) VALUES (?, ?, ?, ?, ?)",
					id, lang.String(), pos, pos == 0, l.String()); err != nil {
					return err
				}
			}
		}
	}
	oldRows := map[int64]itemRow{}
	for _, it := range cur.Items() {
		oldRows[it.ID().Int64()] = toRow(it)
	}
	keep := map[int64]bool{}
	var changed, added []itemRow
	for _, it := range next.Items() {
		r := toRow(it)
		switch o, ok := oldRows[r.id]; {
		case r.id == 0:
			added = append(added, r)
		case !ok:
			return fmt.Errorf("item %d is not in the stored list", r.id)
		default:
			keep[r.id] = true
			if o != r {
				changed = append(changed, r)
			}
		}
	}
	for id := range oldRows {
		if !keep[id] {
			if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE id = ?", id); err != nil {
				return err
			}
		}
	}
	for _, r := range changed {
		if _, err := tx.ExecContext(ctx, `UPDATE items SET name = ?, quantity = ?, category_id = ?, buy_on = ?, status = ?,
			bought_at = ?, archived_at = ? WHERE id = ?`,
			r.name, r.quantity, r.categoryID, r.buyOn, r.status, r.boughtAt, r.archivedAt, r.id); err != nil {
			return err
		}
	}
	for _, r := range added {
		if _, err := tx.ExecContext(ctx, `INSERT INTO items (name, quantity, category_id, buy_on, status, added_at, bought_at, archived_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			r.name, r.quantity, r.categoryID, r.buyOn, r.status, r.addedAt, r.boughtAt, r.archivedAt); err != nil {
			return err
		}
	}
	return nil
}

func sameNames(a, b shopping.Category) bool {
	al, bl := a.Languages(), b.Languages()
	if len(al) != len(bl) {
		return false
	}
	for i, l := range al {
		if bl[i] != l {
			return false
		}
		an, bn := a.Names(l), b.Names(l)
		if len(an) != len(bn) {
			return false
		}
		for j := range an {
			if an[j] != bn[j] {
				return false
			}
		}
	}
	return true
}
