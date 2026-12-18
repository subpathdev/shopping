package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/subpathdev/shopping/internal/shopping"
)

// memberRow, householdRow and inviteRow are the rows of their tables; they go
// no further than this file.
type memberRow struct {
	id, household int64
	subject, name string
	language      sql.NullString
	role          string
	joinedAt      string
}

type householdRow struct {
	id             int64
	name, language string
	createdAt      string
}

type inviteRow struct {
	id        int64
	hash      string
	household int64
	kind      string
	createdBy sql.NullInt64
	createdAt string
	expiresAt string
	usedAt    sql.NullString
}

func (r memberRow) member() (shopping.Member, error) {
	rec := shopping.MemberRecord{}
	var err error
	if rec.ID, err = shopping.ParseMemberID(r.id); err != nil {
		return nil, err
	}
	if rec.Household, err = shopping.ParseHouseholdID(r.household); err != nil {
		return nil, err
	}
	if rec.Subject, err = shopping.ParseSubject(r.subject); err != nil {
		return nil, err
	}
	rec.Name = r.name
	if r.language.Valid && r.language.String != "" {
		if rec.Language, err = shopping.ParseLanguage(r.language.String); err != nil {
			return nil, err
		}
	}
	if rec.Role, err = shopping.ParseRole(r.role); err != nil {
		return nil, err
	}
	if rec.JoinedAt, err = parseTime(r.joinedAt); err != nil {
		return nil, err
	}
	return shopping.RestoreMember(rec)
}

func (r householdRow) household() (shopping.Household, error) {
	rec := shopping.HouseholdRecord{Name: r.name}
	var err error
	if rec.ID, err = shopping.ParseHouseholdID(r.id); err != nil {
		return nil, err
	}
	if rec.DefaultLanguage, err = shopping.ParseLanguage(r.language); err != nil {
		return nil, err
	}
	if rec.CreatedAt, err = parseTime(r.createdAt); err != nil {
		return nil, err
	}
	return shopping.RestoreHousehold(rec)
}

func (r inviteRow) invite() (shopping.Invite, error) {
	rec := shopping.InviteRecord{ID: r.id}
	var err error
	if rec.Hash, err = shopping.ParseInviteHash(r.hash); err != nil {
		return nil, err
	}
	if rec.Household, err = shopping.ParseHouseholdID(r.household); err != nil {
		return nil, err
	}
	if rec.Kind, err = shopping.ParseInviteKind(r.kind); err != nil {
		return nil, err
	}
	if r.createdBy.Valid {
		if rec.CreatedBy, err = shopping.ParseMemberID(r.createdBy.Int64); err != nil {
			return nil, err
		}
	}
	if rec.CreatedAt, err = parseTime(r.createdAt); err != nil {
		return nil, err
	}
	if rec.ExpiresAt, err = parseTime(r.expiresAt); err != nil {
		return nil, err
	}
	if r.usedAt.Valid {
		if rec.UsedAt, err = parseTime(r.usedAt.String); err != nil {
			return nil, err
		}
	}
	return shopping.RestoreInvite(rec)
}

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(timeLayout, s)
	if err != nil {
		return t, fmt.Errorf("%w: time %q", shopping.ErrInvalid, s)
	}
	return t, nil
}

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

const memberColumns = "id, household_id, subject, display_name, language, role, joined_at"

func scanMember(sc interface{ Scan(...any) error }) (shopping.Member, error) {
	var r memberRow
	if err := sc.Scan(&r.id, &r.household, &r.subject, &r.name, &r.language, &r.role, &r.joinedAt); err != nil {
		return nil, err
	}
	return r.member()
}

func loadMembers(ctx context.Context, q querier, household int64) ([]shopping.Member, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+memberColumns+" FROM member WHERE household_id = ? ORDER BY id", household)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []shopping.Member
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *store) MemberBySubject(ctx context.Context, sub shopping.Subject) (shopping.Member, shopping.Household, error) {
	var m shopping.Member
	var h shopping.Household
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		m, h, err = memberBySubject(ctx, tx, sub)
		return err
	})
	return m, h, err
}

func memberBySubject(ctx context.Context, q rowQuerier, sub shopping.Subject) (shopping.Member, shopping.Household, error) {
	m, err := scanMember(q.QueryRowContext(ctx, "SELECT "+memberColumns+" FROM member WHERE subject = ?", sub.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, shopping.ErrNoMember
	}
	if err != nil {
		return nil, nil, err
	}
	h, err := householdByID(ctx, q, m.Household().Int64())
	return m, h, err
}

func householdByID(ctx context.Context, q rowQuerier, id int64) (shopping.Household, error) {
	var r householdRow
	if err := q.QueryRowContext(ctx, "SELECT id, name, default_language, created_at FROM household WHERE id = ?", id).
		Scan(&r.id, &r.name, &r.language, &r.createdAt); err != nil {
		return nil, err
	}
	return r.household()
}

// rowQuerier is what a lookup needs from a database or a transaction.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// inTx runs fn in a transaction.
func (s *store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func insertMember(ctx context.Context, tx *sql.Tx, household int64, m shopping.NewMember) (int64, error) {
	var lang sql.NullString
	if !m.Language.IsZero() {
		lang = sql.NullString{String: m.Language.String(), Valid: true}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO member (household_id, subject, display_name, language, role, joined_at) VALUES (?, ?, ?, ?, ?, ?)`,
		household, m.Subject.String(), m.Name, lang, m.Role.String(), formatTime(m.JoinedAt))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *store) ClaimUnowned(ctx context.Context, m shopping.NewMember) (shopping.Member, error) {
	var out shopping.Member
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var hid int64
		err := tx.QueryRowContext(ctx, `SELECT h.id FROM household h WHERE NOT EXISTS (SELECT 1 FROM member WHERE household_id = h.id)
			ORDER BY h.id LIMIT 1`).Scan(&hid)
		if errors.Is(err, sql.ErrNoRows) {
			return shopping.ErrNoMember
		}
		if err != nil {
			return err
		}
		m.Role = shopping.OwnerRole()
		id, err := insertMember(ctx, tx, hid, m)
		if err != nil {
			return err
		}
		out, err = scanMember(tx.QueryRowContext(ctx, "SELECT "+memberColumns+" FROM member WHERE id = ?", id))
		return err
	})
	return out, err
}

func (s *store) Redeem(ctx context.Context, h shopping.InviteHash, now time.Time, m shopping.NewMember, seed []shopping.CategorySeed) (shopping.Member, error) {
	var out shopping.Member
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var r inviteRow
		err := tx.QueryRowContext(ctx, `SELECT id, code_hash, household_id, kind, created_by, created_at, expires_at, used_at FROM invite WHERE code_hash = ?`, h.String()).
			Scan(&r.id, &r.hash, &r.household, &r.kind, &r.createdBy, &r.createdAt, &r.expiresAt, &r.usedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: this invite link is not valid", shopping.ErrInvalid)
		}
		if err != nil {
			return err
		}
		inv, err := r.invite()
		if err != nil {
			return err
		}
		if !inv.UsedAt().IsZero() || !now.Before(inv.ExpiresAt()) {
			return fmt.Errorf("%w: this invite link was used already or has expired; ask for a new one", shopping.ErrInvalid)
		}
		hid := inv.Household().Int64()
		if inv.Kind() == shopping.NewHouseholdInvite() {
			if hid, err = newHousehold(ctx, tx, m, seed); err != nil {
				return err
			}
			m.Role = shopping.OwnerRole()
		} else {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM member WHERE household_id = ?", hid).Scan(&n); err != nil {
				return err
			}
			if n >= shopping.MaxMembers {
				return fmt.Errorf("%w: the household has %d members already", shopping.ErrConflict, n)
			}
			m.Role = shopping.MemberRole()
		}
		if _, err := tx.ExecContext(ctx, "UPDATE invite SET used_at = ? WHERE id = ?", formatTime(now), r.id); err != nil {
			return err
		}
		id, err := insertMember(ctx, tx, hid, m)
		if err != nil {
			return err
		}
		out, err = scanMember(tx.QueryRowContext(ctx, "SELECT "+memberColumns+" FROM member WHERE id = ?", id))
		return err
	})
	return out, err
}

// newHousehold creates a household with the seed categories for the first
// member who is about to be added, and returns its ID.
func newHousehold(ctx context.Context, tx *sql.Tx, m shopping.NewMember, seed []shopping.CategorySeed) (int64, error) {
	res, err := tx.ExecContext(ctx, "INSERT INTO household (name, default_language, created_at) VALUES (?, ?, ?)",
		m.Name+"s Haushalt", "de", formatTime(m.JoinedAt))
	if err != nil {
		return 0, err
	}
	hid, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, c := range seed {
		res, err := tx.ExecContext(ctx, "INSERT INTO category (household_id) VALUES (?)", hid)
		if err != nil {
			return 0, err
		}
		cid, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		for lang, labels := range c {
			for pos, l := range labels {
				if _, err := tx.ExecContext(ctx, `INSERT INTO category_name (category_id, household_id, language, position, is_display, name)
					VALUES (?, ?, ?, ?, ?, ?)`, cid, hid, lang.String(), pos, pos == 0, l.String()); err != nil {
					return 0, err
				}
			}
		}
	}
	return hid, nil
}

func (s *store) Members(ctx context.Context, h shopping.HouseholdID) ([]shopping.Member, error) {
	return loadMembers(ctx, s.db, h.Int64())
}

func (s *store) UpdateMember(ctx context.Context, h shopping.HouseholdID, id shopping.MemberID, u shopping.MemberUpdate) (shopping.Member, error) {
	var out shopping.Member
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if u.Name != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE member SET display_name = ? WHERE id = ? AND household_id = ?", *u.Name, id.Int64(), h.Int64()); err != nil {
				return err
			}
		}
		if u.Language != nil {
			var lang sql.NullString
			if !u.Language.IsZero() {
				lang = sql.NullString{String: u.Language.String(), Valid: true}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE member SET language = ? WHERE id = ? AND household_id = ?", lang, id.Int64(), h.Int64()); err != nil {
				return err
			}
		}
		m, err := scanMember(tx.QueryRowContext(ctx, "SELECT "+memberColumns+" FROM member WHERE id = ? AND household_id = ?", id.Int64(), h.Int64()))
		if errors.Is(err, sql.ErrNoRows) {
			return shopping.ErrNotFound
		}
		out = m
		return err
	})
	return out, err
}

func (s *store) RemoveMember(ctx context.Context, h shopping.HouseholdID, id shopping.MemberID) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		// What only this member could see goes with them.
		if _, err := tx.ExecContext(ctx, "DELETE FROM items WHERE household_id = ? AND private = 1 AND added_by = ?", h.Int64(), id.Int64()); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM member WHERE id = ? AND household_id = ?", id.Int64(), h.Int64())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return shopping.ErrNotFound
		}
		return nil
	})
}

func (s *store) DeleteHousehold(ctx context.Context, h shopping.HouseholdID) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		id := h.Int64()
		for _, q := range []string{
			"DELETE FROM items WHERE household_id = ?",
			"DELETE FROM category_name WHERE household_id = ?",
			"DELETE FROM category WHERE household_id = ?",
			"DELETE FROM invite WHERE household_id = ?",
			"DELETE FROM member WHERE household_id = ?",
			"DELETE FROM household WHERE id = ?",
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *store) SaveInvite(ctx context.Context, i shopping.InviteRecord) (shopping.Invite, error) {
	var created sql.NullInt64
	if !i.CreatedBy.IsZero() {
		created = sql.NullInt64{Int64: i.CreatedBy.Int64(), Valid: true}
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO invite (code_hash, household_id, kind, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		i.Hash.String(), i.Household.Int64(), i.Kind.String(), created, formatTime(i.CreatedAt), formatTime(i.ExpiresAt))
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	i.ID = id
	return shopping.RestoreInvite(i)
}

func (s *store) Invites(ctx context.Context, h shopping.HouseholdID, now time.Time) ([]shopping.Invite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, code_hash, household_id, kind, created_by, created_at, expires_at, used_at FROM invite
		WHERE household_id = ? AND used_at IS NULL AND expires_at > ? ORDER BY id`, h.Int64(), formatTime(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []shopping.Invite
	for rows.Next() {
		var r inviteRow
		if err := rows.Scan(&r.id, &r.hash, &r.household, &r.kind, &r.createdBy, &r.createdAt, &r.expiresAt, &r.usedAt); err != nil {
			return nil, err
		}
		i, err := r.invite()
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *store) RevokeInvite(ctx context.Context, h shopping.HouseholdID, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM invite WHERE id = ? AND household_id = ?", id, h.Int64())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return shopping.ErrNotFound
	}
	return nil
}

func (s *store) DeleteArchivedBefore(ctx context.Context, t time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM items WHERE status = 'archived' AND archived_at < ?", formatTime(t))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
