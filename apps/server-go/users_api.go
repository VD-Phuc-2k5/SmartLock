package main

import (
	"net/http"
	"net/mail"
	"strings"

	"smartlock/server-go/internal/store"
)

func normalizeEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return "", false
	}
	return s, true
}

func validRole(role string) bool { return role == store.RoleAdmin || role == store.RoleUser }

// GET /api/users
func (a *App) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := a.db.ListUsers(r.Context())
	if err != nil {
		storeError(w, err, "users")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Users []store.User `json:"users"`
	}{users})
}

// GET /api/users/{id}
func (a *App) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := a.db.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		storeError(w, err, "user")
		return
	}
	writeJSON(w, http.StatusOK, userResponse{u})
}

// POST /api/users {fullName, email, phone?, role?, password?}
// Không có password: user chưa đăng nhập được cho tới khi admin đặt mật khẩu.
func (a *App) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FullName string `json:"fullName"`
		Email    string `json:"email"`
		Phone    string `json:"phone"`
		Role     string `json:"role"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	n := store.NewUser{FullName: strings.TrimSpace(req.FullName), Phone: strings.TrimSpace(req.Phone), Role: req.Role}
	if n.FullName == "" {
		writeError(w, http.StatusBadRequest, "fullName is required")
		return
	}
	email, ok := normalizeEmail(req.Email)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid email")
		return
	}
	n.Email = email
	if n.Role == "" {
		n.Role = store.RoleUser
	}
	if !validRole(n.Role) {
		writeError(w, http.StatusBadRequest, "invalid role")
		return
	}
	if req.Password != "" {
		if !validPassword(req.Password) {
			writeError(w, http.StatusBadRequest, "password must be 8-72 characters")
			return
		}
		hash, err := hashPassword(req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		n.PasswordHash = hash
	}
	u, err := a.db.CreateUser(r.Context(), n)
	if err != nil {
		storeError(w, err, "user")
		return
	}
	writeJSON(w, http.StatusCreated, userResponse{u})
}

// PATCH /api/users/{id} {fullName?, email?, phone?, role?, active?}
func (a *App) updateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FullName *string `json:"fullName"`
		Email    *string `json:"email"`
		Phone    *string `json:"phone"`
		Role     *string `json:"role"`
		Active   *bool   `json:"active"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	p := store.UserPatch{Phone: req.Phone, Role: req.Role, Active: req.Active}
	if req.FullName != nil {
		name := strings.TrimSpace(*req.FullName)
		if name == "" {
			writeError(w, http.StatusBadRequest, "fullName is required")
			return
		}
		p.FullName = &name
	}
	if req.Email != nil {
		email, ok := normalizeEmail(*req.Email)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid email")
			return
		}
		p.Email = &email
	}
	if req.Role != nil && !validRole(*req.Role) {
		writeError(w, http.StatusBadRequest, "invalid role")
		return
	}
	id := r.PathValue("id")
	u, err := a.db.UpdateUser(r.Context(), id, p)
	if err != nil {
		storeError(w, err, "user")
		return
	}
	if !u.Active {
		if err := a.db.DeleteUserSessions(r.Context(), id, ""); err != nil {
			storeError(w, err, "session")
			return
		}
	}
	a.publishCards(r.Context()) // tên/email user hiện trong danh sách thẻ
	writeJSON(w, http.StatusOK, userResponse{u})
}

// DELETE /api/users/{id}: thẻ của user quay về chờ gán.
func (a *App) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := a.db.DeleteUser(r.Context(), r.PathValue("id")); err != nil {
		storeError(w, err, "user")
		return
	}
	a.publishCards(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/users/{id}/password {password}: admin đặt lại mật khẩu, user bị đăng xuất mọi nơi.
func (a *App) setUserPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validPassword(req.Password) {
		writeError(w, http.StatusBadRequest, "password must be 8-72 characters")
		return
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	id := r.PathValue("id")
	if err := a.db.SetPassword(r.Context(), id, hash); err != nil {
		storeError(w, err, "user")
		return
	}
	if err := a.db.DeleteUserSessions(r.Context(), id, ""); err != nil {
		storeError(w, err, "session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
