package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"smartlockadmin/server/internal/model"
)

// Cards keeps the existing card API backed by the users table. The existing
// RFID UID remains the user identifier so the HTTP and MQTT DTOs stay compatible.
type Cards struct {
	db     *sql.DB
	writes sync.Mutex
	mu     sync.RWMutex
	cards  []model.Card
}

func OpenCards(databaseURL, legacyFile string) (*Cards, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS users (
		uid TEXT PRIMARY KEY,
		email TEXT NOT NULL DEFAULT '',
		face_object_key TEXT NOT NULL DEFAULT '',
		position BIGINT NOT NULL DEFAULT 0,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`); err != nil {
		db.Close()
		return nil, err
	}
	// Existing SmartLockAdmin databases predate ordered card snapshots.
	if _, err := db.ExecContext(ctx, `ALTER TABLE users ADD COLUMN IF NOT EXISTS position BIGINT NOT NULL DEFAULT 0`); err != nil {
		db.Close()
		return nil, err
	}
	s := &Cards{db: db, cards: []model.Card{}}
	if err := s.importLegacy(legacyFile); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.reload(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Cards) Close() error { return s.db.Close() }

func (s *Cards) importLegacy(path string) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil || count > 0 {
		return err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(b, &entries); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for position, entry := range entries {
		var card model.Card
		if err := json.Unmarshal(entry, &card); err != nil {
			if err := json.Unmarshal(entry, &card.Uid); err != nil {
				return err
			}
		}
		if strings.TrimSpace(card.Uid) == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO users(uid, email, position) VALUES($1, $2, $3) ON CONFLICT(uid) DO NOTHING`, card.Uid, card.Email, position); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Cards) reload(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT uid, email FROM users ORDER BY position, created_at, uid`)
	if err != nil {
		return err
	}
	defer rows.Close()
	cards := make([]model.Card, 0)
	for rows.Next() {
		var card model.Card
		if err := rows.Scan(&card.Uid, &card.Email); err != nil {
			return err
		}
		cards = append(cards, card)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	s.cards = cards
	s.mu.Unlock()
	return nil
}

func (s *Cards) List() []model.Card {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Card{}, s.cards...)
}

func (s *Cards) Replace(cards []model.Card) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	if cards == nil {
		cards = []model.Card{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for position, card := range cards {
		if _, err := tx.Exec(`INSERT INTO users(uid, email, position) VALUES($1, $2, $3)
			ON CONFLICT(uid) DO UPDATE SET email = EXCLUDED.email, position = EXCLUDED.position, updated_at = NOW()`, card.Uid, card.Email, position); err != nil {
			return err
		}
	}
	if len(cards) == 0 {
		if _, err := tx.Exec(`DELETE FROM users`); err != nil {
			return err
		}
	} else {
		placeholders := make([]string, len(cards))
		args := make([]any, len(cards))
		for i, card := range cards {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
			args[i] = card.Uid
		}
		if _, err := tx.Exec(`DELETE FROM users WHERE uid NOT IN (`+strings.Join(placeholders, ",")+")", args...); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	s.cards = append([]model.Card(nil), cards...)
	s.mu.Unlock()
	return nil
}

func (s *Cards) Enroll(uid string) (bool, error) {
	s.writes.Lock()
	defer s.writes.Unlock()
	result, err := s.db.Exec(`INSERT INTO users(uid, email, position) VALUES($1, '', COALESCE((SELECT MAX(position) + 1 FROM users), 0)) ON CONFLICT(uid) DO NOTHING`, uid)
	if err != nil {
		return false, err
	}
	added, err := result.RowsAffected()
	if err != nil || added == 0 {
		return false, err
	}
	s.mu.Lock()
	s.cards = append(s.cards, model.Card{Uid: uid})
	s.mu.Unlock()
	return true, nil
}

func (s *Cards) Find(uid string) (model.Card, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, card := range s.cards {
		if card.Uid == uid {
			return card, true
		}
	}
	return model.Card{}, false
}

func (s *Cards) SetFaceObjectKey(uid, key string) error {
	result, err := s.db.Exec(`UPDATE users SET face_object_key = $2, updated_at = NOW() WHERE uid = $1`, uid, key)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Cards) FaceObjectKey(uid string) (string, error) {
	var key string
	err := s.db.QueryRow(`SELECT face_object_key FROM users WHERE uid = $1`, uid).Scan(&key)
	return key, err
}

func (s *Cards) RemovedFaceObjectKeys(next []model.Card) ([]string, error) {
	keep := make(map[string]struct{}, len(next))
	for _, card := range next {
		keep[card.Uid] = struct{}{}
	}
	rows, err := s.db.Query(`SELECT uid, face_object_key FROM users WHERE face_object_key <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := make([]string, 0)
	for rows.Next() {
		var uid, key string
		if err := rows.Scan(&uid, &key); err != nil {
			return nil, err
		}
		if _, exists := keep[uid]; !exists {
			keys = append(keys, key)
		}
	}
	return keys, rows.Err()
}
