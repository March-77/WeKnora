package evalops

import (
	"context"
	"time"
)

type StageObservation struct {
	Name      string
	StartedAt time.Time
	Duration  time.Duration
	Err       error
}

type StageObserver func(StageObservation)
type stageObserverKey struct{}

func WithStageObserver(ctx context.Context, observer StageObserver) context.Context {
	if observer == nil {
		return ctx
	}
	return context.WithValue(ctx, stageObserverKey{}, observer)
}

func ObserveStage(ctx context.Context, observation StageObservation) {
	if ctx == nil {
		return
	}
	observer, _ := ctx.Value(stageObserverKey{}).(StageObserver)
	if observer != nil {
		observer(observation)
	}
}
