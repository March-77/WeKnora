package container

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// A restart commonly precedes lease expiry. Keep scanning after startup so
// these runs (and transient enqueue failures) do not require another restart.
func startEvaluationRecovery(evaluation interfaces.EvaluationService, cleaner interfaces.ResourceCleaner, interval time.Duration) {
	if evaluation == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			scanCtx, finish := context.WithTimeout(ctx, 30*time.Second)
			if err := evaluation.RecoverRuns(scanCtx); err != nil && ctx.Err() == nil {
				logger.Errorf(scanCtx, "[EvalOps] recovery scan failed: %v", err)
			}
			finish()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	cleaner.RegisterWithName("EvaluationRecovery", func() error {
		cancel()
		<-done
		return nil
	})
}
