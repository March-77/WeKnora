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
