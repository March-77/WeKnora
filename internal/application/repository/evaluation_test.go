package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupEvaluationRepository(t *testing.T) interfaces.EvaluationRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&types.EvaluationRun{},
		&types.EvaluationCase{},
		&types.EvaluationStage{},
		&types.EvaluationMetricValue{},
	); err != nil {
		t.Fatalf("auto migrate evaluation: %v", err)
	}
	return NewEvaluationRepository(db)
}

func createRepositoryRun(t *testing.T, repo interfaces.EvaluationRepository, tenantID uint64, name string) *types.EvaluationRun {
	t.Helper()
	run := &types.EvaluationRun{
		TenantID: tenantID, Name: name,
		ConfigSnapshot: types.JSON(`{"version":1}`), InputBundle: types.JSON(`{"fixtures":[]}`),
		EnvironmentSnapshot: types.JSON(`{}`), ModelSnapshot: types.JSON(`{}`), PriceSnapshot: types.JSON(`{}`),
		SummarySnapshot: types.JSON(`{}`), DatasetHash: "dataset", FixtureHash: "fixture", ConfigFingerprint: "fingerprint",
	}
	cases := []*types.EvaluationCase{{CaseKey: "case-1", Ordinal: 0, Question: "question", ExpectedPassages: types.JSON(`[]`), InputSnapshot: types.JSON(`{}`)}}
	if err := repo.CreateRunWithCases(context.Background(), run, cases); err != nil {
		t.Fatalf("CreateRunWithCases: %v", err)
	}
	return run
}

func TestEvaluationRepositoryTenantScopedListAndCount(t *testing.T) {
	repo := setupEvaluationRepository(t)
	first := createRepositoryRun(t, repo, 101, "first")
	createRepositoryRun(t, repo, 101, "second")
	createRepositoryRun(t, repo, 202, "other tenant")

	ctx := context.Background()
	items, err := repo.ListRuns(ctx, 101, types.EvaluationRunListOptions{Limit: 1, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].TenantID != 101 {
		t.Fatalf("scoped page=%+v", items)
	}
	count, err := repo.CountRuns(ctx, 101, types.EvaluationRunListOptions{Limit: 1, Offset: 1})
	if err != nil || count != 2 {
		t.Fatalf("count=%d err=%v, want two independent of pagination", count, err)
	}
	if _, err := repo.GetRun(ctx, 202, first.ID); err == nil {
		t.Fatal("cross-tenant GetRun unexpectedly succeeded")
	}
}

func TestEvaluationRepositoryLeasesAttemptsAndRecoveryEvidence(t *testing.T) {
	repo := setupEvaluationRepository(t)
	run := createRepositoryRun(t, repo, 303, "recoverable")
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	claimed, err := repo.ClaimRun(ctx, 303, run.ID, "worker-a", now, now.Add(time.Minute))
	if err != nil || !claimed {
		t.Fatalf("ClaimRun=(%v,%v)", claimed, err)
	}
	cases, err := repo.ListCases(ctx, 303, run.ID)
	if err != nil || len(cases) != 1 {
		t.Fatalf("ListCases=(%d,%v)", len(cases), err)
	}
	caseClaimed, err := repo.ClaimCase(ctx, 303, run.ID, cases[0].ID, "worker-a", now, now.Add(time.Minute))
	if err != nil || !caseClaimed {
		t.Fatalf("ClaimCase=(%v,%v)", caseClaimed, err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		stage := &types.EvaluationStage{
			TenantID: 303, RunID: run.ID, CaseID: cases[0].ID,
			StageName: types.EvaluationStageGeneration, Attempt: attempt,
			Status: types.EvaluationStageStatusSucceeded, InputSummary: types.JSON(`{}`),
			OutputSnapshot: types.JSON(`{"answer":"kept"}`), UsageSnapshot: types.JSON(`{}`),
		}
		if err := repo.UpsertStage(ctx, 303, stage); err != nil {
			t.Fatalf("UpsertStage attempt %d: %v", attempt, err)
		}
	}
	stages, err := repo.ListStages(ctx, 303, run.ID, cases[0].ID)
	if err != nil || len(stages) != 2 {
		t.Fatalf("stage attempts=%d err=%v, want both attempts", len(stages), err)
	}

	// The run is not recoverable before its lease expires, then becomes
	// recoverable without leaking into another tenant's scan.
	active, err := repo.ListRecoverableRuns(ctx, 303, now.Add(30*time.Second), 10)
	if err != nil || len(active) != 0 {
		t.Fatalf("active recovery rows=%d err=%v", len(active), err)
	}
	expired, err := repo.ListRecoverableRuns(ctx, 303, now.Add(2*time.Minute), 10)
	if err != nil || len(expired) != 1 || expired[0].ID != run.ID {
		t.Fatalf("expired recovery rows=%+v err=%v", expired, err)
	}
	other, err := repo.ListRecoverableRuns(ctx, 404, now.Add(2*time.Minute), 10)
	if err != nil || len(other) != 0 {
		t.Fatalf("cross-tenant recovery rows=%d err=%v", len(other), err)
	}
}

func TestEvaluationRepositoryTemporaryResourceReplacementIsTracked(t *testing.T) {
	repo := setupEvaluationRepository(t)
	run := createRepositoryRun(t, repo, 505, "resource-recovery")
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := repo.SetTemporaryResourceLease(ctx, 505, run.ID, "kb-old", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkTemporaryResourceReleased(ctx, 505, run.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetTemporaryResourceLease(ctx, 505, run.ID, "kb-new", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.GetRun(ctx, 505, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.TemporaryKnowledgeBaseID != "kb-new" || stored.TemporaryResourceReleasedAt != nil || stored.TemporaryResourceLeaseExpiresAt == nil {
		t.Fatalf("replacement resource was not atomically made active: %+v", stored)
	}
}
