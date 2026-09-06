package database

import (
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	sqlite3migrate "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/stretchr/testify/require"
)

func TestEvalOpsSQLiteRollbackAndReapply(t *testing.T) {
	chdirAndRestore(t, sqliteRepoRoot(t))
	path := filepath.Join(t.TempDir(), "rollback.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: path}))
	db := openSQLiteDB(t, path)
	_, err := db.Exec(`INSERT INTO messages (id, request_id, session_id, role, content, usage) VALUES ('sentinel','r','s','assistant','kept','{"prompt_tokens":17}')`)
	require.NoError(t, err)
	driver, err := sqlite3migrate.WithInstance(db, &sqlite3migrate.Config{})
	require.NoError(t, err)
	m, err := migrate.NewWithDatabaseInstance("file://migrations/sqlite", "sqlite3", driver)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	for _, version := range []uint{15, 14, 13} {
		require.NoError(t, m.Steps(-1))
		got, dirty, err := m.Version()
		require.NoError(t, err)
		require.Equal(t, version, got)
		require.False(t, dirty)
		require.False(t, sqliteTableExists(t, db, "evaluation_budget_usage"))
		require.Equal(t, version >= 15, sqliteTableExists(t, db, "model_call_ledgers"))
		require.Equal(t, version >= 14, sqliteTableExists(t, db, "evaluation_runs"))
		var usage string
		require.NoError(t, db.QueryRow("SELECT usage FROM messages WHERE id = 'sentinel'").Scan(&usage))
		require.JSONEq(t, `{"prompt_tokens":17}`, usage)
	}
	require.NoError(t, m.Up())
	version, dirty, err := m.Version()
	require.NoError(t, err)
	require.EqualValues(t, 16, version)
	require.False(t, dirty)
	require.True(t, sqliteTableExists(t, db, "evaluation_budget_usage"))
	require.True(t, sqliteColumnExists(t, db, "model_call_ledgers", "provider_requests"))
}
