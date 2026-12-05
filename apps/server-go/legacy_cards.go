package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"strings"

	"smartlock/server-go/internal/store"
)

// importCardFile chuyển cards.json của server-go cũ (lưu thẻ bằng file) vào PostgreSQL
// một lần, rồi đổi tên file thành .imported để lần khởi động sau không import lại
// (thẻ admin đã xoá sẽ không sống lại). Không có file thì bỏ qua.
func importCardFile(ctx context.Context, db *store.Store, path string) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cards, err := parseLegacyCards(data)
	if err != nil {
		return err
	}
	added, err := db.ImportLegacyCards(ctx, cards)
	if err != nil {
		return err
	}
	if err := os.Rename(path, path+".imported"); err != nil {
		return err
	}
	log.Printf("[DB] imported %d/%d cards from %s", added, len(cards), path)
	return nil
}

// parseLegacyCards đọc định dạng của CardStore cũ: mảng gồm chuỗi "UID" hoặc {uid, email}.
func parseLegacyCards(data []byte) ([]store.LegacyCard, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		var any any
		if json.Unmarshal(data, &any) == nil {
			return nil, nil // không phải mảng: CardStore cũ coi như rỗng
		}
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]store.LegacyCard, 0, len(items))
	for _, raw := range items {
		var c struct {
			UID   any `json:"uid"`
			Email any `json:"email"`
		}
		var uid, email string
		if err := json.Unmarshal(raw, &uid); err != nil {
			if json.Unmarshal(raw, &c) != nil {
				continue
			}
			uid, _ = c.UID.(string)
			email, _ = c.Email.(string)
		}
		uid, email = strings.TrimSpace(uid), strings.TrimSpace(email)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		out = append(out, store.LegacyCard{UID: uid, Email: email})
	}
	return out, nil
}
