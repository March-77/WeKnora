package sandbox

import (
	"context"
	"strings"
	"sync"
	"time"
)

// ExecutionEventType names provider-neutral execution stream frames.
type ExecutionEventType string

const (
	ExecutionEventStart  ExecutionEventType = "start"
	ExecutionEventStdout ExecutionEventType = "stdout"
	ExecutionEventStderr ExecutionEventType = "stderr"
	ExecutionEventExit   ExecutionEventType = "exit"
)

// RemoteStreamEvent is emitted by an optional RemoteStreamingExecutor. It has
// no tenant/session identity; RemoteSandbox adds those from its authenticated
// execution context before notifying an ExecutionObserver.
type RemoteStreamEvent struct {
	Type       ExecutionEventType
	ProviderID string
	Data       []byte
	At         time.Time
}

type RemoteExecutionSink func(RemoteStreamEvent)

// RemoteStreamingExecutor is an optional extension to RemoteSandboxClient.
// Its result and error semantics are identical to RemoteSandboxClient.Exec.
type RemoteStreamingExecutor interface {
	ExecStream(
		context.Context,
		RemoteSandboxHandle,
		RemoteExecRequest,
		RemoteExecutionSink,
	) (*RemoteExecResult, error)
}

// ExecutionEvent is the durable-in-memory projection consumed by reconnecting
// session clients. Sequence is assigned monotonically per tenant/session by an
// ExecutionHub; callers must leave it zero when publishing a new event.
type ExecutionEvent struct {
	TenantID   uint64
	SessionID  string
	Sequence   uint64
	Type       ExecutionEventType
	ProviderID string
	Data       []byte
	Exit       *TerminalExit
	Killed     bool
	At         time.Time
}

// ExecutionObserver receives scoped execution events. Implementations should
// return quickly; RemoteSandbox calls the observer in provider stream order.
type ExecutionObserver interface {
	ObserveExecution(context.Context, ExecutionEvent)
}

type executionHubKey struct {
	tenantID  uint64
	sessionID string
}

type executionHubSession struct {
	nextSequence uint64
	ring         []ExecutionEvent
	subscribers  map[uint64]chan ExecutionEvent
	nextSubID    uint64
}

// ExecutionHub is a process-local ordered ring and fan-out hub. It is safe for
// concurrent publishers/subscribers. Slow subscribers are disconnected rather
// than allowed to stall sandbox execution; they can reconnect with their last
// seen sequence and replay from the ring.
type ExecutionHub struct {
	mu       sync.Mutex
	ringSize int
	sessions map[executionHubKey]*executionHubSession
}

const (
	defaultExecutionRingSize         = 512
	defaultExecutionSubscriberBuffer = 64
)

func NewExecutionHub(ringSize int) *ExecutionHub {
	if ringSize <= 0 {
		ringSize = defaultExecutionRingSize
	}
	return &ExecutionHub{
		ringSize: ringSize,
		sessions: make(map[executionHubKey]*executionHubSession),
	}
}

// Publish assigns the next per-session sequence, stores a defensive copy in
// the ring, and fans it out. Invalid zero-tenant/empty-session events are
// returned unchanged and are not retained.
func (h *ExecutionHub) Publish(event ExecutionEvent) ExecutionEvent {
	if h == nil || event.TenantID == 0 || strings.TrimSpace(event.SessionID) == "" {
		return event
	}
	event.SessionID = strings.TrimSpace(event.SessionID)
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	event.Data = append([]byte(nil), event.Data...)
	if event.Exit != nil {
		exitCopy := *event.Exit
		event.Exit = &exitCopy
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	key := executionHubKey{tenantID: event.TenantID, sessionID: event.SessionID}
	state := h.sessions[key]
	if state == nil {
		state = &executionHubSession{subscribers: make(map[uint64]chan ExecutionEvent)}
		h.sessions[key] = state
	}
	state.nextSequence++
	event.Sequence = state.nextSequence
	state.ring = append(state.ring, cloneExecutionEvent(event))
	if overflow := len(state.ring) - h.ringSize; overflow > 0 {
		copy(state.ring, state.ring[overflow:])
		state.ring = state.ring[:h.ringSize]
	}
	for id, subscriber := range state.subscribers {
		select {
		case subscriber <- cloneExecutionEvent(event):
		default:
			close(subscriber)
			delete(state.subscribers, id)
		}
	}
	return cloneExecutionEvent(event)
}

func (h *ExecutionHub) ObserveExecution(_ context.Context, event ExecutionEvent) {
	h.Publish(event)
}

// ExecutionSubscription atomically captures ring replay and registers for
// future events, so no sequence can be lost between those two operations.
type ExecutionSubscription struct {
	Replay    []ExecutionEvent
	Events    <-chan ExecutionEvent
	Truncated bool

	closeOnce sync.Once
	closeFn   func()
}

func (s *ExecutionSubscription) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.closeFn != nil {
			s.closeFn()
		}
	})
}

func (h *ExecutionHub) Subscribe(
	tenantID uint64,
	sessionID string,
	afterSequence uint64,
	buffer int,
) *ExecutionSubscription {
	if buffer <= 0 {
		buffer = defaultExecutionSubscriberBuffer
	}
	channel := make(chan ExecutionEvent, buffer)
	subscription := &ExecutionSubscription{Events: channel}
	if h == nil || tenantID == 0 || strings.TrimSpace(sessionID) == "" {
		close(channel)
		return subscription
	}

	sessionID = strings.TrimSpace(sessionID)
	key := executionHubKey{tenantID: tenantID, sessionID: sessionID}
	h.mu.Lock()
	state := h.sessions[key]
	if state == nil {
		state = &executionHubSession{subscribers: make(map[uint64]chan ExecutionEvent)}
		h.sessions[key] = state
	}
	if len(state.ring) > 0 {
		earliest := state.ring[0].Sequence
		if afterSequence > 0 && afterSequence+1 < earliest {
			subscription.Truncated = true
		}
		for _, event := range state.ring {
			if event.Sequence > afterSequence {
				subscription.Replay = append(subscription.Replay, cloneExecutionEvent(event))
			}
		}
	}
	state.nextSubID++
	subID := state.nextSubID
	state.subscribers[subID] = channel
	h.mu.Unlock()

	subscription.closeFn = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		current := h.sessions[key]
		if current == nil {
			return
		}
		if existing, ok := current.subscribers[subID]; ok {
			delete(current.subscribers, subID)
			close(existing)
		}
	}
	return subscription
}

func cloneExecutionEvent(event ExecutionEvent) ExecutionEvent {
	clone := event
	clone.Data = append([]byte(nil), event.Data...)
	if event.Exit != nil {
		exitCopy := *event.Exit
		clone.Exit = &exitCopy
	}
	return clone
}

var _ ExecutionObserver = (*ExecutionHub)(nil)
