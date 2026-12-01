package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Card giống interface Card bên apps/server/src/card/CardStore.ts.
type Card struct {
	UID   string `json:"uid"`
	Email string `json:"email"`
}

// CardStore lưu danh sách thẻ trong một file JSON (đọc lại file mỗi lần gọi,
// giống JsonFileCardStore). mu tuần tự hoá các thao tác đọc-sửa-ghi.
type CardStore struct {
	path string
	mu   sync.Mutex

	// onChange (nếu có) nhận danh sách mới sau mỗi lần ghi, gọi khi còn giữ mu
	// để các sự kiện SSE luôn theo đúng thứ tự ghi file. Không được block.
	onChange func([]Card)
}

func newCardStore(path string) *CardStore {
	return &CardStore{path: path}
}

// read: file không tồn tại -> []; nội dung không phải mảng -> []; JSON hỏng -> lỗi.
func (s *CardStore) read() ([]Card, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []Card{}, nil
		}
		return nil, err
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	items, ok := parsed.([]any)
	if !ok {
		return []Card{}, nil
	}
	cards := make([]Card, 0, len(items))
	for _, item := range items {
		cards = append(cards, normalizeCard(item))
	}
	return cards, nil
}

// normalizeCard: chuỗi "UID" (định dạng cũ) -> {uid, email:""};
// object -> lấy uid/email nếu là chuỗi; còn lại -> thẻ rỗng.
func normalizeCard(v any) Card {
	switch c := v.(type) {
	case string:
		return Card{UID: c}
	case map[string]any:
		uid, _ := c["uid"].(string)
		email, _ := c["email"].(string)
		return Card{UID: uid, Email: email}
	default:
		return Card{}
	}
}

// write ghi giống JSON.stringify(cards, null, 2) (không có newline cuối).
// Ghi ra file tạm rồi rename để không bao giờ để lại file ghi dở.
func (s *CardStore) write(cards []Card) error {
	if cards == nil {
		cards = []Card{}
	}
	data, err := marshalJSON(cards, "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op sau khi rename thành công
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

// Add thêm thẻ mới (email rỗng). false nếu uid đã có.
func (s *CardStore) Add(uid string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cards, err := s.read()
	if err != nil {
		return false, err
	}
	for _, c := range cards {
		if c.UID == uid {
			return false, nil
		}
	}
	cards = append(cards, Card{UID: uid})
	if err := s.write(cards); err != nil {
		return false, err
	}
	s.changed(cards)
	return true, nil
}

// Find trả thẻ đầu tiên có uid này.
func (s *CardStore) Find(uid string) (*Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cards, err := s.read()
	if err != nil {
		return nil, err
	}
	for i := range cards {
		if cards[i].UID == uid {
			return &cards[i], nil
		}
	}
	return nil, nil
}

func (s *CardStore) Contains(uid string) (bool, error) {
	c, err := s.Find(uid)
	return c != nil, err
}

func (s *CardStore) List() ([]Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *CardStore) ReplaceAll(cards []Card) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(cards); err != nil {
		return err
	}
	s.changed(cards)
	return nil
}

func (s *CardStore) changed(cards []Card) {
	if s.onChange != nil {
		s.onChange(cards)
	}
}

// CardEventBus: phát danh sách thẻ mới cho các client SSE.
type CardEventBus struct {
	mu        sync.Mutex
	nextID    int
	listeners map[int]func([]Card)
}

func newCardEventBus() *CardEventBus {
	return &CardEventBus{listeners: map[int]func([]Card){}}
}

// Subscribe trả hàm huỷ đăng ký. listener phải không block.
func (b *CardEventBus) Subscribe(listener func([]Card)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextID
	b.nextID++
	b.listeners[id] = listener
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.listeners, id)
	}
}

func (b *CardEventBus) Publish(cards []Card) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.listeners {
		l(cards)
	}
}

// marshalJSON giống JSON.stringify: không escape <, >, & và không có newline cuối.
func marshalJSON(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
