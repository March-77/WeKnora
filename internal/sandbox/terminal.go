package sandbox

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TerminalSignal is the provider-neutral signal vocabulary exposed by the
// interactive terminal capability. Keep this deliberately small: both remote
// providers can implement these semantics consistently, while arbitrary POSIX
// signal numbers cannot be represented by their native APIs.
type TerminalSignal string

const (
	TerminalSignalInterrupt TerminalSignal = "SIGINT"
	TerminalSignalTerminate TerminalSignal = "SIGTERM"
	TerminalSignalKill      TerminalSignal = "SIGKILL"
)

const (
	defaultTerminalCols = uint32(80)
	defaultTerminalRows = uint32(24)

	// Cube's current Go SDK treats a non-positive PTY timeout as its 60-second
	// default rather than as "disabled". Supplying this explicit, deliberately
	// long stream deadline avoids that surprising default. Product-level idle
	// and maximum-runtime watchdogs remain authoritative and normally close the
	// stream much earlier.
	cubeTerminalNoSDKTimeout = 24 * time.Hour
)

// OpenPTYRequest describes one provider PTY. The provider-issued identity is
// returned by TerminalStream.ProviderID (currently the decimal PID); logical
// terminal IDs belong to the application layer and never cross this boundary.
type OpenPTYRequest struct {
	Cols    uint32
	Rows    uint32
	WorkDir string
	User    string
	Env     map[string]string
	Timeout time.Duration
}

// TerminalExit is emitted once when a provider confirms that the PTY process
// exited. An intentional Disconnect closes Exit without emitting a value,
// because detaching a stream does not terminate the underlying process.
type TerminalExit struct {
	ExitCode int
	Signal   TerminalSignal
	Error    string
	ExitedAt time.Time
}

// TerminalStream is a live attachment to a provider PTY.
//
// Output and Exit are single-consumer streams. Output is closed before Exit.
// Disconnect is idempotent and leaves the remote PTY running so it can be
// reattached by provider ID.
type TerminalStream interface {
	ProviderID() string
	Output() <-chan []byte
	Exit() <-chan TerminalExit
	Disconnect() error
}

// RemoteTerminalCapable is an optional extension to RemoteSandboxClient.
// RemoteSandboxClient intentionally remains unchanged so existing providers
// and test doubles do not acquire a mandatory interactive surface.
type RemoteTerminalCapable interface {
	OpenPTY(context.Context, RemoteSandboxHandle, OpenPTYRequest) (TerminalStream, error)
	AttachPTY(context.Context, RemoteSandboxHandle, string, time.Duration) (TerminalStream, error)
	SendPTYInput(context.Context, RemoteSandboxHandle, string, []byte) error
	ResizePTY(context.Context, RemoteSandboxHandle, string, uint32, uint32) error
	SignalPTY(context.Context, RemoteSandboxHandle, string, TerminalSignal) error
}

// SessionTerminalManager projects RemoteTerminalCapable through the existing
// tenant/session binding. Every method derives the sandbox from authenticated
// context plus sessionID; a guessed provider PID is never sufficient.
type SessionTerminalManager interface {
	OpenSessionPTY(context.Context, string, OpenPTYRequest) (TerminalStream, error)
	AttachSessionPTY(context.Context, string, string, time.Duration) (TerminalStream, error)
	SendSessionPTYInput(context.Context, string, string, []byte) error
	ResizeSessionPTY(context.Context, string, string, uint32, uint32) error
	SignalSessionPTY(context.Context, string, string, TerminalSignal) error
}

// SessionTerminalCapabilityProvider is separate from SessionCapabilityProvider
// to preserve source compatibility with existing manager mocks.
type SessionTerminalCapabilityProvider interface {
	SessionTerminalManager() SessionTerminalManager
}

// SessionResourceUsage is a provider-neutral, best-effort sandbox sample. The
// remote template/control plane remains the hard-limit layer; this sample lets
// the application watchdog enforce tighter per-workspace Studio limits.
type SessionResourceUsage struct {
	CPUTimeMillis int64
	MemoryBytes   int64
	DiskBytes     int64
	SampledAt     time.Time
}

type SessionResourceMonitor interface {
	SampleSessionResources(context.Context, string) (SessionResourceUsage, error)
}

// terminalWaitFunc drains one native provider attachment. It must invoke
// onData synchronously in stream order and return only after exit, disconnect,
// or a transport error.
type terminalWaitFunc func(onData func([]byte)) (int, error)

// terminalStreamContext keeps a successfully opened provider stream alive
// after the caller's short-lived HTTP/attach context is cancelled. Until the
// provider handshake returns, cancellation still propagates normally. The
// returned stop function must be called immediately after that handshake; a
// false result means the parent won the race and the new stream must be
// discarded.
func terminalStreamContext(parent context.Context) (
	context.Context,
	context.CancelFunc,
	func() bool,
) {
	streamCtx, cancel := context.WithCancel(context.WithoutCancel(parent))
	stopPropagation := context.AfterFunc(parent, cancel)
	return streamCtx, cancel, stopPropagation
}

type managedTerminalStream struct {
	providerID string
	output     chan []byte
	exit       chan TerminalExit
	disconnect func() error
	detached   chan struct{}

	disconnected  atomic.Bool
	disconnectMu  sync.Once
	disconnectErr error
}

func newManagedTerminalStream(
	providerID string,
	wait terminalWaitFunc,
	disconnect func() error,
) *managedTerminalStream {
	stream := &managedTerminalStream{
		providerID: providerID,
		// Unbuffered delivery gives Output-before-Exit a strong guarantee. The
		// native reader cannot report exit until the consumer accepted every
		// preceding byte; Disconnect releases a blocked send through detached.
		output:     make(chan []byte),
		exit:       make(chan TerminalExit, 1),
		disconnect: disconnect,
		detached:   make(chan struct{}),
	}
	go stream.drain(wait)
	return stream
}

func (s *managedTerminalStream) ProviderID() string        { return s.providerID }
func (s *managedTerminalStream) Output() <-chan []byte     { return s.output }
func (s *managedTerminalStream) Exit() <-chan TerminalExit { return s.exit }

func (s *managedTerminalStream) Disconnect() error {
	if s == nil {
		return nil
	}
	s.disconnected.Store(true)
	s.disconnectMu.Do(func() {
		close(s.detached)
		if s.disconnect != nil {
			s.disconnectErr = s.disconnect()
		}
	})
	return s.disconnectErr
}

func (s *managedTerminalStream) drain(wait terminalWaitFunc) {
	code, err := wait(func(chunk []byte) {
		if len(chunk) == 0 || s.disconnected.Load() {
			return
		}
		copyOfChunk := append([]byte(nil), chunk...)
		select {
		case s.output <- copyOfChunk:
		case <-s.detached:
		}
	})
	close(s.output)
	if s.disconnected.Load() {
		close(s.exit)
		return
	}
	exit := TerminalExit{ExitCode: code, ExitedAt: time.Now().UTC()}
	if err != nil {
		exit.Error = err.Error()
	}
	s.exit <- exit
	close(s.exit)
}

func normalizePTYSize(cols, rows uint32) (uint32, uint32) {
	if cols == 0 {
		cols = defaultTerminalCols
	}
	if rows == 0 {
		rows = defaultTerminalRows
	}
	return cols, rows
}

func parseTerminalProviderPID(raw string) (uint32, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed != raw {
		return 0, errors.New("sandbox: terminal provider ID must be a decimal PID")
	}
	parsed, err := strconv.ParseUint(trimmed, 10, 32)
	if err != nil || parsed == 0 {
		return 0, fmt.Errorf("sandbox: invalid terminal provider PID %q", raw)
	}
	return uint32(parsed), nil
}

func validateTerminalSignal(signal TerminalSignal) error {
	switch signal {
	case TerminalSignalInterrupt, TerminalSignalTerminate, TerminalSignalKill:
		return nil
	default:
		return fmt.Errorf("sandbox: unsupported terminal signal %q", signal)
	}
}

func terminalSignalCommand(ctx context.Context, client RemoteSandboxClient, handle RemoteSandboxHandle, providerID string) error {
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return err
	}
	result, err := client.Exec(ctx, handle, RemoteExecRequest{
		Command: "kill",
		Args:    []string{"-TERM", strconv.FormatUint(uint64(pid), 10)},
		User:    "root",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		return err
	}
	if result == nil {
		return errors.New("sandbox: provider returned no SIGTERM result")
	}
	if result.ExitCode != 0 {
		return fmt.Errorf("sandbox: SIGTERM failed with exit code %d: %s", result.ExitCode, strings.TrimSpace(result.Stderr))
	}
	return nil
}

func sessionTerminalCapability(m *SessionBoundManager) (RemoteTerminalCapable, error) {
	if m == nil {
		return nil, ErrSandboxDisabled
	}
	if err := m.requireRemoteBackend(); err != nil {
		return nil, err
	}
	capable, ok := m.client.(RemoteTerminalCapable)
	if !ok {
		return nil, NewRemoteError(
			m.client.Provider(), "PTY", RemoteErrorKindUnsupported,
			"remote sandbox provider does not support PTY", nil,
		)
	}
	return capable, nil
}

func (m *SessionBoundManager) OpenSessionPTY(
	ctx context.Context,
	sessionID string,
	request OpenPTYRequest,
) (TerminalStream, error) {
	capable, err := sessionTerminalCapability(m)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, errors.New("sandbox: session ID required for PTY")
	}
	handle, err := m.resolveSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if err := m.ensureStudioWorkspace(ctx, handle); err != nil {
		return nil, err
	}
	if request.WorkDir == "" {
		request.WorkDir = SessionOutputRoot
	} else {
		request.WorkDir, err = m.canonicalizeStudioPath(ctx, handle, request.WorkDir)
		if err != nil {
			return nil, err
		}
	}
	return capable.OpenPTY(ctx, handle, request)
}

func (m *SessionBoundManager) AttachSessionPTY(
	ctx context.Context,
	sessionID, providerID string,
	timeout time.Duration,
) (TerminalStream, error) {
	capable, err := sessionTerminalCapability(m)
	if err != nil {
		return nil, err
	}
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return capable.AttachPTY(ctx, handle, providerID, timeout)
}

func (m *SessionBoundManager) SendSessionPTYInput(
	ctx context.Context,
	sessionID, providerID string,
	data []byte,
) error {
	capable, err := sessionTerminalCapability(m)
	if err != nil {
		return err
	}
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return err
	}
	return capable.SendPTYInput(ctx, handle, providerID, data)
}

func (m *SessionBoundManager) ResizeSessionPTY(
	ctx context.Context,
	sessionID, providerID string,
	cols, rows uint32,
) error {
	capable, err := sessionTerminalCapability(m)
	if err != nil {
		return err
	}
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return err
	}
	cols, rows = normalizePTYSize(cols, rows)
	return capable.ResizePTY(ctx, handle, providerID, cols, rows)
}

func (m *SessionBoundManager) SignalSessionPTY(
	ctx context.Context,
	sessionID, providerID string,
	signal TerminalSignal,
) error {
	capable, err := sessionTerminalCapability(m)
	if err != nil {
		return err
	}
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return err
	}
	return capable.SignalPTY(ctx, handle, providerID, signal)
}

func (m *SessionBoundManager) SessionTerminalManager() SessionTerminalManager {
	if m == nil || m.remoteDisabled() {
		return nil
	}
	if _, ok := m.client.(RemoteTerminalCapable); !ok {
		return nil
	}
	return m
}

func (m *SessionBoundManager) requireExistingSessionHandle(
	ctx context.Context,
	sessionID string,
) (RemoteSandboxHandle, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, errors.New("sandbox: session ID required")
	}
	handle, ok, err := m.lookupSessionHandle(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("sandbox: no live sandbox for session %s", sessionID)
	}
	return handle, nil
}

var (
	_ TerminalStream                    = (*managedTerminalStream)(nil)
	_ SessionTerminalManager            = (*SessionBoundManager)(nil)
	_ SessionTerminalCapabilityProvider = (*SessionBoundManager)(nil)
)
