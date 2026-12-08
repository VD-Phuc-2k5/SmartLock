package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	CardPending  = "pending"
	CardActive   = "active"
	CardDisabled = "disabled"
)

type CardUser struct {
	ID       string `json:"id"`
	FullName string `json:"fullName"`
	Email    string `json:"email"`
}

type Card struct {
	UID        string     `json:"uid"`
	Status     string     `json:"status"`
	DeviceID   string     `json:"deviceId"`
	ScannedAt  time.Time  `json:"scannedAt"`
	AssignedAt *time.Time `json:"assignedAt"`
	// Số mẫu khuôn mặt mạch đã lưu cho thẻ này (0 = chưa đăng ký khuôn mặt).
	FaceSamples int       `json:"faceSamples"`
	User        *CardUser `json:"user"`
}

const cardSelect = `SELECT c.uid, c.status, c.device_id, c.scanned_at, c.assigned_at, c.face_samples, u.id::text, u.full_name, u.email
	FROM cards c LEFT JOIN users u ON u.id = c.user_id`

func scanCard(row scanner) (Card, error) {
	var c Card
	var id, name, email *string
	if err := row.Scan(&c.UID, &c.Status, &c.DeviceID, &c.ScannedAt, &c.AssignedAt, &c.FaceSamples, &id, &name, &email); err != nil {
		return Card{}, mapErr(err)
	}
	if id != nil {
		c.User = &CardUser{ID: *id, FullName: deref(name), Email: deref(email)}
	}
	return c, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ListCards: status rỗng = tất cả. Thẻ quét gần nhất đứng đầu.
func (s *Store) ListCards(ctx context.Context, status string) ([]Card, error) {
	rows, err := s.pool.Query(ctx, cardSelect+` WHERE ($1 = '' OR c.status = $1) ORDER BY c.scanned_at DESC, c.uid`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cards := []Card{}
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

func (s *Store) GetCard(ctx context.Context, uid string) (Card, error) {
	return scanCard(s.pool.QueryRow(ctx, cardSelect+` WHERE c.uid = $1`, uid))
}

// EnrollCard lưu thẻ vừa quét ở trạng thái pending. false nếu thẻ đã có.
// Thẻ pending quét lại thì cập nhật thời điểm quét để hiện lên đầu danh sách chờ.
func (s *Store) EnrollCard(ctx context.Context, uid, deviceID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO cards (uid, device_id) VALUES ($1, $2) ON CONFLICT (uid) DO NOTHING`, uid, deviceID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	_, err = s.pool.Exec(ctx, `UPDATE cards SET scanned_at = NOW(), device_id = $2 WHERE uid = $1 AND status = 'pending'`, uid, deviceID)
	return false, err
}

// AssignCard gắn thẻ cho user và kích hoạt thẻ.
func (s *Store) AssignCard(ctx context.Context, uid, userID string) (Card, error) {
	var out Card
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists); err != nil {
			if pgCode(err) == "22P02" {
				return ErrUserNotFound
			}
			return err
		}
		if !exists {
			return ErrUserNotFound
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM cards WHERE uid = $1 FOR UPDATE`, uid).Scan(&status); err != nil {
			return err
		}
		// Thẻ đã khoá (thường do mất thẻ) phải mở khoá rõ ràng, gắn lại không được bật nó lên.
		if status == "disabled" {
			return ErrCardDisabled
		}
		if _, err := tx.Exec(ctx, `UPDATE cards SET user_id = $2, status = 'active', assigned_at = NOW() WHERE uid = $1`, uid, userID); err != nil {
			return err
		}
		var err error
		out, err = scanCard(tx.QueryRow(ctx, cardSelect+` WHERE c.uid = $1`, uid))
		return err
	})
	return out, mapErr(err)
}

// UnassignCard tách thẻ khỏi user, thẻ quay về pending.
func (s *Store) UnassignCard(ctx context.Context, uid string) (Card, error) {
	return s.updateCard(ctx, uid, `UPDATE cards SET user_id = NULL, status = 'pending', assigned_at = NULL WHERE uid = $1`)
}

// SetCardStatus: active hoặc disabled; thẻ chưa gắn user -> ErrCardUnassigned.
func (s *Store) SetCardStatus(ctx context.Context, uid, status string) (Card, error) {
	return s.updateCard(ctx, uid, `UPDATE cards SET status = $2 WHERE uid = $1`, status)
}

func (s *Store) updateCard(ctx context.Context, uid, sql string, args ...any) (Card, error) {
	var out Card
	err := s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, sql, append([]any{uid}, args...)...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		out, err = scanCard(tx.QueryRow(ctx, cardSelect+` WHERE c.uid = $1`, uid))
		return err
	})
	return out, mapErr(err)
}

func (s *Store) DeleteCard(ctx context.Context, uid string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM cards WHERE uid = $1`, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CardAccess: thẻ active, gắn với user đang hoạt động -> (user, true).
func (s *Store) CardAccess(ctx context.Context, uid string) (User, bool, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userCols("u.")+` FROM cards c JOIN users u ON u.id = c.user_id
		WHERE c.uid = $1 AND c.status = 'active' AND u.active`, uid))
	if err == ErrNotFound {
		return User{}, false, nil
	}
	return u, err == nil, err
}

// SetCardFaceSamples ghi số mẫu khuôn mặt mạch báo về; trả user đang giữ thẻ ("" nếu chưa gán).
func (s *Store) SetCardFaceSamples(ctx context.Context, uid string, n int) (string, error) {
	var userID *string
	err := s.pool.QueryRow(ctx, `UPDATE cards SET face_samples = $2 WHERE uid = $1 RETURNING user_id::text`, uid, n).Scan(&userID)
	if err != nil {
		return "", mapErr(err)
	}
	return deref(userID), nil
}

// CardOwner: id user đang giữ thẻ ("" nếu thẻ chưa gán hoặc không tồn tại).
func (s *Store) CardOwner(ctx context.Context, uid string) (string, error) {
	var userID *string
	err := s.pool.QueryRow(ctx, `SELECT user_id::text FROM cards WHERE uid = $1`, uid).Scan(&userID)
	if err := mapErr(err); err != nil && err != ErrNotFound {
		return "", err
	}
	return deref(userID), nil
}

// LegacyCard: một thẻ trong cards.json của server-go cũ.
type LegacyCard struct {
	UID   string
	Email string
}

// ImportLegacyCards giống migration legacy_users: có email -> user (chưa có mật khẩu)
// + thẻ active; không email -> thẻ pending. Thẻ đã có trong DB thì giữ nguyên.
func (s *Store) ImportLegacyCards(ctx context.Context, cards []LegacyCard) (int, error) {
	added := 0
	err := s.tx(ctx, func(tx pgx.Tx) error {
		for _, c := range cards {
			var userID *string
			if c.Email != "" {
				if _, err := tx.Exec(ctx, `INSERT INTO users (full_name, email) VALUES (split_part($1, '@', 1), $1) ON CONFLICT DO NOTHING`, c.Email); err != nil {
					return err
				}
				var id string
				if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, c.Email).Scan(&id); err != nil {
					return err
				}
				userID = &id
			}
			tag, err := tx.Exec(ctx, `INSERT INTO cards (uid, user_id, status, assigned_at)
				VALUES ($1, $2::uuid, CASE WHEN $2::uuid IS NULL THEN 'pending' ELSE 'active' END,
				        CASE WHEN $2::uuid IS NULL THEN NULL ELSE NOW() END)
				ON CONFLICT DO NOTHING`, c.UID, userID)
			if err != nil {
				return err
			}
			added += int(tag.RowsAffected())
		}
		return nil
	})
	return added, mapErr(err)
}

// OfflineCards uses the same grant rules as CardAccess. Only identifiers are
// needed at the edge; names, emails and passwords stay on the server.
type OfflineCard struct {
	UID    string `json:"uid"`
	UserID string `json:"userId"`
}

func (s *Store) OfflineCards(ctx context.Context) ([]OfflineCard, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.uid, u.id::text FROM cards c JOIN users u ON u.id = c.user_id WHERE c.status = 'active' AND u.active ORDER BY c.uid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cards := []OfflineCard{}
	for rows.Next() {
		var card OfflineCard
		if err := rows.Scan(&card.UID, &card.UserID); err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	return cards, rows.Err()
}
