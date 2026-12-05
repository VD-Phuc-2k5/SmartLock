package store

import (
	"context"
	"time"
)

type DayCount struct {
	Day     string `json:"day"` // YYYY-MM-DD theo múi giờ của báo cáo
	Granted int    `json:"granted"`
	Denied  int    `json:"denied"`
}

type UserCounts struct {
	Total       int `json:"total"`
	Active      int `json:"active"`
	WithoutFace int `json:"withoutFace"` // đang hoạt động nhưng chưa có thẻ nào có khuôn mặt
	WithoutCard int `json:"withoutCard"` // đang hoạt động nhưng chưa có thẻ active
}

type CardCounts struct {
	Active   int `json:"active"`
	Pending  int `json:"pending"`
	Disabled int `json:"disabled"`
}

// DeniedBurst: một thẻ bị từ chối nhiều lần trong giờ qua.
type DeniedBurst struct {
	CardUID string    `json:"cardUid"`
	Count   int       `json:"count"`
	Last    time.Time `json:"last"`
	User    *CardUser `json:"user"`
}

type Overview struct {
	Today      DayCount       `json:"today"`
	Week       []DayCount     `json:"week"`     // 7 ngày, cũ trước
	ByHour     [24]int        `json:"byHour"`   // lượt được vào theo giờ trong ngày, 7 ngày qua
	ByMethod   map[string]int `json:"byMethod"` // mọi lượt 7 ngày qua theo phương thức
	LastAccess *time.Time     `json:"lastAccess"`
	Recent     []AccessLog    `json:"recent"`

	// Chỉ có trong báo cáo của admin.
	Users        *UserCounts   `json:"users,omitempty"`
	Cards        *CardCounts   `json:"cards,omitempty"`
	DeniedBursts []DeniedBurst `json:"deniedBursts,omitempty"`
}

// burstThreshold: số lần bị từ chối trong 1 giờ để coi là đáng chú ý.
const burstThreshold = 3

// Overview: userID rỗng = toàn hệ thống (admin), ngược lại chỉ lượt của user đó.
// tz là tên múi giờ IANA dùng để chia ngày/giờ.
func (s *Store) Overview(ctx context.Context, tz, userID string) (Overview, error) {
	o := Overview{ByMethod: map[string]int{}, Week: []DayCount{}}
	// $2 rỗng = không lọc theo user.
	const userCond = `($2 = '' OR l.user_id::text = $2)`

	rows, err := s.pool.Query(ctx, `SELECT to_char(g.d, 'YYYY-MM-DD'),
			COUNT(l.id) FILTER (WHERE l.result = 'granted'),
			COUNT(l.id) FILTER (WHERE l.result = 'denied')
		FROM generate_series(((now() AT TIME ZONE $1)::date - 6)::timestamp,
		                     (now() AT TIME ZONE $1)::date::timestamp, interval '1 day') AS g(d)
		LEFT JOIN access_logs l ON (l.created_at AT TIME ZONE $1)::date = g.d::date AND `+userCond+`
		GROUP BY g.d ORDER BY g.d`, tz, userID)
	if err != nil {
		return o, err
	}
	for rows.Next() {
		var d DayCount
		if err := rows.Scan(&d.Day, &d.Granted, &d.Denied); err != nil {
			rows.Close()
			return o, err
		}
		o.Week = append(o.Week, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return o, err
	}
	if n := len(o.Week); n > 0 {
		o.Today = o.Week[n-1]
	}

	rows, err = s.pool.Query(ctx, `SELECT EXTRACT(HOUR FROM l.created_at AT TIME ZONE $1)::int, COUNT(*)
		FROM access_logs l
		WHERE l.result = 'granted' AND l.created_at >= now() - interval '7 days' AND `+userCond+`
		GROUP BY 1`, tz, userID)
	if err != nil {
		return o, err
	}
	for rows.Next() {
		var h, n int
		if err := rows.Scan(&h, &n); err != nil {
			rows.Close()
			return o, err
		}
		if h >= 0 && h < 24 {
			o.ByHour[h] = n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return o, err
	}

	rows, err = s.pool.Query(ctx, `SELECT l.method, COUNT(*) FROM access_logs l
		WHERE l.created_at >= now() - interval '7 days' AND ($1 = '' OR l.user_id::text = $1)
		GROUP BY 1`, userID)
	if err != nil {
		return o, err
	}
	for rows.Next() {
		var m string
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			rows.Close()
			return o, err
		}
		o.ByMethod[m] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return o, err
	}

	if err := s.pool.QueryRow(ctx, `SELECT MAX(l.created_at) FROM access_logs l
		WHERE l.result = 'granted' AND ($1 = '' OR l.user_id::text = $1)`, userID).Scan(&o.LastAccess); err != nil {
		return o, err
	}
	if o.Recent, err = s.ListAccessLogs(ctx, AccessFilter{UserID: userID, Limit: 10}); err != nil {
		return o, err
	}
	if userID != "" {
		return o, nil
	}

	var uc UserCounts
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE active),
			COUNT(*) FILTER (WHERE active AND NOT EXISTS (
				SELECT 1 FROM cards c WHERE c.user_id = users.id AND c.face_samples > 0)),
			COUNT(*) FILTER (WHERE active AND NOT EXISTS (
				SELECT 1 FROM cards c WHERE c.user_id = users.id AND c.status = 'active'))
		FROM users`).Scan(&uc.Total, &uc.Active, &uc.WithoutFace, &uc.WithoutCard); err != nil {
		return o, err
	}
	o.Users = &uc

	var cc CardCounts
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE status = 'active'),
			COUNT(*) FILTER (WHERE status = 'pending'), COUNT(*) FILTER (WHERE status = 'disabled')
		FROM cards`).Scan(&cc.Active, &cc.Pending, &cc.Disabled); err != nil {
		return o, err
	}
	o.Cards = &cc

	rows, err = s.pool.Query(ctx, `SELECT l.card_uid, COUNT(*), MAX(l.created_at),
			(array_agg(u.id::text ORDER BY l.id DESC))[1], (array_agg(u.full_name ORDER BY l.id DESC))[1],
			(array_agg(u.email ORDER BY l.id DESC))[1]
		FROM access_logs l LEFT JOIN users u ON u.id = l.user_id
		WHERE l.result = 'denied' AND l.created_at >= now() - interval '1 hour'
		GROUP BY l.card_uid HAVING COUNT(*) >= $1
		ORDER BY COUNT(*) DESC, MAX(l.created_at) DESC LIMIT 10`, burstThreshold)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	o.DeniedBursts = []DeniedBurst{}
	for rows.Next() {
		var b DeniedBurst
		var id, name, email *string
		if err := rows.Scan(&b.CardUID, &b.Count, &b.Last, &id, &name, &email); err != nil {
			return o, err
		}
		if id != nil {
			b.User = &CardUser{ID: *id, FullName: deref(name), Email: deref(email)}
		}
		o.DeniedBursts = append(o.DeniedBursts, b)
	}
	return o, rows.Err()
}
