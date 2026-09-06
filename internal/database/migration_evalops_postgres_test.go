package database

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Opt-in against a disposable local PostgreSQL cluster. Each subtest creates
// its own database; the supplied administrative database is never migrated.
// The non-Postgres retrieval mode needs no pgvector/pg_search or model endpoint.
func TestEvalOpsPostgresMigrations(t *testing.T) {
	dsn := os.Getenv("EVALOPS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set EVALOPS_TEST_POSTGRES_DSN to a disposable local PostgreSQL cluster")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"127.0.0.1", "localhost", "::1"}, u.Hostname())
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	repoRoot := sqliteRepoRoot(t)
	for _, fromMain := range []bool{false, true} {
		name := "empty"
		if fromMain {
			name = "main91"
		}
		t.Run(name, func(t *testing.T) {
			dbName := "evalops_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			_, err := admin.Exec("CREATE DATABASE " + dbName)
			require.NoError(t, err)
			t.Cleanup(func() {
				_, err := admin.Exec("DROP DATABASE " + dbName + " WITH (FORCE)")
				require.NoError(t, err)
			})
			local := *u
			local.Path = "/" + dbName
			query := local.Query()
			if os.Getenv("EVALOPS_TEST_POSTGRES_EMBEDDING") != "true" {
				query.Set("options", "-c app.skip_embedding=true")
			}
			local.RawQuery = query.Encode()
			testDSN := local.String()
			db, err := sql.Open("postgres", testDSN)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, db.Close()) })
			if fromMain {
				mainRoot := t.TempDir()
				dest := filepath.Join(mainRoot, "migrations", "versioned")
				require.NoError(t, os.MkdirAll(dest, 0o755))
				files, err := os.ReadDir(filepath.Join(repoRoot, "migrations", "versioned"))
				require.NoError(t, err)
				for _, file := range files {
					if !strings.HasSuffix(file.Name(), ".up.sql") {
						continue
					}
					prefix, _, _ := strings.Cut(file.Name(), "_")
					version, err := strconv.Atoi(prefix)
					require.NoError(t, err)
					if version > 91 {
						continue
					}
					data, err := os.ReadFile(filepath.Join(repoRoot, "migrations", "versioned", file.Name()))
					require.NoError(t, err)
					require.NoError(t, os.WriteFile(filepath.Join(dest, file.Name()), data, 0o600))
				}
				chdirAndRestore(t, mainRoot)
				require.NoError(t, RunMigrations(testDSN))
				var version int
				require.NoError(t, db.QueryRow("SELECT version FROM schema_migrations WHERE NOT dirty").Scan(&version))
				require.Equal(t, 91, version)
				_, err = db.Exec(`INSERT INTO messages (id, request_id, session_id, role, content, usage)
					VALUES ('sentinel', 'r', 's', 'assistant', 'preserved', '{"prompt_tokens":17}')`)
				require.NoError(t, err)
			}
			chdirAndRestore(t, repoRoot)
			require.NoError(t, RunMigrations(testDSN))
			var version int
			require.NoError(t, db.QueryRow("SELECT version FROM schema_migrations WHERE NOT dirty").Scan(&version))
			require.Equal(t, 94, version)
			if fromMain {
				var usage string
				require.NoError(t, db.QueryRow("SELECT usage::text FROM messages WHERE id = 'sentinel'").Scan(&usage))
				require.JSONEq(t, `{"prompt_tokens":17}`, usage)
			}
			for _, table := range []string{"evaluation_runs", "evaluation_cases", "evaluation_stages", "evaluation_metric_values", "model_call_ledgers", "model_price_versions", "evaluation_budget_usage"} {
				var found bool
				require.NoError(t, db.QueryRow("SELECT to_regclass($1) IS NOT NULL", table).Scan(&found))
				require.True(t, found, table)
			}
			_, err = db.Exec("INSERT INTO evaluation_budget_usage (run_id, tenant_id, reserved_calls, reserved_cost_nanos) VALUES ('budget', 1, 2, 50)")
			require.NoError(t, err)
			require.NoError(t, RunMigrations(testDSN))
			var calls, cost int64
			require.NoError(t, db.QueryRow("SELECT reserved_calls, reserved_cost_nanos FROM evaluation_budget_usage WHERE run_id = 'budget'").Scan(&calls, &cost))
			require.EqualValues(t, 2, calls)
			require.EqualValues(t, 50, cost)
			if os.Getenv("EVALOPS_TEST_POSTGRES_EMBEDDING") == "true" {
				for _, extension := range []string{"vector", "pg_search", "pg_trgm"} {
					var present bool
					require.NoError(t, db.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)", extension).Scan(&present))
					require.True(t, present, extension)
				}
				var distance float64
				require.NoError(t, db.QueryRow("SELECT '[1,0]'::halfvec <=> '[1,0]'::halfvec").Scan(&distance))
				require.Zero(t, distance)
			}
			// Only roll back this branch's three new migrations; main stays intact.
			m, err := migrate.New("file://migrations/versioned", testDSN)
			require.NoError(t, err)
			t.Cleanup(func() { _, _ = m.Close() })
			require.NoError(t, m.Steps(-3))
			require.NoError(t, db.QueryRow("SELECT version FROM schema_migrations WHERE NOT dirty").Scan(&version))
			require.Equal(t, 91, version)
			var absent bool
			require.NoError(t, db.QueryRow("SELECT to_regclass('evaluation_runs') IS NULL AND to_regclass('evaluation_budget_usage') IS NULL AND to_regclass('model_call_ledgers') IS NULL").Scan(&absent))
			require.True(t, absent)
			if fromMain {
				var usage string
				require.NoError(t, db.QueryRow("SELECT usage::text FROM messages WHERE id = 'sentinel'").Scan(&usage))
				require.JSONEq(t, `{"prompt_tokens":17}`, usage)
			}
			require.NoError(t, m.Up())
			require.NoError(t, db.QueryRow("SELECT version FROM schema_migrations WHERE NOT dirty").Scan(&version))
			require.Equal(t, 94, version)
		})
	}
}
