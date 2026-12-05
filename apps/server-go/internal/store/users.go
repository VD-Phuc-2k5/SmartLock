package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

type User struct {
	ID           string    `json:"id"`
	FullName     string    `json:"fullName"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	Role         string    `json:"role"`
	Active       bool      `json:"active"`
	FaceEnrolled bool      `json:"faceEnrolled"`
	FaceSamples  int       `json:"faceSamples"`
	HasPassword  bool      `json:"hasPassword"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func userCols(p string) string {
	faces := "COALESCE((SELECT MAX(fc.face_samples) FROM cards fc WHERE fc.user_id = " + p + "id), 0)"
	return p + "id::text, " + p + "full_name, " + p + "email, " + p + "phone, " + p + "role, " + p + "active, " +
		faces + " > 0, " + faces + ", " + p + "password_hash <> '', " + p + "created_at, " + p + "updated_at"
}

func userTargets(u *User) []any {
	return []any{&u.ID, &u.FullName, &u.Email, &u.Phone, &u.Role, &u.Active, &u.FaceEnrolled, &u.FaceSamples,
		&u.HasPassword, &u.CreatedAt, &u.UpdatedAt}
}

func scanUser(row scanner) (User, error) {
	var u User
	err := row.Scan(userTargets(&u)...)
	return u, mapErr(err)
}

type NewUser struct {
	FullName, Email, Phone, Role, PasswordHash string
}

func (s *Store) CreateUser(ctx context.Context, n NewUser) (User, error) {
	if n.Role == "" {
		n.Role = RoleUser
	}
	return scanUser(s.pool.QueryRow(ctx, `INSERT INTO users (full_name, email, phone, role, password_hash)
		VALUES ($1, $2, $3, $4, $5) RETURNING `+userCols(""), n.FullName, n.Email, n.Phone, n.Role, n.PasswordHash))
}

func (s *Store) GetUser(ctx context.Context, id string) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `SELECT `+userCols("")+` FROM users WHERE id = $1`, id))
}

// UserByEmail trả user kèm password hash (rỗng = chưa đặt mật khẩu).
func (s *Store) UserByEmail(ctx context.Context, email string) (User, string, error) {
	var u User
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT `+userCols("")+`, password_hash FROM users WHERE lower(email) = lower($1)`, email).
		Scan(append(userTargets(&u), &hash)...)
	return u, hash, mapErr(err)
}

func (s *Store) PasswordHash(ctx context.Context, id string) (string, error) {
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, id).Scan(&hash)
	return hash, mapErr(err)
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userCols("")+` FROM users ORDER BY created_at, email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UserPatch: trường nil thì giữ nguyên.
type UserPatch struct {
	FullName, Email, Phone, Role *string
	Active                       *bool
}

func (s *Store) UpdateUser(ctx context.Context, id string, p UserPatch) (User, error) {
	var out User
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockAdmins(ctx, tx); err != nil {
			return err
		}
		cur, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols("")+` FROM users WHERE id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		losesAdmin := cur.Role == RoleAdmin && cur.Active &&
			((p.Role != nil && *p.Role != RoleAdmin) || (p.Active != nil && !*p.Active))
		if losesAdmin {
			if err := ensureOtherAdmin(ctx, tx, id); err != nil {
				return err
			}
		}
		out, err = scanUser(tx.QueryRow(ctx, `UPDATE users SET
				full_name = COALESCE($2, full_name),
				email     = COALESCE($3, email),
				phone     = COALESCE($4, phone),
				role      = COALESCE($5, role),
				active    = COALESCE($6, active),
				updated_at = NOW()
			WHERE id = $1 RETURNING `+userCols(""), id, p.FullName, p.Email, p.Phone, p.Role, p.Active))
		return err
	})
	return out, mapErr(err)
}

func (s *Store) SetPassword(ctx context.Context, id, hash string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = NOW() WHERE id = $1`, id, hash)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUser xoá user; thẻ của họ quay về trạng thái pending, lịch sử ra vào được giữ.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return mapErr(s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockAdmins(ctx, tx); err != nil {
			return err
		}
		var role string
		var active bool
		if err := tx.QueryRow(ctx, `SELECT role, active FROM users WHERE id = $1 FOR UPDATE`, id).Scan(&role, &active); err != nil {
			return mapErr(err)
		}
		if role == RoleAdmin && active {
			if err := ensureOtherAdmin(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE cards SET user_id = NULL, status = 'pending', assigned_at = NULL WHERE user_id = $1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		return err
	}))
}

// lockAdmins khoá mọi admin đang hoạt động theo thứ tự id, trước khi khoá user đích.
// Hai admin cùng lúc hạ quyền nhau sẽ xếp hàng thay vì deadlock.
func lockAdmins(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE role = 'admin' AND active ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}

func ensureOtherAdmin(ctx context.Context, tx pgx.Tx, exceptID string) error {
	var n int
	err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM (
		SELECT id FROM users WHERE role = 'admin' AND active AND id <> $1 FOR UPDATE
	) a`, exceptID).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

// EnsureAdmin tạo admin đầu tiên khi DB chưa có admin nào đang hoạt động.
// Email đã tồn tại thì nâng user đó lên admin (giữ mật khẩu cũ nếu đã có).
func (s *Store) EnsureAdmin(ctx context.Context, fullName, email, hash string) (bool, error) {
	created := false
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE role = 'admin' AND active)`).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE users SET role = 'admin', active = TRUE,
			password_hash = CASE WHEN password_hash = '' THEN $2 ELSE password_hash END, updated_at = NOW()
			WHERE lower(email) = lower($1)`, email, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO users (full_name, email, role, password_hash) VALUES ($1, $2, 'admin', $3)`,
				fullName, email, hash); err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	return created, mapErr(err)
}
