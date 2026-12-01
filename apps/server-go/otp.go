package main

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"math/big"
	"sync"
	"time"
)

// OTPRecord giống OtpRecord bên apps/server/src/otp/OtpStore.ts.
// ExpiresAt tính bằng millisecond (Unix epoch) như Date.now().
type OTPRecord struct {
	DeviceID  string
	Email     string
	Code      string
	ExpiresAt int64
}

// generateOTP: số ngẫu nhiên (crypto) trong [0, 10^length), thêm số 0 ở đầu.
func generateOTP(length int) (string, error) {
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(length)), nil)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*s", length, n.String()), nil
}

// OTPService: mỗi device chỉ giữ OTP mới nhất, hết hạn sau ttl, dùng một lần.
type OTPService struct {
	length int
	ttl    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	records map[string]OTPRecord
}

func newOTPService(length int, ttl time.Duration) *OTPService {
	return &OTPService{length: length, ttl: ttl, now: time.Now, records: map[string]OTPRecord{}}
}

func (s *OTPService) Issue(deviceID, email string) (OTPRecord, error) {
	code, err := generateOTP(s.length)
	if err != nil {
		return OTPRecord{}, err
	}
	rec := OTPRecord{
		DeviceID:  deviceID,
		Email:     email,
		Code:      code,
		ExpiresAt: s.now().UnixMilli() + s.ttl.Milliseconds(),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeExpiredLocked()
	s.records[deviceID] = rec
	return rec, nil
}

// Verify: đúng mã và chưa hết hạn -> true và xoá OTP. Sai mã thì OTP vẫn giữ.
func (s *OTPService) Verify(deviceID, code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[deviceID]
	if !ok {
		return false
	}
	if rec.ExpiresAt <= s.now().UnixMilli() {
		delete(s.records, deviceID)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(rec.Code), []byte(code)) != 1 {
		return false
	}
	delete(s.records, deviceID)
	return true
}

func (s *OTPService) removeExpiredLocked() {
	now := s.now().UnixMilli()
	for id, rec := range s.records {
		if rec.ExpiresAt <= now {
			delete(s.records, id)
		}
	}
}
