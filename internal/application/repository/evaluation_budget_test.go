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
