package modelcall

import (
	"context"
	"sync"
)

type evidenceKey struct{}
type evidenceState struct {
	mu  sync.Mutex
	err error
}

// WithEvidenceState lets evaluation fail closed when its ledger cannot persist.
func WithEvidenceState(ctx context.Context) context.Context {
	return context.WithValue(ctx, evidenceKey{}, &evidenceState{})
}

func RecordEvidenceFailure(ctx context.Context, err error) {
	state, _ := ctx.Value(evidenceKey{}).(*evidenceState)
	if state == nil || err == nil {
		return
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.err == nil {
		state.err = err
	}
}

func EvidenceError(ctx context.Context) error {
	state, _ := ctx.Value(evidenceKey{}).(*evidenceState)
	if state == nil {
		return nil
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.err
}
