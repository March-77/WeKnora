package repository

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestLearningPostgresConcurrentClearAndQuiz(t *testing.T) {
	dsn := os.Getenv("WEKNORA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL test DSN required")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "/weknora_learning_graph_test", u.Path, "never run destructive fixtures in prototype/other databases")
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	schema := "lg_race_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, admin.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		require.NoError(t, admin.Exec("DROP SCHEMA "+schema+" CASCADE").Error)
		db, _ := admin.DB()
		_ = db.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.LearningProfileRecord{}, &types.LearningEvidence{}, &types.LearningEvidenceTombstone{}, &types.LearningNodeState{}, &types.LearningRecommendation{}, &types.LearningSession{}))
	repo := NewLearningRepository(db)
	ctx := context.Background()
	alice := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:race-a"}
	bob := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:race-b"}
	_, _, err = repo.UpsertEvidence(ctx, bob, "kb", learningTestEvidence("bob", 1))
	require.NoError(t, err)
	for i := 0; i < 20; i++ {
		profile, err := repo.EnsureProfile(ctx, alice, "kb")
		require.NoError(t, err)
		session := &types.LearningSession{NodeSlug: "node", ProfileGeneration: profile.Generation}
		require.NoError(t, repo.CreateSession(ctx, alice, "kb", session))
		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, e := repo.CommitSessionEvidence(ctx, alice, "kb", session.ID, "answer", profile.Generation, types.JSON(`{"coverage":1}`), []*types.LearningEvidence{learningTestEvidence(fmt.Sprint(i), profile.Generation)})
			errs <- e
		}()
		go func() { defer wg.Done(); <-start; _, e := repo.ClearProfile(ctx, alice, "kb", "race_clear"); errs <- e }()
		close(start)
		wg.Wait()
		close(errs)
		for e := range errs {
			require.True(t, e == nil || errors.Is(e, interfaces.ErrLearningGenerationStale), "unexpected concurrency error: %v", e)
		}
		rows, err := repo.ListAllEvidence(ctx, alice, "kb")
		require.NoError(t, err)
		require.Empty(t, rows, "clear must leave no evidence regardless of winner")
		sessions, err := repo.ListSessions(ctx, alice, "kb")
		require.NoError(t, err)
		require.Empty(t, sessions)
		_, err = repo.CommitSessionEvidence(ctx, alice, "kb", session.ID, "late", profile.Generation, nil, nil)
		require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)
	}
	rows, err := repo.ListAllEvidence(ctx, bob, "kb")
	require.NoError(t, err)
	require.Len(t, rows, 1)
}
