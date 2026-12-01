package otp

import (
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIssueMatchesNodeContract(t *testing.T) {
	service := New()
	before := time.Now().UnixMilli()
	record, err := service.Issue("lock-1", "owner@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if record.DeviceID != "lock-1" || record.Email != "owner@example.test" {
		t.Fatalf("record identity: %+v", record)
	}
	if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(record.Code) {
		t.Fatalf("OTP format: %q", record.Code)
	}
	if record.ExpiresAt < before+300000 || record.ExpiresAt > time.Now().UnixMilli()+300000 {
		t.Fatalf("expected 5-minute TTL in epoch milliseconds: %d", record.ExpiresAt)
	}
}

func TestVerifyMatchesNodeLifecycle(t *testing.T) {
	cases := []struct {
		name         string
		prepare      func(*Service)
		device, code string
		want         bool
	}{
		{"unknown_device", func(*Service) {}, "missing", "012345", false},
		{"valid", func(s *Service) {
			s.records["lock"] = Record{Code: "012345", ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
		}, "lock", "012345", true},
		{"wrong_code", func(s *Service) {
			s.records["lock"] = Record{Code: "012345", ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
		}, "lock", "wrong", false},
		{"expired", func(s *Service) {
			s.records["lock"] = Record{Code: "012345", ExpiresAt: time.Now().Add(-time.Millisecond).UnixMilli()}
		}, "lock", "012345", false},
		{"expires_at_now", func(s *Service) { s.records["lock"] = Record{Code: "012345", ExpiresAt: time.Now().UnixMilli()} }, "lock", "012345", false},
		{"wrong_device", func(s *Service) {
			s.records["lock"] = Record{Code: "012345", ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
		}, "other", "012345", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			tc.prepare(s)
			if got := s.Verify(tc.device, tc.code); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestWrongCodeDoesNotConsumeOTP(t *testing.T) {
	s := New()
	record, err := s.Issue("lock", "a@b")
	if err != nil {
		t.Fatal(err)
	}
	if s.Verify("lock", "wrong") {
		t.Fatal("accepted wrong code")
	}
	if !s.Verify("lock", record.Code) {
		t.Fatal("wrong attempt consumed OTP")
	}
	if s.Verify("lock", record.Code) {
		t.Fatal("OTP could be reused")
	}
}

func TestReissueReplacesPreviousOTP(t *testing.T) {
	s := New()
	// A sentinel outside the generator's output avoids a random collision in this test.
	s.records["lock"] = Record{Code: "old-code", ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
	record, err := s.Issue("lock", "new@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if s.Verify("lock", "old-code") {
		t.Fatal("old code survived reissue")
	}
	if !s.Verify("lock", record.Code) {
		t.Fatal("replacement code rejected")
	}
}

func TestConcurrentVerifyConsumesExactlyOnce(t *testing.T) {
	s := New()
	record, err := s.Issue("lock", "a@b")
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.Verify("lock", record.Code) {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("accepted %d times", accepted.Load())
	}
}

func TestConcurrentDevicesStayIndependent(t *testing.T) {
	s := New()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprint(i)
			record, err := s.Issue(id, id+"@example.test")
			if err != nil {
				t.Error(err)
				return
			}
			if !s.Verify(id, record.Code) {
				t.Errorf("OTP rejected for device %s", id)
			}
		}(i)
	}
	wg.Wait()
}
