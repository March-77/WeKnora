package database

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The supported upgrade starts from main's schema, not from the abandoned
// branch's colliding version numbers. This test uses only an isolated SQLite DB.
func TestEvalOpsUpgradeFromMainSQLite13PreservesUsage(t *testing.T) {
	repoRoot := sqliteRepoRoot(t)
	mainRoot := t.TempDir()
	dest := filepath.Join(mainRoot, "migrations", "sqlite")
	require.NoError(t, os.MkdirAll(dest, 0o755))
	files, err := os.ReadDir(filepath.Join(repoRoot, "migrations", "sqlite"))
	require.NoError(t, err)
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".up.sql") {
			continue
		}
		prefix, _, ok := strings.Cut(file.Name(), "_")
		require.True(t, ok)
		version, err := strconv.Atoi(prefix)
		require.NoError(t, err)
		if version > 13 {
			continue
		}
		content, err := os.ReadFile(filepath.Join(repoRoot, "migrations", "sqlite", file.Name()))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dest, file.Name()), content, 0o600))
	}
	dbPath := filepath.Join(t.TempDir(), "main-upgrade.db")
	chdirAndRestore(t, mainRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	db := openSQLiteDB(t, dbPath)
	version, dirty := sqliteMigrationState(t, db)
	require.Equal(t, 13, version)
	require.False(t, dirty)
	require.False(t, sqliteTableExists(t, db, "evaluation_runs"))
	usage := `{"prompt_tokens":17,"completion_tokens":3}`
	_, err = db.Exec("INSERT INTO messages (id, request_id, session_id, role, content, usage) VALUES (?, ?, ?, ?, ?, ?)", "sentinel", "r", "s", "assistant", "preserved", usage)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	chdirAndRestore(t, repoRoot)
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	db = openSQLiteDB(t, dbPath)
	version, dirty = sqliteMigrationState(t, db)
	require.Equal(t, expectedSQLiteMigrationVersion, version)
	require.False(t, dirty)
	var preserved string
	require.NoError(t, db.QueryRow("SELECT usage FROM messages WHERE id = ?", "sentinel").Scan(&preserved))
	require.Equal(t, usage, preserved)
	for _, table := range []string{"evaluation_runs", "evaluation_cases", "evaluation_stages", "evaluation_metric_values", "model_call_ledgers", "model_price_versions", "evaluation_budget_usage"} {
		require.Truef(t, sqliteTableExists(t, db, table), "missing %s", table)
	}
	require.True(t, sqliteColumnExists(t, db, "model_call_ledgers", "provider_requests"))
	_, err = db.Exec("INSERT INTO evaluation_budget_usage (run_id, tenant_id, reserved_calls, reserved_cost_nanos) VALUES ('budget', 1, 2, 50)")
	require.NoError(t, err)
	// Reapplying an already current migration set must preserve reservations.
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))
	var calls, cost int64
	require.NoError(t, db.QueryRow("SELECT reserved_calls, reserved_cost_nanos FROM evaluation_budget_usage WHERE run_id = 'budget'").Scan(&calls, &cost))
	require.EqualValues(t, 2, calls)
	require.EqualValues(t, 50, cost)
}

func TestMigrationVersionsHaveUniquePairedScripts(t *testing.T) {
	for _, engine := range []string{"sqlite", "versioned"} {
		files, err := os.ReadDir(filepath.Join(sqliteRepoRoot(t), "migrations", engine))
		require.NoError(t, err)
		seen := map[string]string{}
		for _, file := range files {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".sql") {
				continue
			}
			prefix, rest, ok := strings.Cut(file.Name(), "_")
			require.True(t, ok)
			parts := strings.Split(rest, ".")
			require.Len(t, parts, 3)
			direction := parts[1]
			require.Contains(t, []string{"up", "down"}, direction)
			key := prefix + "." + direction
			require.NotContainsf(t, seen, key, "duplicate migration %s/%s", engine, key)
			seen[key] = parts[0]
		}
		for key, name := range seen {
			prefix, direction, _ := strings.Cut(key, ".")
			other := "down"
			if direction == "down" {
				other = "up"
			}
			require.Equalf(t, name, seen[prefix+"."+other], "unpaired migration %s/%s", engine, key)
		}
	}
}
