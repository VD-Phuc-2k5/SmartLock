package store

import (
	"context"
	"time"
)

type Session struct {
	ExpiresAt     time.Time
	ElevatedUntil *time.Time
}

func (s *Store) CreateSession(ctx context.Context, tokenHash, userID string, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		tokenHash, userID, expiresAt)
	return mapErr(err)
}

// SessionUser trả session còn hạn cùng user của nó.
func (s *Store) SessionUser(ctx context.Context, tokenHash string) (Session, User, error) {
	var sess Session
	var u User
	err := s.pool.QueryRow(ctx, `SELECT s.expires_at, s.elevated_until, `+userCols("u.")+`
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > NOW()`, tokenHash).
		Scan(append([]any{&sess.ExpiresAt, &sess.ElevatedUntil}, userTargets(&u)...)...)
	return sess, u, mapErr(err)
}

func (s *Store) SetElevated(ctx context.Context, tokenHash string, until time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET elevated_until = $2 WHERE token_hash = $1`, tokenHash, until)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

// DeleteUserSessions đăng xuất user khỏi mọi nơi, trừ session exceptHash (rỗng = xoá hết).
func (s *Store) DeleteUserSessions(ctx context.Context, userID, exceptHash string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2`, userID, exceptHash)
	return mapErr(err)
}

func (s *Store) PurgeExpiredSessions(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= NOW()`)
	return err
}
