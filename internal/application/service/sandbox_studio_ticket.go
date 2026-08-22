package service

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	defaultSandboxStudioTicketTTL = 30 * time.Second
	sandboxStudioTicketBytes      = 32
)

var (
	ErrSandboxStudioTicketInvalid = errors.New("sandbox studio: invalid or expired ticket")
	ErrSandboxStudioOriginInvalid = errors.New("sandbox studio: invalid origin")
)

// SandboxStudioTicket is the authenticated identity snapshot carried across
// the browser WebSocket upgrade. It deliberately contains no bearer token or
// backend credential. Tokens are opaque, random, short-lived, and consumed
// atomically once, so they are capabilities rather than alternate sessions.
type SandboxStudioTicket struct {
	TenantID   uint64
	UserID     string
	Role       types.TenantRole
	Principal  types.Principal
	SessionID  string
	TerminalID string
	Origin     string
	ExpiresAt  time.Time
}

// SandboxStudioTicketStore owns one-use WebSocket tickets. It is process-local
// by design: the ticket response points at the issuing instance through the
// normal load-balancer stickiness window, while terminal reconnect state can
// be recovered independently. Deployments without sticky routing should use a
// Redis-backed implementation before enabling more than one API replica.
type SandboxStudioTicketStore struct {
	mu      sync.Mutex
	tickets map[string]SandboxStudioTicket
	ttl     time.Duration
	now     func() time.Time
	random  io.Reader
}

func NewSandboxStudioTicketStore() *SandboxStudioTicketStore {
	return &SandboxStudioTicketStore{
		tickets: make(map[string]SandboxStudioTicket),
		ttl:     defaultSandboxStudioTicketTTL,
		now:     time.Now,
		random:  rand.Reader,
	}
}

// NormalizeSandboxStudioOrigin accepts only a serialized HTTP(S) origin. It
// strips a trailing slash but refuses paths, queries, fragments and userinfo so
// an exact comparison at upgrade time is unambiguous.
func NormalizeSandboxStudioOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil // non-browser clients can omit Origin
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrSandboxStudioOriginInvalid
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}

func (s *SandboxStudioTicketStore) Issue(ticket SandboxStudioTicket) (string, SandboxStudioTicket, error) {
	if s == nil || ticket.TenantID == 0 || strings.TrimSpace(ticket.UserID) == "" ||
		strings.TrimSpace(ticket.SessionID) == "" {
		return "", SandboxStudioTicket{}, fmt.Errorf("%w: incomplete identity", ErrSandboxStudioTicketInvalid)
	}
	origin, err := NormalizeSandboxStudioOrigin(ticket.Origin)
	if err != nil {
		return "", SandboxStudioTicket{}, err
	}
	ticket.Origin = origin
	now := s.now()
	ttl := s.ttl
	if ttl <= 0 || ttl > time.Minute {
		ttl = defaultSandboxStudioTicketTTL
	}
	ticket.ExpiresAt = now.Add(ttl)

	buf := make([]byte, sandboxStudioTicketBytes)
	if _, err := io.ReadFull(s.random, buf); err != nil {
		return "", SandboxStudioTicket{}, fmt.Errorf("sandbox studio: generate ticket: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	// A collision is cryptographically negligible; failing closed is safer
	// than replacing an outstanding identity capability.
	if _, exists := s.tickets[token]; exists {
		return "", SandboxStudioTicket{}, fmt.Errorf("sandbox studio: ticket collision")
	}
	s.tickets[token] = ticket
	return token, ticket, nil
}

// Consume returns and deletes a ticket in one critical section. Even if the
// caller later fails the WebSocket handshake, replaying the URL cannot recover
// the authenticated identity.
func (s *SandboxStudioTicketStore) Consume(token, requestOrigin string) (SandboxStudioTicket, error) {
	if s == nil || strings.TrimSpace(token) == "" {
		return SandboxStudioTicket{}, ErrSandboxStudioTicketInvalid
	}
	origin, err := NormalizeSandboxStudioOrigin(requestOrigin)
	if err != nil {
		return SandboxStudioTicket{}, err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	ticket, ok := s.tickets[token]
	delete(s.tickets, token)
	s.pruneLocked(now)
	if !ok || !now.Before(ticket.ExpiresAt) {
		return SandboxStudioTicket{}, ErrSandboxStudioTicketInvalid
	}
	// A browser-issued ticket must return from exactly the same Origin. A CLI
	// ticket without Origin is accepted only when the upgrade also omits it.
	if ticket.Origin != origin {
		return SandboxStudioTicket{}, ErrSandboxStudioOriginInvalid
	}
	return ticket, nil
}

func (s *SandboxStudioTicketStore) pruneLocked(now time.Time) {
	for token, ticket := range s.tickets {
		if !now.Before(ticket.ExpiresAt) {
			delete(s.tickets, token)
		}
	}
}
