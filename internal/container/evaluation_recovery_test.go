package container

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type evaluationRecoveryProbe struct {
	interfaces.EvaluationService
	calls   atomic.Int32
	blocked chan struct{}
}

func (p *evaluationRecoveryProbe) RecoverRuns(ctx context.Context) error {
	switch p.calls.Add(1) {
	case 1:
		return nil // no expired leases at startup
	case 2:
		return errors.New("transient queue outage")
	default:
		close(p.blocked)
		<-ctx.Done() // cleanup must interrupt an active scan and wait for it
		return ctx.Err()
	}
}

func TestEvaluationRecoveryContinuesAfterStartupAndErrors(t *testing.T) {
	cleaner := NewResourceCleaner()
	probe := &evaluationRecoveryProbe{blocked: make(chan struct{})}
	startEvaluationRecovery(probe, cleaner, 10*time.Millisecond)
	t.Cleanup(func() { require.Empty(t, cleaner.Cleanup(context.Background())) })
	select {
	case <-probe.blocked:
	case <-time.After(time.Second):
		t.Fatal("startup-only recovery never scanned again after leases expired")
	}
	require.Empty(t, cleaner.Cleanup(context.Background()))
	require.EqualValues(t, 3, probe.calls.Load())
}
