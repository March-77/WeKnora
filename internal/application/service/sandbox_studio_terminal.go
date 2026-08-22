package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

var (
	ErrSandboxStudioTerminalNotFound = errors.New("sandbox studio: terminal not found")
	ErrSandboxStudioTerminalLimit    = errors.New("sandbox studio: terminal concurrency limit reached")
	ErrSandboxStudioTerminalExited   = errors.New("sandbox studio: terminal exited")
)

const (
	SandboxStudioFrameOpen      = "open"
	SandboxStudioFrameStdout    = "stdout"
	SandboxStudioFrameStderr    = "stderr"
	SandboxStudioFrameExit      = "exit"
	SandboxStudioFrameHeartbeat = "heartbeat"
	SandboxStudioFrameError     = "error"
	SandboxStudioFrameExecution = "execution"
)

// SandboxStudioFrame is the server-to-client protocol. Data is a byte slice so
// encoding/json serializes it as base64, preserving arbitrary PTY bytes without
// asking UTF-8 decoders to accept partial escape sequences.
type SandboxStudioFrame struct {
	Type       string                 `json:"type"`
	TenantID   uint64                 `json:"tenant_id"`
	SessionID  string                 `json:"session_id"`
	TerminalID string                 `json:"terminal_id"`
	Sequence   uint64                 `json:"seq"`
	Data       []byte                 `json:"data,omitempty"`
	Backend    sandbox.SandboxType    `json:"backend,omitempty"`
	ProviderID string                 `json:"provider_id,omitempty"`
	ExitCode   *int                   `json:"exit_code,omitempty"`
	Signal     sandbox.TerminalSignal `json:"signal,omitempty"`
	Reason     string                 `json:"reason,omitempty"`
	Error      string                 `json:"error,omitempty"`
	Timestamp  time.Time              `json:"timestamp"`
}

type SandboxStudioTerminalOpenRequest struct {
	Cols    uint32            `json:"cols"`
	Rows    uint32            `json:"rows"`
	WorkDir string            `json:"work_dir,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	LastSeq uint64            `json:"last_seq,omitempty"`
}

// SandboxStudioTerminalSubscription exposes a replay prefix followed by live
// frames. Truncated tells the client that last_seq predates the bounded ring and
// a visible "older output unavailable" marker should be shown.
type SandboxStudioTerminalSubscription struct {
	TerminalID string
	Replay     []SandboxStudioFrame
	Events     <-chan SandboxStudioFrame
	Done       <-chan struct{}
	Truncated  bool
	close      func()
	once       sync.Once
}

func (s *SandboxStudioTerminalSubscription) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.close != nil {
			s.close()
		}
	})
}

type sandboxStudioTerminalRegistry struct {
	service *SandboxStudioService
	limits  SandboxStudioLimits

	mu      sync.RWMutex
	items   map[string]*sandboxStudioTerminal
	opening map[string]int
	active  map[string]int
}

type sandboxStudioTerminal struct {
	registry   *sandboxStudioTerminalRegistry
	id         string
	tenantID   uint64
	userID     string
	role       types.TenantRole
	sessionID  string
	configID   string
	backend    sandbox.SandboxType
	providerID string
	manager    sandbox.SessionTerminalManager
	resource   sandbox.SessionResourceMonitor
	stream     sandbox.TerminalStream
	startedAt  time.Time
	limits     SandboxStudioLimits

	mu                sync.Mutex
	seq               uint64
	ring              []SandboxStudioFrame
	ringBytes         int
	subscribers       map[uint64]chan SandboxStudioFrame
	nextSubscriberID  uint64
	lastActivity      time.Time
	detachedAt        time.Time
	exited            bool
	exit              sandbox.TerminalExit
	terminationReason string
	peakCPUTimeMillis int64
	peakMemoryBytes   int64
	peakDiskBytes     int64
	markerCarry       []byte
	inputLine         []byte
	commands          []*sandboxStudioCommand
	done              chan struct{}
	finishOnce        sync.Once
	terminateOnce     sync.Once
}

type sandboxStudioCommand struct {
	digest  string
	summary string
	started time.Time
}

func newSandboxStudioTerminalRegistry(
	service *SandboxStudioService, limits SandboxStudioLimits,
) *sandboxStudioTerminalRegistry {
	return &sandboxStudioTerminalRegistry{
		service: service, limits: limits,
		items:   make(map[string]*sandboxStudioTerminal),
		opening: make(map[string]int), active: make(map[string]int),
	}
}

func sandboxStudioTerminalKey(tenantID uint64, sessionID string) string {
	return fmt.Sprintf("%d:%s", tenantID, sessionID)
}

func (s *SandboxStudioService) OpenTerminal(
	ctx context.Context,
	ticket SandboxStudioTicket,
	req SandboxStudioTerminalOpenRequest,
) (*SandboxStudioTerminalSubscription, error) {
	if err := validateSandboxStudioTicketIdentity(ctx, ticket); err != nil {
		return nil, err
	}
	r, err := s.resolve(ctx, ticket.SessionID, "", true)
	if err != nil {
		return nil, err
	}
	if r.terminal == nil {
		return nil, ErrSandboxStudioTerminalUnsupported
	}
	return s.terminals.open(ctx, ticket, r, req)
}

func (s *SandboxStudioService) AttachTerminal(
	ctx context.Context,
	ticket SandboxStudioTicket,
	terminalID string,
	afterSeq uint64,
) (*SandboxStudioTerminalSubscription, error) {
	if err := validateSandboxStudioTicketIdentity(ctx, ticket); err != nil {
		return nil, err
	}
	if ticket.TerminalID != "" && ticket.TerminalID != terminalID {
		return nil, ErrSandboxStudioTerminalNotFound
	}
	return s.terminals.subscribe(ticket, terminalID, afterSeq)
}

func (s *SandboxStudioService) SendTerminalInput(
	ctx context.Context, ticket SandboxStudioTicket, terminalID string, data []byte,
) error {
	if err := validateSandboxStudioTicketIdentity(ctx, ticket); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if len(data) > 64<<10 {
		return fmt.Errorf("sandbox studio: stdin frame too large")
	}
	t, err := s.terminals.authorized(ticket, terminalID)
	if err != nil {
		return err
	}
	if err := t.manager.SendSessionPTYInput(ctx, t.sessionID, t.providerID, data); err != nil {
		return err
	}
	t.recordInput(data)
	t.touch()
	return nil
}

func (s *SandboxStudioService) ResizeTerminal(
	ctx context.Context, ticket SandboxStudioTicket, terminalID string, cols, rows uint32,
) error {
	if err := validateSandboxStudioTicketIdentity(ctx, ticket); err != nil {
		return err
	}
	if cols < 2 || rows < 2 || cols > 1000 || rows > 1000 {
		return fmt.Errorf("sandbox studio: invalid terminal dimensions")
	}
	t, err := s.terminals.authorized(ticket, terminalID)
	if err != nil {
		return err
	}
	if err := t.manager.ResizeSessionPTY(ctx, t.sessionID, t.providerID, cols, rows); err != nil {
		return err
	}
	t.touch()
	return nil
}

func (s *SandboxStudioService) SignalTerminal(
	ctx context.Context, ticket SandboxStudioTicket, terminalID string, signal sandbox.TerminalSignal,
) error {
	if err := validateSandboxStudioTicketIdentity(ctx, ticket); err != nil {
		return err
	}
	t, err := s.terminals.authorized(ticket, terminalID)
	if err != nil {
		return err
	}
	switch signal {
	case sandbox.TerminalSignalInterrupt:
		if err := t.manager.SignalSessionPTY(ctx, t.sessionID, t.providerID, signal); err != nil {
			return err
		}
		t.touch()
		return nil
	case sandbox.TerminalSignalTerminate:
		t.terminate("user_terminated")
		return nil
	case sandbox.TerminalSignalKill:
		t.setTerminationReason("user_killed")
		return t.manager.SignalSessionPTY(ctx, t.sessionID, t.providerID, signal)
	default:
		return fmt.Errorf("sandbox studio: unsupported signal %q", signal)
	}
}

func (s *SandboxStudioService) SubscribeExecutions(
	ticket SandboxStudioTicket, afterSeq uint64,
) *sandbox.ExecutionSubscription {
	if s == nil || s.executionHub == nil {
		return nil
	}
	return s.executionHub.Subscribe(ticket.TenantID, ticket.SessionID, afterSeq, 128)
}

// ContextFromSandboxStudioTicket reconstructs only the identity facts captured
// by the authenticated ticket issuer. It never restores authorization headers
// or arbitrary request values.
func ContextFromSandboxStudioTicket(parent context.Context, ticket SandboxStudioTicket) context.Context {
	ctx := context.WithValue(parent, types.TenantIDContextKey, ticket.TenantID)
	ctx = context.WithValue(ctx, types.UserIDContextKey, ticket.UserID)
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, ticket.Role)
	if ticket.Principal.Valid() {
		ctx = types.WithPrincipal(ctx, ticket.Principal)
	}
	return types.WithSessionID(ctx, ticket.SessionID)
}

func validateSandboxStudioTicketIdentity(ctx context.Context, ticket SandboxStudioTicket) error {
	tenantID, ok := types.TenantIDFromContext(ctx)
	userID, userOK := types.UserIDFromContext(ctx)
	if !ok || !userOK || tenantID != ticket.TenantID || userID != ticket.UserID ||
		ticket.SessionID == "" {
		return ErrSandboxStudioIdentityMissing
	}
	return nil
}

func (r *sandboxStudioTerminalRegistry) open(
	ctx context.Context,
	ticket SandboxStudioTicket,
	resolved sandboxStudioResolved,
	req SandboxStudioTerminalOpenRequest,
) (*SandboxStudioTerminalSubscription, error) {
	key := sandboxStudioTerminalKey(ticket.TenantID, ticket.SessionID)
	r.mu.Lock()
	if r.active[key]+r.opening[key] >= resolved.limits.MaxConcurrentTerminals {
		r.mu.Unlock()
		return nil, ErrSandboxStudioTerminalLimit
	}
	r.opening[key]++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.opening[key]--
		r.mu.Unlock()
	}()

	if req.Cols < 2 || req.Cols > 1000 {
		req.Cols = 120
	}
	if req.Rows < 2 || req.Rows > 1000 {
		req.Rows = 32
	}
	workDir := strings.TrimSpace(req.WorkDir)
	if workDir == "" {
		workDir = sandbox.SessionOutputRoot
	}
	resolvedWorkDir, err := ResolveSandboxStudioPath(workDir, true)
	if err != nil {
		return nil, err
	}
	env := sanitizeTerminalEnvironment(req.Env)
	// Bash executes PROMPT_COMMAND immediately before every prompt. The marker
	// is stripped server-side and ties a submitted command to its exit status.
	// Images whose login profile replaces PROMPT_COMMAND still retain start and
	// terminal-exit audit rows; they simply report unknown per-command status.
	env["PROMPT_COMMAND"] = `__weknora_ec=$?; printf '\033]777;weknora-exit=%s\007' "$__weknora_ec"`

	stream, err := resolved.terminal.OpenSessionPTY(ctx, ticket.SessionID, sandbox.OpenPTYRequest{
		Cols: req.Cols, Rows: req.Rows, WorkDir: resolvedWorkDir,
		User: sandbox.DefaultSandboxExecUser, Env: env,
		Timeout: resolved.limits.MaxRuntime + resolved.limits.SignalGrace + time.Minute,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	t := &sandboxStudioTerminal{
		registry: r, id: uuid.NewString(), tenantID: ticket.TenantID,
		userID: ticket.UserID, role: ticket.Role, sessionID: ticket.SessionID,
		configID: resolved.configID, backend: resolved.manager.GetType(),
		providerID: stream.ProviderID(), manager: resolved.terminal, resource: resolved.resource, stream: stream,
		startedAt: now, lastActivity: now, limits: resolved.limits,
		subscribers: make(map[uint64]chan SandboxStudioFrame), done: make(chan struct{}),
	}
	r.mu.Lock()
	r.items[t.id] = t
	r.active[key]++
	r.mu.Unlock()
	t.publish(SandboxStudioFrame{Type: SandboxStudioFrameOpen, Backend: t.backend, ProviderID: t.providerID})
	t.auditTerminal(types.AuditActionSandboxTerminalOpened, types.AuditOutcomeSuccess, map[string]any{
		"backend": t.backend, "provider_terminal_id": t.providerID,
		"cols": req.Cols, "rows": req.Rows,
	})
	sub, err := r.subscribe(ticket, t.id, req.LastSeq)
	if err != nil {
		t.terminate("open_failed")
		return nil, err
	}
	go t.consumeStream(stream, 0)
	go t.watchdog()
	return sub, nil
}

func sanitizeTerminalEnvironment(input map[string]string) map[string]string {
	result := map[string]string{
		"TERM": "xterm-256color", "LANG": "C.UTF-8", "LC_ALL": "C.UTF-8",
	}
	for key, value := range input {
		key = strings.TrimSpace(key)
		if key == "" || len(key) > 128 || len(value) > 4096 ||
			strings.ContainsAny(key, "=\x00\r\n") || strings.ContainsRune(value, 0) {
			continue
		}
		allowed := true
		for i, ch := range key {
			if !((ch >= 'A' && ch <= 'Z') || ch == '_' || (i > 0 && ch >= '0' && ch <= '9')) {
				allowed = false
				break
			}
		}
		if allowed && key != "PROMPT_COMMAND" && key != "BASH_ENV" && key != "ENV" {
			result[key] = value
		}
	}
	return result
}

func (r *sandboxStudioTerminalRegistry) authorized(
	ticket SandboxStudioTicket, terminalID string,
) (*sandboxStudioTerminal, error) {
	r.mu.RLock()
	t := r.items[strings.TrimSpace(terminalID)]
	r.mu.RUnlock()
	if t == nil || t.tenantID != ticket.TenantID || t.sessionID != ticket.SessionID ||
		(ticket.TerminalID != "" && ticket.TerminalID != t.id) {
		return nil, ErrSandboxStudioTerminalNotFound
	}
	t.mu.Lock()
	exited := t.exited
	t.mu.Unlock()
	if exited {
		return nil, ErrSandboxStudioTerminalExited
	}
	return t, nil
}

func (r *sandboxStudioTerminalRegistry) subscribe(
	ticket SandboxStudioTicket, terminalID string, afterSeq uint64,
) (*SandboxStudioTerminalSubscription, error) {
	r.mu.RLock()
	t := r.items[strings.TrimSpace(terminalID)]
	r.mu.RUnlock()
	if t == nil || t.tenantID != ticket.TenantID || t.sessionID != ticket.SessionID ||
		(ticket.TerminalID != "" && ticket.TerminalID != t.id) {
		return nil, ErrSandboxStudioTerminalNotFound
	}

	t.mu.Lock()
	t.nextSubscriberID++
	subscriberID := t.nextSubscriberID
	ch := make(chan SandboxStudioFrame, 128)
	t.subscribers[subscriberID] = ch
	t.detachedAt = time.Time{}
	replay := make([]SandboxStudioFrame, 0, len(t.ring))
	truncated := false
	if len(t.ring) > 0 && afterSeq+1 < t.ring[0].Sequence {
		truncated = true
	}
	for _, frame := range t.ring {
		if frame.Sequence > afterSeq {
			replay = append(replay, frame)
		}
	}
	t.mu.Unlock()
	return &SandboxStudioTerminalSubscription{
		TerminalID: t.id, Replay: replay, Events: ch, Done: t.done, Truncated: truncated,
		close: func() { t.unsubscribe(subscriberID) },
	}, nil
}

func (t *sandboxStudioTerminal) unsubscribe(id uint64) {
	t.mu.Lock()
	delete(t.subscribers, id)
	if len(t.subscribers) == 0 && !t.exited {
		t.detachedAt = time.Now()
	}
	t.mu.Unlock()
}

func (t *sandboxStudioTerminal) publish(frame SandboxStudioFrame) SandboxStudioFrame {
	t.mu.Lock()
	t.seq++
	frame.TenantID = t.tenantID
	frame.SessionID = t.sessionID
	frame.TerminalID = t.id
	frame.Sequence = t.seq
	if frame.Timestamp.IsZero() {
		frame.Timestamp = time.Now()
	}
	frameBytes := len(frame.Data) + len(frame.Error) + len(frame.Reason) + 128
	t.ring = append(t.ring, frame)
	t.ringBytes += frameBytes
	for len(t.ring) > 1 && t.ringBytes > t.limits.OutputRingBytes {
		old := t.ring[0]
		t.ring = t.ring[1:]
		t.ringBytes -= len(old.Data) + len(old.Error) + len(old.Reason) + 128
	}
	disconnectedSlowSubscriber := false
	for id, subscriber := range t.subscribers {
		select {
		case subscriber <- frame:
		default:
			// Disconnect a slow viewer instead of silently dropping a frame while
			// leaving its socket alive. The client reconnects with last_seq and
			// replays this frame from the ring. Never back-pressure the provider
			// output reader.
			close(subscriber)
			delete(t.subscribers, id)
			disconnectedSlowSubscriber = true
		}
	}
	if disconnectedSlowSubscriber && len(t.subscribers) == 0 && !t.exited {
		t.detachedAt = time.Now()
	}
	t.mu.Unlock()
	return frame
}

func (t *sandboxStudioTerminal) consumeStream(stream sandbox.TerminalStream, reconnectAttempt int) {
	output := stream.Output()
	exits := stream.Exit()
	for {
		select {
		case data, ok := <-output:
			if !ok {
				// Disable the closed case so it cannot spin while Exit follows.
				output = nil
				continue
			}
			t.touch()
			clean, exits := t.stripCommandMarkers(data)
			for _, exitCode := range exits {
				t.finishNextCommand(exitCode, "")
			}
			if len(clean) > 0 {
				t.publish(SandboxStudioFrame{Type: SandboxStudioFrameStdout, Data: clean})
			}
		case exit, ok := <-exits:
			if !ok {
				exit = sandbox.TerminalExit{Error: "terminal stream closed", ExitedAt: time.Now()}
			}
			if exit.Error != "" && reconnectAttempt < 3 && !t.isTerminating() {
				delay := time.Duration(1<<reconnectAttempt) * 250 * time.Millisecond
				t.publish(SandboxStudioFrame{Type: SandboxStudioFrameHeartbeat, Reason: "reattaching"})
				timer := time.NewTimer(delay)
				select {
				case <-timer.C:
				case <-t.done:
					timer.Stop()
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				reconnected, err := t.manager.AttachSessionPTY(ctx, t.sessionID, t.providerID, t.limits.MaxRuntime)
				cancel()
				if err == nil {
					t.mu.Lock()
					t.stream = reconnected
					t.mu.Unlock()
					t.consumeStream(reconnected, reconnectAttempt+1)
					return
				}
			}
			t.finish(exit)
			return
		case <-t.done:
			return
		}
	}
}

func (t *sandboxStudioTerminal) watchdog() {
	interval := time.Second
	if t.limits.IdleTimeout < 5*time.Second {
		interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	lastResourceSample := time.Time{}
	for {
		select {
		case now := <-ticker.C:
			t.mu.Lock()
			idle := now.Sub(t.lastActivity)
			runtime := now.Sub(t.startedAt)
			detached := !t.detachedAt.IsZero() && now.Sub(t.detachedAt) >= t.limits.ReconnectLease
			exited := t.exited
			t.mu.Unlock()
			if exited {
				return
			}
			if t.resource != nil && (lastResourceSample.IsZero() || now.Sub(lastResourceSample) >= 2*time.Second) {
				lastResourceSample = now
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				usage, sampleErr := t.resource.SampleSessionResources(ctx, t.sessionID)
				cancel()
				if sampleErr == nil {
					t.recordResourceUsage(usage)
					if reason := sandboxStudioResourceLimitReason(usage, t.limits); reason != "" {
						t.terminate(reason)
					}
				}
			}
			switch {
			case runtime >= t.limits.MaxRuntime:
				t.terminate("max_runtime")
			case idle >= t.limits.IdleTimeout:
				t.terminate("idle_timeout")
			case detached:
				t.terminate("reconnect_lease_expired")
			}
		case <-t.done:
			return
		}
	}
}

func sandboxStudioResourceLimitReason(
	usage sandbox.SessionResourceUsage, limits SandboxStudioLimits,
) string {
	switch {
	case usage.CPUTimeMillis >= limits.MaxCPUTimeMillis:
		return "cpu_limit"
	case usage.MemoryBytes >= limits.MaxMemoryBytes:
		return "memory_limit"
	case usage.DiskBytes >= limits.MaxDiskBytes:
		return "disk_limit"
	default:
		return ""
	}
}

func (t *sandboxStudioTerminal) recordResourceUsage(usage sandbox.SessionResourceUsage) {
	t.mu.Lock()
	if usage.CPUTimeMillis > t.peakCPUTimeMillis {
		t.peakCPUTimeMillis = usage.CPUTimeMillis
	}
	if usage.MemoryBytes > t.peakMemoryBytes {
		t.peakMemoryBytes = usage.MemoryBytes
	}
	if usage.DiskBytes > t.peakDiskBytes {
		t.peakDiskBytes = usage.DiskBytes
	}
	t.mu.Unlock()
}

func (t *sandboxStudioTerminal) resourcePeaks() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return map[string]any{
		"peak_cpu_time_ms":  t.peakCPUTimeMillis,
		"peak_memory_bytes": t.peakMemoryBytes,
		"peak_disk_bytes":   t.peakDiskBytes,
	}
}

func (t *sandboxStudioTerminal) touch() {
	t.mu.Lock()
	if !t.exited {
		t.lastActivity = time.Now()
	}
	t.mu.Unlock()
}

func (t *sandboxStudioTerminal) setTerminationReason(reason string) {
	t.mu.Lock()
	if t.terminationReason == "" {
		t.terminationReason = reason
	}
	t.mu.Unlock()
}

func (t *sandboxStudioTerminal) isTerminating() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.terminationReason != ""
}

func (t *sandboxStudioTerminal) terminate(reason string) {
	t.terminateOnce.Do(func() {
		t.setTerminationReason(reason)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), t.limits.SignalGrace)
			err := t.manager.SignalSessionPTY(ctx, t.sessionID, t.providerID, sandbox.TerminalSignalTerminate)
			cancel()
			if err == nil {
				timer := time.NewTimer(t.limits.SignalGrace)
				select {
				case <-timer.C:
				case <-t.done:
					timer.Stop()
					return
				}
			}
			killCtx, killCancel := context.WithTimeout(context.Background(), 5*time.Second)
			killErr := t.manager.SignalSessionPTY(killCtx, t.sessionID, t.providerID, sandbox.TerminalSignalKill)
			killCancel()
			if killErr != nil {
				t.finish(sandbox.TerminalExit{
					Signal: sandbox.TerminalSignalKill, Error: killErr.Error(), ExitedAt: time.Now(),
				})
			}
		}()
	})
}

func (t *sandboxStudioTerminal) finish(exit sandbox.TerminalExit) {
	t.finishOnce.Do(func() {
		if exit.ExitedAt.IsZero() {
			exit.ExitedAt = time.Now()
		}
		t.mu.Lock()
		t.exited = true
		t.exit = exit
		reason := t.terminationReason
		t.mu.Unlock()
		t.finishAllCommands(exit.ExitCode, reason)
		code := exit.ExitCode
		t.publish(SandboxStudioFrame{
			Type: SandboxStudioFrameExit, ExitCode: &code, Signal: exit.Signal,
			Reason: reason, Error: exit.Error,
		})
		details := map[string]any{
			"backend": t.backend, "provider_terminal_id": t.providerID,
			"exit_code": exit.ExitCode, "signal": exit.Signal, "reason": reason,
			"duration_ms": exit.ExitedAt.Sub(t.startedAt).Milliseconds(),
		}
		for key, value := range t.resourcePeaks() {
			details[key] = value
		}
		t.auditTerminal(types.AuditActionSandboxTerminalExited, terminalOutcome(exit, reason), details)
		close(t.done)
		_ = t.stream.Disconnect()
		key := sandboxStudioTerminalKey(t.tenantID, t.sessionID)
		t.registry.mu.Lock()
		if t.registry.active[key] > 0 {
			t.registry.active[key]--
		}
		t.registry.mu.Unlock()
		go func() {
			timer := time.NewTimer(t.limits.ReconnectLease)
			defer timer.Stop()
			<-timer.C
			t.registry.mu.Lock()
			if t.registry.items[t.id] == t {
				delete(t.registry.items, t.id)
			}
			t.registry.mu.Unlock()
		}()
	})
}

func terminalOutcome(exit sandbox.TerminalExit, reason string) types.AuditOutcome {
	if reason == "user_terminated" || reason == "user_killed" {
		return types.AuditOutcomeCanceled
	}
	if exit.ExitCode == 0 && exit.Error == "" && reason == "" {
		return types.AuditOutcomeSuccess
	}
	return types.AuditOutcomeFailed
}

var (
	studioSecretPattern       = regexp.MustCompile(`(?i)(--?(?:password|passwd|token|api[-_]?key|secret)(?:=|\s+)|(?:password|passwd|token|api[-_]?key|secret)=)([^\s]+)`)
	studioHeaderSecretPattern = regexp.MustCompile(`(?i)((?:authorization\s*:\s*(?:bearer|basic)|proxy-authorization\s*:\s*(?:bearer|basic)|cookie\s*:|set-cookie\s*:|bearer)\s+)([^\s'\"]+)`)
)

func redactSandboxStudioCommand(raw string) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	clean = studioSecretPattern.ReplaceAllString(clean, "$1[REDACTED]")
	clean = studioHeaderSecretPattern.ReplaceAllString(clean, "$1[REDACTED]")
	if len(clean) > 160 {
		clean = clean[:160] + "…"
	}
	return clean
}

func (t *sandboxStudioTerminal) recordInput(data []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, b := range data {
		switch b {
		case '\r', '\n':
			raw := strings.TrimSpace(string(t.inputLine))
			t.inputLine = t.inputLine[:0]
			if raw == "" {
				continue
			}
			digestBytes := sha256.Sum256([]byte(raw))
			command := &sandboxStudioCommand{
				digest: hex.EncodeToString(digestBytes[:]), summary: redactSandboxStudioCommand(raw),
				started: time.Now(),
			}
			t.commands = append(t.commands, command)
			go t.auditCommandStarted(command)
		case 0x08, 0x7f:
			if len(t.inputLine) > 0 {
				_, size := utf8.DecodeLastRune(t.inputLine)
				if size < 1 {
					size = 1
				}
				t.inputLine = t.inputLine[:len(t.inputLine)-size]
			}
		case 0x15: // Ctrl-U
			t.inputLine = t.inputLine[:0]
		default:
			if (b >= 0x20 || b >= 0x80) && len(t.inputLine) < 16<<10 {
				t.inputLine = append(t.inputLine, b)
			}
		}
	}
}

var studioExitMarkerPrefix = []byte("\x1b]777;weknora-exit=")

func (t *sandboxStudioTerminal) stripCommandMarkers(data []byte) ([]byte, []int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	buf := append(append([]byte(nil), t.markerCarry...), data...)
	t.markerCarry = nil
	clean := make([]byte, 0, len(buf))
	exits := make([]int, 0, 1)
	for len(buf) > 0 {
		idx := bytes.Index(buf, studioExitMarkerPrefix)
		if idx < 0 {
			keep := longestMarkerPrefixSuffix(buf)
			clean = append(clean, buf[:len(buf)-keep]...)
			if keep > 0 {
				t.markerCarry = append(t.markerCarry, buf[len(buf)-keep:]...)
			}
			break
		}
		clean = append(clean, buf[:idx]...)
		marker := buf[idx+len(studioExitMarkerPrefix):]
		end := bytes.IndexByte(marker, '\a')
		if end < 0 {
			if len(buf)-idx <= 64 {
				t.markerCarry = append(t.markerCarry, buf[idx:]...)
			} else {
				clean = append(clean, buf[idx:]...)
			}
			break
		}
		if code, err := strconv.Atoi(string(marker[:end])); err == nil {
			exits = append(exits, code)
		}
		buf = marker[end+1:]
	}
	return clean, exits
}

func longestMarkerPrefixSuffix(data []byte) int {
	max := len(studioExitMarkerPrefix) - 1
	if len(data) < max {
		max = len(data)
	}
	for size := max; size > 0; size-- {
		if bytes.Equal(data[len(data)-size:], studioExitMarkerPrefix[:size]) {
			return size
		}
	}
	return 0
}

func (t *sandboxStudioTerminal) finishNextCommand(exitCode int, reason string) {
	t.mu.Lock()
	if len(t.commands) == 0 {
		t.mu.Unlock()
		return
	}
	command := t.commands[0]
	t.commands = t.commands[1:]
	t.mu.Unlock()
	t.auditCommandExited(command, exitCode, reason)
}

func (t *sandboxStudioTerminal) finishAllCommands(exitCode int, reason string) {
	t.mu.Lock()
	commands := append([]*sandboxStudioCommand(nil), t.commands...)
	t.commands = nil
	t.mu.Unlock()
	for _, command := range commands {
		t.auditCommandExited(command, exitCode, reason)
	}
}

func (t *sandboxStudioTerminal) auditCommandStarted(command *sandboxStudioCommand) {
	if command == nil {
		return
	}
	t.auditTerminal(types.AuditActionSandboxCommandStarted, types.AuditOutcomeAccepted, map[string]any{
		"backend": t.backend, "command_summary": command.summary,
		"command_sha256": command.digest, "started_at": command.started,
	})
}

func (t *sandboxStudioTerminal) auditCommandExited(command *sandboxStudioCommand, exitCode int, reason string) {
	if command == nil {
		return
	}
	outcome := types.AuditOutcomeSuccess
	if exitCode != 0 {
		outcome = types.AuditOutcomeFailed
	}
	if reason == "user_terminated" || reason == "user_killed" {
		outcome = types.AuditOutcomeCanceled
	}
	t.auditTerminal(types.AuditActionSandboxCommandExited, outcome, map[string]any{
		"backend": t.backend, "command_summary": command.summary,
		"command_sha256": command.digest, "exit_code": exitCode, "reason": reason,
		"duration_ms":    time.Since(command.started).Milliseconds(),
		"resource_peaks": t.resourcePeaks(),
	})
}

func (t *sandboxStudioTerminal) auditTerminal(
	action types.AuditAction, outcome types.AuditOutcome, details map[string]any,
) {
	service := t.registry.service
	if service == nil || service.audit == nil {
		return
	}
	if details == nil {
		details = make(map[string]any)
	}
	details["terminal_id"] = t.id
	encoded, _ := json.Marshal(details)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = service.audit.Log(ctx, &types.AuditLog{
		TenantID: t.tenantID, ActorUserID: t.userID, ActorRole: string(t.role),
		Action: action, ScopeType: "session", ScopeID: t.sessionID,
		TargetType: "sandbox_terminal", TargetID: t.id,
		Outcome: outcome, Details: types.JSON(encoded),
	})
}
