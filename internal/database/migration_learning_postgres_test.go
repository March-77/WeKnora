package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/jackc/pgx/v5/stdlib"
	pgquery "github.com/pganalyze/pg_query_go/v6"
	"github.com/stretchr/testify/require"
)

const expectedPostgresLearningMigrationVersion = 85

func TestLearningGraphPostgresMigrationSQLParses(t *testing.T) {
	repoRoot := postgresLearningRepoRoot(t)
	for _, suffix := range []string{"up", "down"} {
		path := filepath.Join(repoRoot, "migrations", "versioned", "000085_learning_graph."+suffix+".sql")
		payload, err := os.ReadFile(path)
		require.NoError(t, err)
		_, err = pgquery.Parse(string(payload))
		require.NoErrorf(t, err, "PostgreSQL must parse %s", filepath.Base(path))
	}
}

// TestLearningGraphPostgresMigrationRoundTrip runs in CI against its isolated
// PostgreSQL service. Local developers can opt in with
// WEKNORA_TEST_POSTGRES_DSN; stock PostgreSQL DSNs should set
// options=-c app.skip_embedding=true because optional retrieval migrations
// require extensions that are not part of the official image. The syntax test
// above always runs offline.
func TestLearningGraphPostgresMigrationRoundTrip(t *testing.T) {
	dsn := os.Getenv("WEKNORA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_TEST_POSTGRES_DSN to run PostgreSQL migration round-trip")
	}
	repoRoot := postgresLearningRepoRoot(t)
	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(repoRoot))
	t.Cleanup(func() { _ = os.Chdir(previousDir) })

	require.NoError(t, RunMigrations(dsn))
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	assertPostgresLearningGraphSchema(t, db)

	migrator, err := migrate.New("file://migrations/versioned", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = migrator.Close() })
	require.NoError(t, migrator.Steps(-1))
	version, dirty, err := migrator.Version()
	require.NoError(t, err)
	require.Equal(t, uint(expectedPostgresLearningMigrationVersion-1), version)
	require.False(t, dirty)

	var remaining int
	require.NoError(t, db.QueryRow(
		"SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'learning_profiles'",
	).Scan(&remaining))
	require.Zero(t, remaining)

	require.NoError(t, migrator.Steps(1))
	assertPostgresLearningGraphSchema(t, db)
}

func assertPostgresLearningGraphSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	var version int
	var dirty bool
	require.NoError(t, db.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty))
	require.Equal(t, expectedPostgresLearningMigrationVersion, version)
	require.False(t, dirty)

	tables := []string{
		"learning_profiles", "learning_node_states", "learning_evidence",
		"learning_evidence_tombstones", "learning_recommendations", "learning_sessions",
	}
	for _, table := range tables {
		var count int
		require.NoError(t, db.QueryRow(
			"SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1", table,
		).Scan(&count))
		require.Equalf(t, 1, count, "missing PostgreSQL table %s", table)
	}

	indexes := []string{
		"idx_lrn_profile_scope", "idx_lrn_state_scope", "idx_lrn_evidence_fp",
		"idx_lrn_evidence_node", "idx_lrn_tombstone_fp", "idx_lrn_rec_scope", "idx_lrn_session_scope",
	}
	for _, index := range indexes {
		var count int
		require.NoError(t, db.QueryRow(
			"SELECT count(*) FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1", index,
		).Scan(&count))
		require.Equalf(t, 1, count, "missing PostgreSQL index %s", index)
	}
}

func postgresLearningRepoRoot(t *testing.T) string {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	return repoRoot
}
