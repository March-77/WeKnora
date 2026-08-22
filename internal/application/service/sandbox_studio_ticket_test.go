package service

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func newTicketStoreForTest(now *time.Time) *SandboxStudioTicketStore {
	s := NewSandboxStudioTicketStore()
	s.now = func() time.Time { return *now }
	s.random = bytes.NewReader(bytes.Repeat([]byte{0x42}, sandboxStudioTicketBytes*4))
	return s
}

func TestSandboxStudioTicketIsOneUseAndIdentityBound(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 22, 8, 0, 0, 0, time.UTC)
	s := newTicketStoreForTest(&now)
	token, issued, err := s.Issue(SandboxStudioTicket{
		TenantID: 7, UserID: "u-1", Role: types.TenantRoleViewer,
		SessionID: "s-1", Origin: "HTTPS://Studio.Example/",
	})
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || issued.Origin != "https://studio.example" {
		t.Fatalf("unexpected issued ticket: token=%q ticket=%+v", token, issued)
	}
	got, err := s.Consume(token, "https://studio.example")
	if err != nil {
		t.Fatal(err)
	}
	if got.TenantID != 7 || got.UserID != "u-1" || got.SessionID != "s-1" {
		t.Fatalf("identity changed: %+v", got)
	}
	if _, err := s.Consume(token, "https://studio.example"); !errors.Is(err, ErrSandboxStudioTicketInvalid) {
		t.Fatalf("replay error = %v", err)
	}
}

func TestSandboxStudioTicketRejectsWrongOriginAndConsumesIt(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 22, 8, 0, 0, 0, time.UTC)
	s := newTicketStoreForTest(&now)
	token, _, err := s.Issue(SandboxStudioTicket{
		TenantID: 7, UserID: "u-1", SessionID: "s-1", Origin: "https://good.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Consume(token, "https://evil.example"); !errors.Is(err, ErrSandboxStudioOriginInvalid) {
		t.Fatalf("wrong-origin error = %v", err)
	}
	if _, err := s.Consume(token, "https://good.example"); !errors.Is(err, ErrSandboxStudioTicketInvalid) {
		t.Fatalf("ticket survived failed origin check: %v", err)
	}
}

func TestSandboxStudioTicketExpires(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 8, 22, 8, 0, 0, 0, time.UTC)
	s := newTicketStoreForTest(&now)
	token, _, err := s.Issue(SandboxStudioTicket{TenantID: 1, UserID: "u", SessionID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(defaultSandboxStudioTicketTTL)
	if _, err := s.Consume(token, ""); !errors.Is(err, ErrSandboxStudioTicketInvalid) {
		t.Fatalf("expiry error = %v", err)
	}
}

func TestNormalizeSandboxStudioOrigin(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"javascript:alert(1)", "https://ok.example/path", "https://u@ok.example", "https://ok.example?q=1",
	} {
		if _, err := NormalizeSandboxStudioOrigin(raw); !errors.Is(err, ErrSandboxStudioOriginInvalid) {
			t.Errorf("origin %q error = %v", raw, err)
		}
	}
}
