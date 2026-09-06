package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
)

func TestEvaluationLedgerPersistenceFailureCannotBeHiddenByAsyncQueue(t *testing.T) {
	repo := &fakeModelCallRepository{writeErr: errors.New("database unavailable")}
	recorder := NewModelCallRecorder(repo, ModelCallRecorderConfig{})
	defer recorder.Close(context.Background())
	ctx := modelcall.WithEvidenceState(modelcall.WithEvalScope(tenantModelCallContext(7), "run", "case"))
	recorder.Record(ctx, modelcall.Event{Descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeChat, ModelID: "model"}, Outcome: modelcall.OutcomeSuccess, StartedAt: time.Now()})
	if modelcall.EvidenceError(ctx) == nil {
		t.Fatal("evaluation persisted incomplete evidence")
	}
	if recorder.Stats().DroppedDBError != 1 {
		t.Fatal("failure not visible in recorder health")
	}
}
