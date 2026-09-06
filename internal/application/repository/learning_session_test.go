package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

func TestLearningQuizTransactionRollsBackOnDeletedQuestion(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	ctx := context.Background()
	scope := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:a"}
	session := &types.LearningSession{NodeSlug: "node", ProfileGeneration: 1}
	require.NoError(t, repo.CreateSession(ctx, scope, "kb", session))
	deleted := learningTestEvidence("deleted-question", 1)
	stored, _, err := repo.UpsertEvidence(ctx, scope, "kb", deleted)
	require.NoError(t, err)
	_, err = repo.DeleteEvidence(ctx, scope, "kb", stored.ID, "user_deleted")
	require.NoError(t, err)
	_, err = repo.CommitSessionEvidence(ctx, scope, "kb", session.ID, "answer", 1, types.JSON(`{"coverage":1}`), []*types.LearningEvidence{learningTestEvidence("new-question", 1), deleted})
	require.ErrorIs(t, err, interfaces.ErrLearningEvidenceTombstoned)
	rows, err := repo.ListAllEvidence(ctx, scope, "kb")
	require.NoError(t, err)
	require.Empty(t, rows)
	current, err := repo.GetSession(ctx, scope, "kb", session.ID)
	require.NoError(t, err)
	require.Equal(t, types.LearningSessionStatusActive, current.Status)
}

func TestLearningCompletedSessionCannotBeOverwritten(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	ctx := context.Background()
	scope := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:a"}
	session := &types.LearningSession{NodeSlug: "node"}
	require.NoError(t, repo.CreateSession(ctx, scope, "kb", session))
	_, err := repo.CompleteSession(ctx, scope, "kb", session.ID, "first", nil, types.LearningSessionStatusCompleted, time.Now())
	require.NoError(t, err)
	_, err = repo.CompleteSession(ctx, scope, "kb", session.ID, "later", nil, types.LearningSessionStatusCompleted, time.Now())
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)
	current, err := repo.GetSession(ctx, scope, "kb", session.ID)
	require.NoError(t, err)
	require.Equal(t, "first", current.Response)
}
