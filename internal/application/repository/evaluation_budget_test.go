package repository

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBudgetPersistsAcrossRepositoryReopenAndIsolatesTenants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "budget.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.EvaluationBudgetUsage{}))
	b := types.EvaluationBudget{AllowPaid: true, Currency: "USD", MaxCalls: 2, MaxCostNanos: 20, PerCallCostNanos: 10, MaxInputBytes: 1024, MaxOutputTokens: 32}
	r := &evaluationRepository{db: db}
	require.NoError(t, r.ReserveEvaluationBudget(context.Background(), 1, "r", b))
	usage, err := r.GetEvaluationBudgetUsage(context.Background(), 1, "r")
	require.NoError(t, err)
	require.Equal(t, int64(1), usage.ReservedCalls)
	require.Equal(t, int64(10), usage.ReservedCostNanos)
	other, err := r.GetEvaluationBudgetUsage(context.Background(), 2, "r")
	require.NoError(t, err)
	require.Nil(t, other)
	require.Error(t, r.ReserveEvaluationBudget(context.Background(), 2, "r", b))
	connection, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, connection.Close())
	db, err = gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	connection, err = db.DB()
	require.NoError(t, err)
	defer connection.Close()
	r = &evaluationRepository{db: db}
	require.NoError(t, r.ReserveEvaluationBudget(context.Background(), 1, "r", b))
	require.Error(t, r.ReserveEvaluationBudget(context.Background(), 1, "r", b))
}

func TestFreeCloudReservationStillConsumesPersistentCallBudget(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "free.db")), &gorm.Config{})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	defer connection.Close()
	require.NoError(t, db.AutoMigrate(&types.EvaluationBudgetUsage{}))
	zero := int64(0)
	b := types.EvaluationBudget{AllowPaid: true, Currency: "CNY", MaxCalls: 2, MaxCostNanos: 20, PerCallCostNanos: 10, MaxInputBytes: 1024, MaxOutputTokens: 32, ReservationCostNanos: &zero}
	r := &evaluationRepository{db: db}
	require.NoError(t, r.ReserveEvaluationBudget(context.Background(), 1, "free", b))
	require.NoError(t, r.ReserveEvaluationBudget(context.Background(), 1, "free", b))
	require.Error(t, r.ReserveEvaluationBudget(context.Background(), 1, "free", b))
	var usage types.EvaluationBudgetUsage
	require.NoError(t, db.First(&usage, "run_id = ?", "free").Error)
	require.Equal(t, int64(2), usage.ReservedCalls)
	require.Equal(t, int64(0), usage.ReservedCostNanos)
}

func TestExperimentBudgetClaimRejectsReplayAndTenantCollision(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "claims.db")), &gorm.Config{})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	defer connection.Close()
	require.NoError(t, db.AutoMigrate(&types.EvaluationBudgetUsage{}))
	r := &evaluationRepository{db: db}
	require.NoError(t, r.ClaimEvaluationBudget(context.Background(), 1, "experiment"))
	require.Error(t, r.ClaimEvaluationBudget(context.Background(), 1, "experiment"))
	require.Error(t, r.ClaimEvaluationBudget(context.Background(), 2, "experiment"))
	b := types.EvaluationBudget{Currency: "CNY", MaxCalls: 1, MaxCostNanos: 10, PerCallCostNanos: 10, MaxInputBytes: 1024, MaxOutputTokens: 32}
	require.NoError(t, r.ReserveEvaluationBudget(context.Background(), 1, "experiment", b))
	require.Error(t, r.ReserveEvaluationBudget(context.Background(), 1, "experiment", b))
}
