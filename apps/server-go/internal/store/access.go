package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	ResultGranted = "granted"
	ResultDenied  = "denied"
)

// AccessMethods: cách mở/thử mở cửa mà mạch báo về.
var AccessMethods = map[string]bool{"card": true, "face": true, "otp": true, "offline": true}

type AccessLog struct {
	ID        int64     `json:"id"`
	DeviceID  string    `json:"deviceId"`
	CardUID   string    `json:"cardUid"`
	Method    string    `json:"method"`
	Result    string    `json:"result"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
	User      *CardUser `json:"user"`
}

const accessSelect = `SELECT l.id, l.device_id, l.card_uid, l.method, l.result, l.reason, l.created_at,
	u.id::text, u.full_name, u.email
	FROM access_logs l LEFT JOIN users u ON u.id = l.user_id`

func scanAccess(row scanner) (AccessLog, error) {
	var l AccessLog
	var id, name, email *string
	if err := row.Scan(&l.ID, &l.DeviceID, &l.CardUID, &l.Method, &l.Result, &l.Reason, &l.CreatedAt, &id, &name, &email); err != nil {
		return AccessLog{}, mapErr(err)
	}
	if id != nil {
		l.User = &CardUser{ID: *id, FullName: deref(name), Email: deref(email)}
	}
	return l, nil
}

type NewAccessLog struct {
	DeviceID, CardUID, Method, Result, Reason string
	At                                        time.Time
}

// InsertAccessLog ghi một lượt ra/vào; user lấy theo người đang giữ thẻ lúc ghi.
func (s *Store) InsertAccessLog(ctx context.Context, n NewAccessLog) (AccessLog, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO access_logs (device_id, card_uid, user_id, method, result, reason, created_at)
		VALUES ($1, $2, (SELECT user_id FROM cards WHERE uid = $2), $3, $4, $5, $6) RETURNING id`,
		n.DeviceID, n.CardUID, n.Method, n.Result, n.Reason, n.At).Scan(&id)
	if err != nil {
		return AccessLog{}, mapErr(err)
	}
	return scanAccess(s.pool.QueryRow(ctx, accessSelect+` WHERE l.id = $1`, id))
}

type AccessFilter struct {
	UserID, CardUID, Method, Result string
	From, To                        *time.Time
	Before                          int64 // phân trang: chỉ lấy id < Before
	Limit                           int
}

// ListAccessLogs: mới nhất trước.
func (s *Store) ListAccessLogs(ctx context.Context, f AccessFilter) ([]AccessLog, error) {
	var where []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.UserID != "" {
		add("l.user_id::text = $%d", f.UserID)
	}
	if f.CardUID != "" {
		add("l.card_uid = $%d", f.CardUID)
	}
	if f.Method != "" {
		add("l.method = $%d", f.Method)
	}
	if f.Result != "" {
		add("l.result = $%d", f.Result)
	}
	if f.From != nil {
		add("l.created_at >= $%d", *f.From)
	}
	if f.To != nil {
		add("l.created_at < $%d", *f.To)
	}
	if f.Before > 0 {
		add("l.id < $%d", f.Before)
	}
	q := accessSelect
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	args = append(args, f.Limit)
	q += fmt.Sprintf(" ORDER BY l.id DESC LIMIT $%d", len(args))

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	logs := []AccessLog{}
	for rows.Next() {
		l, err := scanAccess(rows)
		if err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}
