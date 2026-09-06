package repository

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// This is a repository/process recovery contract, not a model evaluation or
// an app/queue end-to-end test. Real migrations and on-disk commits are used.
func TestEvaluationRecoveryAcrossProcessExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.db")
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	for _, phase := range []string{"seed", "recover", "verify"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestEvaluationRecoveryProcessHelper$", "-test.v")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "EVALOPS_RECOVERY_PHASE="+phase, "EVALOPS_RECOVERY_DB="+path)
		output, err := cmd.CombinedOutput()
		t.Logf("%s subprocess:\n%s", phase, output)
		if phase == "seed" {
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit)
			require.Equal(t, 23, exit.ExitCode(), "seed exits without graceful connection shutdown")
		} else {
			require.NoError(t, err)
		}
	}
}

func TestEvaluationRecoveryProcessHelper(t *testing.T) {
	phase := os.Getenv("EVALOPS_RECOVERY_PHASE")
	if phase == "" {
		t.Skip("subprocess helper")
	}
	path := os.Getenv("EVALOPS_RECOVERY_DB")
	require.NotEmpty(t, path)
	require.NoError(t, database.RunMigrationsWithOptions("sqlite3://unused", database.MigrationOptions{SQLiteDBPath: path}))
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	repo := &evaluationRepository{db: db}
	ctx := context.Background()
	budget := types.EvaluationBudget{AllowPaid: true, Currency: "USD", MaxCalls: 2, MaxCostNanos: 20, PerCallCostNanos: 10, MaxInputBytes: 1024, MaxOutputTokens: 32}
	const tenant = 73
	const runID = "process-recovery"
	if phase == "seed" {
		run := &types.EvaluationRun{ID: runID, TenantID: tenant, Name: "synthetic recovery contract"}
		cases := []*types.EvaluationCase{
			{ID: "done", CaseKey: "done", Question: "synthetic", Status: types.EvaluationCaseStatusSucceeded, GeneratedAnswer: "kept"},
			{ID: "pending", CaseKey: "pending", Question: "synthetic"},
		}
		require.NoError(t, repo.CreateRunWithCases(ctx, run, cases))
		// Use an already elapsed lease to exercise recovery without a wall-clock sleep.
		now := time.Now().UTC().Add(-2 * time.Minute)
		ok, err := repo.ClaimRun(ctx, tenant, runID, "worker-before-exit", now, now.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = repo.ClaimCase(ctx, tenant, runID, "pending", "worker-before-exit", now, now.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, repo.UpsertStage(ctx, tenant, &types.EvaluationStage{
			TenantID: tenant, RunID: runID, CaseID: "pending", StageName: types.EvaluationStageGeneration,
			Status: types.EvaluationStageStatusSucceeded, OutputSnapshot: types.JSON(`{"answer":"checkpoint"}`),
		}))
		require.NoError(t, repo.ReserveEvaluationBudget(ctx, tenant, runID, budget))
		require.NoError(t, repo.SetTemporaryResourceLease(ctx, tenant, runID, "temporary-kb", now.Add(time.Hour)))
		os.Exit(23)
	}
	run, err := repo.GetRun(ctx, tenant, runID)
	require.NoError(t, err)
	require.Equal(t, runID, run.ID)
	cases, err := repo.ListCases(ctx, tenant, runID)
	require.NoError(t, err)
	require.Len(t, cases, 2)
	require.Equal(t, types.EvaluationCaseStatusSucceeded, cases[0].Status)
	require.Equal(t, "kept", cases[0].GeneratedAnswer)
	stages, err := repo.ListStages(ctx, tenant, runID, "pending")
	require.NoError(t, err)
	require.Len(t, stages, 1)
	require.JSONEq(t, `{"answer":"checkpoint"}`, string(stages[0].OutputSnapshot))
	_, err = repo.GetRun(ctx, tenant+1, runID)
	require.Error(t, err)
	if phase == "recover" {
		now := time.Now().UTC()
		runs, err := repo.ListRecoverableRuns(ctx, tenant, now, 10)
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.Equal(t, runID, runs[0].ID)
		ok, err := repo.ClaimRun(ctx, tenant, runID, "worker-after-exit", now, now.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = repo.ClaimCase(ctx, tenant, runID, "pending", "worker-after-exit", now, now.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = repo.ClaimCase(ctx, tenant, runID, "done", "worker-after-exit", now, now.Add(time.Minute))
		require.NoError(t, err)
		require.False(t, ok, "completed case must not replay")
		ok, err = repo.TransitionRunStatus(ctx, tenant, runID, types.EvaluationRunStatusUpdate{ExpectedLeaseOwner: "worker-before-exit", Status: types.EvaluationRunStatusFailed})
		require.NoError(t, err)
		require.False(t, ok)
		ok, err = repo.TransitionCaseStatus(ctx, tenant, runID, "pending", types.EvaluationCaseStatusUpdate{ExpectedLeaseOwner: "worker-before-exit", Status: types.EvaluationCaseStatusFailed})
		require.NoError(t, err)
		require.False(t, ok)
		require.NoError(t, repo.ReserveEvaluationBudget(ctx, tenant, runID, budget))
		require.Error(t, repo.ReserveEvaluationBudget(ctx, tenant, runID, budget))
		ok, err = repo.TransitionCaseStatus(ctx, tenant, runID, "pending", types.EvaluationCaseStatusUpdate{ExpectedLeaseOwner: "worker-after-exit", Status: types.EvaluationCaseStatusSucceeded, GeneratedAnswer: "checkpoint"})
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, repo.MarkTemporaryResourceReleased(ctx, tenant, runID, now))
		ok, err = repo.TransitionRunStatus(ctx, tenant, runID, types.EvaluationRunStatusUpdate{ExpectedLeaseOwner: "worker-after-exit", Status: types.EvaluationRunStatusSucceeded})
		require.NoError(t, err)
		require.True(t, ok)
	} else {
		require.Equal(t, "verify", phase)
		require.Equal(t, 2, run.Attempt)
		require.Equal(t, types.EvaluationRunStatusSucceeded, run.Status)
		require.NotNil(t, run.TemporaryResourceReleasedAt)
		require.Equal(t, 2, cases[1].Attempt)
		require.Equal(t, types.EvaluationCaseStatusSucceeded, cases[1].Status)
		require.Equal(t, "checkpoint", cases[1].GeneratedAnswer)
		require.Error(t, repo.ReserveEvaluationBudget(ctx, tenant, runID, budget))
		var usage types.EvaluationBudgetUsage
		require.NoError(t, db.First(&usage, "run_id = ?", runID).Error)
		require.EqualValues(t, 2, usage.ReservedCalls)
		require.EqualValues(t, 20, usage.ReservedCostNanos)
	}
}
