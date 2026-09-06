package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestStaleWorkerCannotCompleteReclaimedRunOrCase(t *testing.T) {
	repo := setupEvaluationRepository(t)
	run := createRepositoryRun(t, repo, 7, "fencing")
	ctx, now := context.Background(), time.Now().UTC()
	ok, err := repo.ClaimRun(ctx, 7, run.ID, "current-worker", now, now.Add(time.Minute))
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	cases, err := repo.ListCases(ctx, 7, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	ok, err = repo.ClaimCase(ctx, 7, run.ID, cases[0].ID, "current-worker", now, now.Add(time.Minute))
	if err != nil || !ok {
		t.Fatalf("claim case: %v %v", ok, err)
	}
	ok, err = repo.TransitionRunStatus(ctx, 7, run.ID, types.EvaluationRunStatusUpdate{ExpectedLeaseOwner: "stale-worker", Status: types.EvaluationRunStatusFailed})
	if err != nil || ok {
		t.Fatalf("stale run mutation: %v %v", ok, err)
	}
	ok, err = repo.TransitionCaseStatus(ctx, 7, run.ID, cases[0].ID, types.EvaluationCaseStatusUpdate{ExpectedLeaseOwner: "stale-worker", Status: types.EvaluationCaseStatusSucceeded})
	if err != nil || ok {
		t.Fatalf("stale case mutation: %v %v", ok, err)
	}
}
