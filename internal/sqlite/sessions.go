package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/subpathdev/shopping/internal/auth"
	"github.com/subpathdev/shopping/internal/shopping"
)

func (s *store) SaveSession(ctx context.Context, tokenHash string, id shopping.Identity, idToken string, now, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO session (token_hash, subject, name, id_token, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)",
		tokenHash, id.Subject.String(), id.Name, idToken, formatTime(now), formatTime(expires))
	return err
}

func (s *store) SessionIDToken(ctx context.Context, tokenHash string) (string, error) {
	var t string
	err := s.db.QueryRowContext(ctx, "SELECT id_token FROM session WHERE token_hash = ?", tokenHash).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return "", auth.ErrNoSession
	}
	return t, err
}

func (s *store) Session(ctx context.Context, tokenHash string, now time.Time) (shopping.Identity, error) {
	var subject, name string
	err := s.db.QueryRowContext(ctx, "SELECT subject, name FROM session WHERE token_hash = ? AND expires_at > ?", tokenHash, formatTime(now)).Scan(&subject, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return shopping.Identity{}, auth.ErrNoSession
	}
	if err != nil {
		return shopping.Identity{}, err
	}
	sub, err := shopping.ParseSubject(subject)
	if err != nil {
		return shopping.Identity{}, err
	}
	return shopping.Identity{Subject: sub, Name: name}, nil
}

func (s *store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM session WHERE token_hash = ?", tokenHash)
	return err
}

func (s *store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM session WHERE expires_at <= ?", formatTime(now))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
