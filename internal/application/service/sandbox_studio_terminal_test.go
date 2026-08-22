package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type studioTerminalAuditCapture struct {
	mu      sync.Mutex
	entries []*types.AuditLog
}

func (a *studioTerminalAuditCapture) Log(_ context.Context, entry *types.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	copyOfEntry := *entry
	copyOfEntry.Details = append(types.JSON(nil), entry.Details...)
	a.entries = append(a.entries, &copyOfEntry)
	return nil
}

func (*studioTerminalAuditCapture) LogDenied(context.Context, *gin.Context, uint64, string, string, types.TenantRole) error {
	return nil
}

func (*studioTerminalAuditCapture) List(context.Context, uint64, *interfaces.AuditLogQuery) ([]*types.AuditLog, error) {
	return nil, nil
}

func (*studioTerminalAuditCapture) Purge(context.Context, int) (int64, error) { return 0, nil }

type studioWatchdogStream struct {
	output chan []byte
	exit   chan sandbox.TerminalExit
	done   chan struct{}
}

func newStudioWatchdogStream() *studioWatchdogStream {
	return &studioWatchdogStream{
		output: make(chan []byte), exit: make(chan sandbox.TerminalExit, 1), done: make(chan struct{}),
	}
}

func (*studioWatchdogStream) ProviderID() string                  { return "123" }
func (s *studioWatchdogStream) Output() <-chan []byte             { return s.output }
func (s *studioWatchdogStream) Exit() <-chan sandbox.TerminalExit { return s.exit }
func (s *studioWatchdogStream) Disconnect() error {
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	return nil
}

type studioWatchdogManager struct {
	mu      sync.Mutex
	signals []sandbox.TerminalSignal
	stream  *studioWatchdogStream
	usage   sandbox.SessionResourceUsage
}

func (*studioWatchdogManager) OpenSessionPTY(context.Context, string, sandbox.OpenPTYRequest) (sandbox.TerminalStream, error) {
	return nil, errors.New("not used")
}
func (*studioWatchdogManager) AttachSessionPTY(context.Context, string, string, time.Duration) (sandbox.TerminalStream, error) {
	return nil, errors.New("not used")
}
func (*studioWatchdogManager) SendSessionPTYInput(context.Context, string, string, []byte) error {
	return errors.New("not used")
}
func (*studioWatchdogManager) ResizeSessionPTY(context.Context, string, string, uint32, uint32) error {
	return errors.New("not used")
}
func (m *studioWatchdogManager) SignalSessionPTY(_ context.Context, _, _ string, signal sandbox.TerminalSignal) error {
	m.mu.Lock()
	m.signals = append(m.signals, signal)
	m.mu.Unlock()
	if signal == sandbox.TerminalSignalKill {
		m.stream.exit <- sandbox.TerminalExit{
			ExitCode: 137, Signal: sandbox.TerminalSignalKill, ExitedAt: time.Now(),
		}
	}
	return nil
}
func (m *studioWatchdogManager) SampleSessionResources(context.Context, string) (sandbox.SessionResourceUsage, error) {
	return m.usage, nil
}

func TestStripSandboxStudioCommandMarkersAcrossChunks(t *testing.T) {
	t.Parallel()
	terminal := &sandboxStudioTerminal{}
	clean, exits := terminal.stripCommandMarkers([]byte("hello\r\n\x1b]777;weknora-"))
	if got := string(clean); got != "hello\r\n" || len(exits) != 0 {
		t.Fatalf("first chunk clean=%q exits=%v", got, exits)
	}
	clean, exits = terminal.stripCommandMarkers([]byte("exit=17\a$ "))
	if got := string(clean); got != "$ " {
		t.Fatalf("second chunk clean=%q", got)
	}
	if len(exits) != 1 || exits[0] != 17 {
		t.Fatalf("exits=%v", exits)
	}
}

func TestRedactSandboxStudioCommandNeverPersistsSecrets(t *testing.T) {
	t.Parallel()
	raw := `curl --token hunter2 --api-key=abc PASSWORD=swordfish -H 'Authorization: Bearer jwt-value' -H 'Cookie: session=cookie-value' https://example.test`
	redacted := redactSandboxStudioCommand(raw)
	for _, secret := range []string{"hunter2", "abc", "swordfish", "jwt-value", "cookie-value"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("redacted command leaked %q: %q", secret, redacted)
		}
	}
	if strings.Count(redacted, "[REDACTED]") != 5 {
		t.Fatalf("redacted command=%q", redacted)
	}
}

func TestSanitizeTerminalEnvironmentBlocksShellHooks(t *testing.T) {
	t.Parallel()
	got := sanitizeTerminalEnvironment(map[string]string{
		"SAFE_NAME": "ok", "bad-name": "no", "PROMPT_COMMAND": "steal",
		"BASH_ENV": "/tmp/evil", "TOKEN\nX": "bad",
	})
	if got["SAFE_NAME"] != "ok" {
		t.Fatalf("safe environment missing: %#v", got)
	}
	for _, key := range []string{"bad-name", "PROMPT_COMMAND", "BASH_ENV", "TOKEN\nX"} {
		if _, exists := got[key]; exists {
			t.Fatalf("unsafe key %q survived: %#v", key, got)
		}
	}
}

func TestContextFromSandboxStudioTicketRestoresOnlyBoundIdentity(t *testing.T) {
	t.Parallel()
	ticket := SandboxStudioTicket{
		TenantID: 4, UserID: "u4", Role: types.TenantRoleAdmin,
		Principal: types.Principal{Type: types.PrincipalWebUser, ID: "u4"},
		SessionID: "s4",
	}
	ctx := ContextFromSandboxStudioTicket(context.Background(), ticket)
	if tenant, _ := types.TenantIDFromContext(ctx); tenant != 4 {
		t.Fatalf("tenant=%d", tenant)
	}
	if user, _ := types.UserIDFromContext(ctx); user != "u4" {
		t.Fatalf("user=%q", user)
	}
	if session, _ := types.SessionIDFromContext(ctx); session != "s4" {
		t.Fatalf("session=%q", session)
	}
	if err := validateSandboxStudioTicketIdentity(ctx, ticket); err != nil {
		t.Fatal(err)
	}
	wrong := context.WithValue(ctx, types.TenantIDContextKey, uint64(5))
	if err := validateSandboxStudioTicketIdentity(wrong, ticket); err == nil {
		t.Fatal("cross-tenant reconstructed context accepted")
	}
}

func TestSandboxStudioLimitsFollowTenantConfig(t *testing.T) {
	t.Parallel()
	config := &types.SandboxStudioConfig{
		Enabled: true, MaxConcurrentTerminals: 3, IdleTimeoutSec: 45,
		MaxRuntimeSec: 120, MaxFileSizeBytes: 1024, MaxTotalBytes: 4096,
		MaxFiles: 8, OutputRingBytes: 128 << 10,
		AllowedExtensions: []string{"PPTX", ".json"},
	}
	limits := sandboxStudioLimitsFromConfig(config)
	if limits.MaxConcurrentTerminals != 3 || limits.IdleTimeoutSeconds != 45 ||
		limits.MaxRuntimeSeconds != 120 || limits.MaxFileSizeBytes != 1024 ||
		limits.MaxWorkspaceBytes != 4096 || limits.MaxFiles != 8 ||
		limits.OutputRingBytes != 128<<10 {
		t.Fatalf("limits=%+v", limits)
	}
	if err := validateStudioExtension(limits, "/workspace/output/deck.PPTX"); err != nil {
		t.Fatal(err)
	}
	if err := validateStudioExtension(limits, "/workspace/output/run.sh"); err == nil {
		t.Fatal("disallowed extension accepted")
	}
	_ = sandbox.TerminalSignalInterrupt // keep the provider vocabulary in this contract test
}

func TestSandboxStudioResourceLimitReasons(t *testing.T) {
	t.Parallel()
	limits := DefaultSandboxStudioLimits()
	tests := []struct {
		name  string
		usage sandbox.SessionResourceUsage
		want  string
	}{
		{name: "under limits", usage: sandbox.SessionResourceUsage{}, want: ""},
		{name: "cpu", usage: sandbox.SessionResourceUsage{CPUTimeMillis: limits.MaxCPUTimeMillis}, want: "cpu_limit"},
		{name: "memory", usage: sandbox.SessionResourceUsage{MemoryBytes: limits.MaxMemoryBytes}, want: "memory_limit"},
		{name: "disk", usage: sandbox.SessionResourceUsage{DiskBytes: limits.MaxDiskBytes}, want: "disk_limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sandboxStudioResourceLimitReason(tt.usage, limits); got != tt.want {
				t.Fatalf("reason=%q want=%q", got, tt.want)
			}
		})
	}
}

func TestSandboxStudioSlowSubscriberIsDisconnectedForReplay(t *testing.T) {
	t.Parallel()
	terminal := &sandboxStudioTerminal{
		tenantID: 1, sessionID: "session", id: "terminal",
		limits: SandboxStudioLimits{OutputRingBytes: 64 << 10},
		subscribers: map[uint64]chan SandboxStudioFrame{
			1: make(chan SandboxStudioFrame, 1),
		},
	}
	terminal.publish(SandboxStudioFrame{Type: SandboxStudioFrameStdout, Data: []byte("first")})
	terminal.publish(SandboxStudioFrame{Type: SandboxStudioFrameStdout, Data: []byte("second")})
	if len(terminal.subscribers) != 0 {
		t.Fatalf("slow subscriber was not disconnected: %+v", terminal.subscribers)
	}
	channel := terminal.subscribers[1]
	if channel != nil {
		t.Fatal("disconnected subscriber remained registered")
	}
	if len(terminal.ring) != 2 || terminal.ring[1].Sequence != 2 {
		t.Fatalf("frames were not retained for replay: %+v", terminal.ring)
	}
}

func TestSandboxStudioTerminalAuthorizationRejectsCrossTenantAndSession(t *testing.T) {
	t.Parallel()
	terminal := &sandboxStudioTerminal{
		id: "logical-terminal", tenantID: 7, sessionID: "owned-session",
	}
	registry := &sandboxStudioTerminalRegistry{items: map[string]*sandboxStudioTerminal{
		terminal.id: terminal,
	}}
	if _, err := registry.authorized(SandboxStudioTicket{
		TenantID: 8, SessionID: terminal.sessionID,
	}, terminal.id); !errors.Is(err, ErrSandboxStudioTerminalNotFound) {
		t.Fatalf("cross-tenant terminal error = %v", err)
	}
	if _, err := registry.authorized(SandboxStudioTicket{
		TenantID: terminal.tenantID, SessionID: "other-session",
	}, terminal.id); !errors.Is(err, ErrSandboxStudioTerminalNotFound) {
		t.Fatalf("cross-session terminal error = %v", err)
	}
	if got, err := registry.authorized(SandboxStudioTicket{
		TenantID: terminal.tenantID, SessionID: terminal.sessionID,
	}, terminal.id); err != nil || got != terminal {
		t.Fatalf("owned terminal = %p, %v; want %p", got, err, terminal)
	}
}

func TestSandboxStudioWatchdogTerminatesAndAuditsExactReason(t *testing.T) {
	tests := []struct {
		name            string
		usage           sandbox.SessionResourceUsage
		startedAgo      time.Duration
		lastActivityAgo time.Duration
		wantReason      string
		wantPeakKey     string
		wantPeak        float64
	}{
		{name: "cpu", usage: sandbox.SessionResourceUsage{CPUTimeMillis: 1_001, MemoryBytes: 10, DiskBytes: 10}, wantReason: "cpu_limit", wantPeakKey: "peak_cpu_time_ms", wantPeak: 1_001},
		{name: "memory", usage: sandbox.SessionResourceUsage{CPUTimeMillis: 10, MemoryBytes: 101, DiskBytes: 10}, wantReason: "memory_limit", wantPeakKey: "peak_memory_bytes", wantPeak: 101},
		{name: "disk", usage: sandbox.SessionResourceUsage{CPUTimeMillis: 10, MemoryBytes: 10, DiskBytes: 1_001}, wantReason: "disk_limit", wantPeakKey: "peak_disk_bytes", wantPeak: 1_001},
		{name: "max runtime", usage: sandbox.SessionResourceUsage{CPUTimeMillis: 10, MemoryBytes: 10, DiskBytes: 10}, startedAgo: 6 * time.Second, wantReason: "max_runtime"},
		{name: "idle", usage: sandbox.SessionResourceUsage{CPUTimeMillis: 10, MemoryBytes: 10, DiskBytes: 10}, lastActivityAgo: 3 * time.Second, wantReason: "idle_timeout"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stream := newStudioWatchdogStream()
			manager := &studioWatchdogManager{stream: stream, usage: test.usage}
			audit := &studioTerminalAuditCapture{}
			limits := SandboxStudioLimits{
				IdleTimeout: 2 * time.Second, MaxRuntime: 5 * time.Second,
				ReconnectLease: 2 * time.Second, SignalGrace: 20 * time.Millisecond,
				OutputRingBytes: 64 << 10, MaxCPUTimeMillis: 1_000,
				MaxMemoryBytes: 100, MaxDiskBytes: 1_000,
			}
			now := time.Now()
			startedAt := now.Add(-test.startedAgo)
			lastActivity := now.Add(-test.lastActivityAgo)
			service := &SandboxStudioService{audit: audit}
			registry := newSandboxStudioTerminalRegistry(service, limits)
			terminal := &sandboxStudioTerminal{
				registry: registry, id: "terminal", tenantID: 7, userID: "user-7",
				role: types.TenantRoleViewer, sessionID: "session-7", configID: "config-7",
				backend: sandbox.SandboxTypeCube, providerID: stream.ProviderID(),
				manager: manager, resource: manager, stream: stream,
				startedAt: startedAt, lastActivity: lastActivity, limits: limits,
				subscribers: make(map[uint64]chan SandboxStudioFrame), done: make(chan struct{}),
			}
			key := sandboxStudioTerminalKey(terminal.tenantID, terminal.sessionID)
			registry.items[terminal.id] = terminal
			registry.active[key] = 1

			go terminal.consumeStream(stream, 0)
			go terminal.watchdog()
			select {
			case <-terminal.done:
			case <-time.After(2 * time.Second):
				t.Fatalf("%s watchdog did not terminate the terminal", test.wantReason)
			}

			manager.mu.Lock()
			signals := append([]sandbox.TerminalSignal(nil), manager.signals...)
			manager.mu.Unlock()
			if len(signals) != 2 || signals[0] != sandbox.TerminalSignalTerminate || signals[1] != sandbox.TerminalSignalKill {
				t.Fatalf("signals = %v, want SIGTERM then SIGKILL", signals)
			}
			terminal.mu.Lock()
			reason := terminal.terminationReason
			frames := append([]SandboxStudioFrame(nil), terminal.ring...)
			terminal.mu.Unlock()
			if reason != test.wantReason {
				t.Fatalf("reason = %q, want %q", reason, test.wantReason)
			}
			if len(frames) == 0 || frames[len(frames)-1].Type != SandboxStudioFrameExit ||
				frames[len(frames)-1].Reason != test.wantReason {
				t.Fatalf("terminal exit frame = %+v", frames)
			}

			audit.mu.Lock()
			entries := append([]*types.AuditLog(nil), audit.entries...)
			audit.mu.Unlock()
			if len(entries) != 1 || entries[0].Action != types.AuditActionSandboxTerminalExited ||
				entries[0].Outcome != types.AuditOutcomeFailed {
				t.Fatalf("audit entries = %+v", entries)
			}
			var details map[string]any
			if err := json.Unmarshal(entries[0].Details, &details); err != nil {
				t.Fatal(err)
			}
			if details["reason"] != test.wantReason {
				t.Fatalf("audit reason = %#v", details)
			}
			if test.wantPeakKey != "" && details[test.wantPeakKey] != test.wantPeak {
				t.Fatalf("audit peak %s = %#v, want %v", test.wantPeakKey, details[test.wantPeakKey], test.wantPeak)
			}
		})
	}
}
